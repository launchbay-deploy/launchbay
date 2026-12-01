package satelliteexec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"launchbay/internal/satellitemsg"
	"launchbay/internal/secretref"
)

// vaultTokenMargin is how long before a lease expires the satellite stops using
// its token, so a read never races the expiry.
const vaultTokenMargin = 60 * time.Second

// VaultConfig is what a satellite needs to read secrets from a Vault, as the
// environment gave it: values keyed by the setting suffixes secretref
// declares.
//
// It holds a map rather than named fields so that adding a setting is one
// entry in the catalogue and nothing here. An accessor exists only for a
// setting this package actually uses, which is a different question from
// which settings exist.
//
// The satellite authenticates with the Kubernetes auth method: it presents its own
// service account token, and Vault's role decides what it may read. Launchbay
// never holds a Vault token.
type VaultConfig struct {
	settings map[string]string
}

// NewVaultConfig builds one from setting suffixes to values, such as
// {"ADDR": "https://vault", "ROLE": "launchbay-satellite"}.
func NewVaultConfig(settings map[string]string) VaultConfig {
	return VaultConfig{settings: settings}
}

// setting is the value given, or the catalogue's default when none was. The
// default comes from the catalogue rather than from a constant here, so the
// value a satellite falls back to is the one the UI promised.
func (c VaultConfig) setting(suffix string) string {
	if value := c.settings[suffix]; value != "" {
		return value
	}
	declared, _ := secretref.SatelliteSettingFor(secretref.VaultBackendType, suffix)
	return declared.Default
}

// Address is the Vault server, scheme and host, without a trailing slash: the
// paths built on it supply their own.
func (c VaultConfig) Address() string { return strings.TrimRight(c.setting("ADDR"), "/") }

// Role is the Vault role the satellite logs in as.
func (c VaultConfig) Role() string { return c.setting("ROLE") }

// AuthMount is where the Kubernetes auth method is mounted.
func (c VaultConfig) AuthMount() string { return strings.Trim(c.setting("AUTH_MOUNT"), "/") }

// TokenPath is the file holding the service account token. A cluster that
// gives Vault its own audience-bound token mounts that somewhere else.
func (c VaultConfig) TokenPath() string { return c.setting("TOKEN_PATH") }

// Complete reports whether every setting the catalogue marks required was
// given. What the UI calls required and what the satellite insists on are then the
// same list.
func (c VaultConfig) Complete() bool {
	for _, declared := range secretref.SatelliteSettingsFor(secretref.VaultBackendType) {
		if declared.Required && c.settings[declared.Suffix] == "" {
			return false
		}
	}
	return true
}

// vaultSession is one Vault: where it is, how to log in, and the token this
// satellite currently holds for it.
type vaultSession struct {
	config VaultConfig

	mu      sync.Mutex
	token   string
	expires time.Time
}

// VaultResolver reads values from HashiCorp Vault KV v2 stores that only the
// satellite can reach. A Vault backend is decentralized: the control plane holds
// the key, never the value, and the pull endpoint refuses these tokens. See
// adr/secrets/satellite-side-resolution.md.
//
// One satellite can serve several Vaults. A token says which backend it belongs
// to, and the backend's name decides which configuration is used, so a secret
// stored in one Vault is never read from another. Routing by type alone, which
// is what this did before, made two named backends share a store silently.
//
// The Vault tokens the satellite mints live in memory for as long as their leases
// last, and are never written to a log or handed to a step.
type VaultResolver struct {
	client *http.Client
	// Keyed by environment prefix rather than by backend name, because the
	// satellite learns its backends from variable names and cannot recover the
	// original name from one. See secretref.BackendEnvPrefix.
	sessions map[string]*vaultSession
}

// NewVaultResolver returns a resolver over the Vaults this satellite is configured
// for, keyed by the environment prefix of each backend's name.
func NewVaultResolver(client *http.Client, configs map[string]VaultConfig) *VaultResolver {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	sessions := make(map[string]*vaultSession, len(configs))
	for prefix, config := range configs {
		sessions[prefix] = &vaultSession{config: config}
	}
	return &VaultResolver{client: client, sessions: sessions}
}

// ConfiguredPrefixes is the environment prefixes this satellite can resolve a Vault
// backend for, sorted. These are prefixes rather than backend names, because
// the satellite learns its backends from variable names and cannot recover a name
// from one: both "team-vault" and "team_vault" would be TEAM_VAULT.
//
// IncompletePrefixes is the ones that are half configured. The satellite logs both
// at startup, so a gap is visible before a deploy finds it.
func (r *VaultResolver) ConfiguredPrefixes() []string {
	return r.prefixes(VaultConfig.Complete)
}

// IncompletePrefixes is the prefixes that have some Vault settings but not
// enough to log in with.
func (r *VaultResolver) IncompletePrefixes() []string {
	return r.prefixes(func(c VaultConfig) bool { return !c.Complete() })
}

func (r *VaultResolver) prefixes(matches func(VaultConfig) bool) []string {
	found := make([]string, 0, len(r.sessions))
	for prefix, session := range r.sessions {
		if matches(session.config) {
			found = append(found, prefix)
		}
	}
	sort.Strings(found)
	return found
}

// sessionFor finds the Vault a token belongs to, by the prefix its backend
// name maps to. There is deliberately no fallback: a single default Vault is
// how a mistyped prefix would quietly read the wrong store.
func (r *VaultResolver) sessionFor(ref secretref.TokenRef) (*vaultSession, error) {
	prefix := secretref.BackendEnvPrefix(ref.Backend)
	session, ok := r.sessions[prefix]
	if !ok {
		return nil, fmt.Errorf("this satellite has no configuration for backend %q; set %s",
			ref.Backend, strings.Join(requiredVaultEnvNames(prefix), " and "))
	}
	return session, nil
}

// requiredVaultEnvNames is what an operator has to set for one backend, named
// from the catalogue so a setting that becomes required starts appearing in
// this message without anyone remembering to add it.
func requiredVaultEnvNames(prefix string) []string {
	var names []string
	for _, setting := range secretref.SatelliteSettingsFor(secretref.VaultBackendType) {
		if setting.Required {
			names = append(names, secretref.SatelliteEnvName(prefix, secretref.VaultBackendType, setting.Suffix))
		}
	}
	return names
}

// ResolveTokens implements TokenResolver.
//
// Every key is checked before Vault is contacted, so a job that cannot succeed
// fails without an authentication attempt. Errors name the secret and its
// scope; the path a value lives at is not for the deploy log.
func (r *VaultResolver) ResolveTokens(ctx context.Context, _ *satellitemsg.ExecuteJobMessage, tokens map[string]secretref.TokenRef) (map[string]string, error) {
	if len(tokens) == 0 {
		return nil, nil
	}

	ordered := make([]string, 0, len(tokens))
	for token, ref := range tokens {
		ordered = append(ordered, token)
		if err := secretref.ValidateVaultKey(ref.BackendKey); err != nil {
			return nil, ref.WrapError(err)
		}
		if _, err := r.sessionFor(ref); err != nil {
			return nil, ref.WrapError(err)
		}
	}
	sort.Strings(ordered)

	values := make(map[string]string, len(tokens))
	for _, token := range ordered {
		ref := tokens[token]
		mount, path, field, err := secretref.SplitVaultKey(ref.BackendKey)
		if err != nil {
			return nil, ref.WrapError(err)
		}

		session, err := r.sessionFor(ref)
		if err != nil {
			return nil, ref.WrapError(err)
		}

		value, err := r.read(ctx, session, mount, path, field)
		if err != nil {
			return nil, ref.WrapError(err)
		}
		values[token] = value
	}
	return values, nil
}

// read fetches one field of one KV v2 secret, logging in first if the satellite
// has no usable token, and once more if Vault refuses the one it has.
func (r *VaultResolver) read(ctx context.Context, session *vaultSession, mount, path, field string) (string, error) {
	token, err := r.vaultToken(ctx, session, false)
	if err != nil {
		return "", err
	}

	fields, err := r.readOnce(ctx, session, token, mount, path)
	if isVaultDenied(err) {
		// The lease ended early, or the token was revoked. One retry with a
		// fresh login separates that from a policy that never allowed it.
		if token, err = r.vaultToken(ctx, session, true); err != nil {
			return "", err
		}
		fields, err = r.readOnce(ctx, session, token, mount, path)
	}
	if err != nil {
		return "", err
	}

	value, ok := fields[field]
	if !ok {
		return "", fmt.Errorf("the Vault secret holds no field %q", field)
	}
	return vaultFieldText(field, value)
}

// vaultFieldText renders one KV v2 field as the string a step will receive.
//
// A KV v2 secret is JSON, so a field written as a number or a boolean arrives
// as one. Those render as they were written, because a port or a flag is a
// perfectly ordinary thing to keep in Vault. A structure is not: there is no
// one right spelling of it, so it is refused rather than guessed at.
func vaultFieldText(field string, value interface{}) (string, error) {
	switch typed := value.(type) {
	case string:
		return typed, nil
	case json.Number:
		return typed.String(), nil
	case bool:
		return strconv.FormatBool(typed), nil
	case nil:
		return "", fmt.Errorf("the Vault field %q is empty", field)
	default:
		return "", fmt.Errorf("the Vault field %q is not a single value", field)
	}
}

// vaultDenied marks a read Vault refused with the presented token.
type vaultDenied struct{ error }

func isVaultDenied(err error) bool {
	var denied vaultDenied
	return err != nil && errors.As(err, &denied)
}

// readOnce performs one KV v2 read with the given token.
func (r *VaultResolver) readOnce(ctx context.Context, session *vaultSession, token, mount, path string) (map[string]interface{}, error) {
	// KV v2 reads go through the mount's data/ prefix; the version-2 store
	// keeps history behind it.
	url := fmt.Sprintf("%s/v1/%s/data/%s", session.config.Address(), mount, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("could not build the Vault request: %w", err)
	}
	req.Header.Set("X-Vault-Token", token)

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach Vault: %w", err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, errors.New("Vault holds no secret at the registered path")
	case resp.StatusCode == http.StatusForbidden, resp.StatusCode == http.StatusUnauthorized:
		return nil, vaultDenied{errors.New("Vault refused this satellite's token for the registered path")}
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("Vault refused the read (HTTP %d)", resp.StatusCode)
	}

	var out struct {
		Data struct {
			Data map[string]interface{} `json:"data"`
		} `json:"data"`
	}
	decoder := json.NewDecoder(resp.Body)
	// UseNumber keeps a field written as 5432 exactly that, rather than the
	// float64 that would render as 5432 or as 5.432e+03 depending on its size.
	decoder.UseNumber()
	if err := decoder.Decode(&out); err != nil {
		return nil, fmt.Errorf("could not read Vault's answer: %w", err)
	}
	return out.Data.Data, nil
}

// vaultToken returns a usable Vault token, logging in when there is none, when
// the lease is nearly up, or when force asks for a fresh one.
func (r *VaultResolver) vaultToken(ctx context.Context, session *vaultSession, force bool) (string, error) {
	if !session.config.Complete() {
		return "", errors.New("this backend's Vault configuration is incomplete; it needs both an address and a role")
	}

	session.mu.Lock()
	defer session.mu.Unlock()

	usable := session.token != "" && (session.expires.IsZero() || time.Now().Before(session.expires))
	if usable && !force {
		return session.token, nil
	}

	jwt, err := os.ReadFile(session.config.TokenPath())
	if err != nil {
		return "", fmt.Errorf("could not read this satellite's service account token to log in to Vault: %w", err)
	}

	body, err := json.Marshal(map[string]string{"role": session.config.Role(), "jwt": strings.TrimSpace(string(jwt))})
	if err != nil {
		return "", fmt.Errorf("could not build the Vault login request: %w", err)
	}

	url := fmt.Sprintf("%s/v1/auth/%s/login", session.config.Address(), session.config.AuthMount())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("could not build the Vault login request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("could not reach Vault to log in: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Vault's own complaint is not repeated here. What it puts in a
		// response body is Vault's choice, and this error reaches the deploy
		// log; the role and the status are what an operator needs anyway.
		return "", fmt.Errorf("Vault refused this satellite's Kubernetes login as role %q (HTTP %d)",
			session.config.Role(), resp.StatusCode)
	}

	var out struct {
		Auth struct {
			ClientToken   string `json:"client_token"`
			LeaseDuration int    `json:"lease_duration"`
		} `json:"auth"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("could not read Vault's login answer: %w", err)
	}
	if out.Auth.ClientToken == "" {
		return "", errors.New("Vault's login answer carried no token")
	}

	session.token = out.Auth.ClientToken
	session.expires = time.Time{}
	if lease := time.Duration(out.Auth.LeaseDuration) * time.Second; lease > vaultTokenMargin {
		session.expires = time.Now().Add(lease - vaultTokenMargin)
	}
	return session.token, nil
}
