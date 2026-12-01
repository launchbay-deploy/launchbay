package secrets

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"launchbay/internal/secretref"
)

// TypeDatabase is the built-in backend: values in Launchbay's own database,
// encrypted under the configured key ring. It is always present and always
// centralized, so an installation with no secret configuration still works.
const TypeDatabase = "database"

// settingPrefix marks a type's own connection details in configuration, so
// that anything else is a misspelling rather than an ignored setting.
const settingPrefix = "setting."

// Backend is a store of secret values the control plane can reach. Only a
// centralized instance has one; a decentralized instance is resolved by the
// satellite and the control plane never holds its values. See
// adr/secrets/satellite-side-resolution.md.
type Backend interface {
	Write(ctx context.Context, orgID int, key, value string) error
	Read(ctx context.Context, orgID int, key string) (string, error)
	Exists(ctx context.Context, orgID int, key string) (bool, error)
	Delete(ctx context.Context, orgID int, key string) error
}

// Capabilities are properties of a backend *type*, independent of where an
// instance of it runs.
//
// Writable means Launchbay may create values in it. Kubernetes Secrets are
// deliberately not writable even though the API would allow it: Launchbay
// minting cluster secrets is not a thing we want.
//
// Verifiable means the control plane can check that a registered key exists,
// so a typo is caught at registration instead of at deploy time.
type Capabilities struct {
	Writable   bool
	Verifiable bool
}

// TypeDefinition describes one kind of backend an operator may configure.
type TypeDefinition struct {
	Capabilities Capabilities

	// AlwaysCentralized marks a type that only exists inside the control
	// plane, so declaring it otherwise is a configuration error.
	AlwaysCentralized bool
	// AlwaysDecentralized marks a type only a satellite can reach, so the
	// control plane must never be told it can read one.
	AlwaysDecentralized bool

	// Open builds the control-plane client for a centralized instance. It is
	// nil for types that can only be reached by a satellite.
	Open func(settings map[string]string) (Backend, error)

	// ValidateKey checks the shape of a key being registered. A type that
	// cannot be verified still knows what its keys look like, so a typo is
	// caught at registration rather than by a deploy. Nil accepts any key.
	ValidateKey func(key string) error
}

// InstanceConfig is one backend as an operator declared it.
type InstanceConfig struct {
	Name        string
	Type        string
	Centralized bool
	// Organizations restricts which organizations may use this backend, by
	// organization name. Empty means every organization.
	Organizations []string
	// Settings are the type's own connection details.
	Settings map[string]string
}

// Instance is a configured backend, resolved against its type.
type Instance struct {
	Name         string
	Type         string
	Centralized  bool
	Capabilities Capabilities
	// OwnedByOrganization marks a backend the organization declared for
	// itself, as opposed to one an operator configured for the installation.
	// Only its owner may delete it.
	OwnedByOrganization bool

	validateKey func(key string) error

	organizations map[string]bool
	backend       Backend
}

// AvailableTo reports whether an organization may use this backend.
func (i *Instance) AvailableTo(orgName string) bool {
	if len(i.organizations) == 0 {
		return true
	}
	return i.organizations[orgName]
}

// CanCreate reports whether a user may hand Launchbay a value to store here.
// Both halves are needed: a type Launchbay may write to, and an instance
// Launchbay can reach.
func (i *Instance) CanCreate() bool {
	return i.Capabilities.Writable && i.Centralized
}

// CanVerify reports whether a registered key can be checked for existence
// before the secret is accepted.
func (i *Instance) CanVerify() bool {
	return i.Capabilities.Verifiable && i.Centralized
}

// ValidateKey checks the shape of a key being registered against this backend.
func (i *Instance) ValidateKey(key string) error {
	if i.validateKey == nil {
		return nil
	}
	return i.validateKey(key)
}

// Backend returns the control-plane client for this instance, or an error if
// the instance is only reachable by a satellite.
func (i *Instance) Backend() (Backend, error) {
	if i.backend == nil {
		return nil, fmt.Errorf("backend %q is not reachable from the control plane; its values are resolved by the satellite", i.Name)
	}
	return i.backend, nil
}

// Registry is every backend an installation offers.
type Registry struct {
	types     map[string]TypeDefinition
	instances []*Instance
	byName    map[string]*Instance
}

// NewRegistry resolves configured instances against a catalogue of types. The
// built-in database backend is prepended and cannot be redeclared.
//
// database must be the built-in backend; it is what the first instance wraps.
func NewRegistry(types map[string]TypeDefinition, configs []InstanceConfig) (*Registry, error) {
	databaseType, ok := types[TypeDatabase]
	if !ok {
		return nil, fmt.Errorf("the %q backend type is required", TypeDatabase)
	}

	builtIn, err := newInstance(InstanceConfig{
		Name:        TypeDatabase,
		Type:        TypeDatabase,
		Centralized: true,
	}, databaseType)
	if err != nil {
		return nil, err
	}

	registry := &Registry{
		types:     types,
		instances: []*Instance{builtIn},
		byName:    map[string]*Instance{TypeDatabase: builtIn},
	}

	// A satellite reads a backend's configuration from environment variables built
	// on its name, and that transformation is not injective: "team-vault" and
	// "team_vault" both become TEAM_VAULT. Two such backends would read the
	// same configuration, so a secret stored in one would resolve from the
	// other. Comparing prefixes rather than names is what stops that.
	byPrefix := map[string]string{secretref.BackendEnvPrefix(TypeDatabase): TypeDatabase}

	for _, config := range configs {
		if config.Name == "" {
			return nil, fmt.Errorf("secret backend of type %q needs a name", config.Type)
		}
		if config.Type == "" {
			return nil, fmt.Errorf("secret backend %q needs a type", config.Name)
		}
		if _, exists := registry.byName[config.Name]; exists {
			return nil, fmt.Errorf("secret backend %q is declared more than once", config.Name)
		}
		if err := secretref.ValidateBackendName(config.Name); err != nil {
			return nil, err
		}
		prefix := secretref.BackendEnvPrefix(config.Name)
		if other, taken := byPrefix[prefix]; taken {
			return nil, fmt.Errorf(
				"secret backends %q and %q both become %s when uppercased with hyphens as underscores, "+
					"so a satellite would read both from SATELLITE_%s_VAULT_ADDR and one would resolve from the other's store; "+
					"rename one of them, before either holds any secrets",
				other, config.Name, prefix, prefix)
		}
		byPrefix[prefix] = config.Name

		definition, ok := types[config.Type]
		if !ok {
			return nil, fmt.Errorf("secret backend %q has unknown type %q", config.Name, config.Type)
		}

		instance, err := newInstance(config, definition)
		if err != nil {
			return nil, err
		}

		registry.instances = append(registry.instances, instance)
		registry.byName[instance.Name] = instance
	}

	return registry, nil
}

func newInstance(config InstanceConfig, definition TypeDefinition) (*Instance, error) {
	centralized := config.Centralized
	switch {
	case definition.AlwaysCentralized:
		centralized = true
	case definition.AlwaysDecentralized && centralized:
		return nil, fmt.Errorf("secret backend %q is of type %q, which only a satellite can reach, so it cannot be centralized",
			config.Name, config.Type)
	}

	instance := &Instance{
		Name:          config.Name,
		Type:          config.Type,
		Centralized:   centralized,
		Capabilities:  definition.Capabilities,
		validateKey:   definition.ValidateKey,
		organizations: map[string]bool{},
	}
	for _, org := range config.Organizations {
		instance.organizations[org] = true
	}

	if !centralized && len(config.Settings) > 0 {
		return nil, fmt.Errorf(
			"secret backend %q is only reachable by the satellite, so the settings declared here would never be used; configure the satellite instead",
			config.Name)
	}

	if centralized {
		if definition.Open == nil {
			return nil, fmt.Errorf("secret backend %q is of type %q, which the control plane cannot open", config.Name, config.Type)
		}
		backend, err := definition.Open(config.Settings)
		if err != nil {
			return nil, fmt.Errorf("secret backend %q could not be opened: %w", config.Name, err)
		}
		instance.backend = backend
	}

	return instance, nil
}

// Default is the backend used when a secret does not name one.
func (r *Registry) Default() *Instance { return r.byName[TypeDatabase] }

// AvailableTo lists the backends an organization may use, built-in first.
func (r *Registry) AvailableTo(orgName string) []*Instance {
	available := make([]*Instance, 0, len(r.instances))
	for _, instance := range r.instances {
		if instance.AvailableTo(orgName) {
			available = append(available, instance)
		}
	}
	return available
}

// ValidateKeyForType checks a secret path against a backend type's shape rule,
// without needing an instance of that type.
//
// It exists for the one case where there is no instance to ask: a secret whose
// backend has been set aside or removed is exactly the secret someone needs to
// repoint, and refusing to check its new path because the old backend is gone
// would leave it unfixable. The secret's row records its own type, which is
// all a shape rule needs.
//
// An unknown type is an error rather than a pass: a shape that cannot be
// checked should not be reported as checked.
func (r *Registry) ValidateKeyForType(backendType, key string) error {
	definition, known := r.types[backendType]
	if !known {
		return fmt.Errorf("unknown secret backend type %q", backendType)
	}
	if definition.ValidateKey == nil {
		return nil
	}
	return definition.ValidateKey(key)
}

// ParseInstanceConfigs reads the backend declarations from configuration.
//
// The format is one backend per semicolon-separated entry, each a list of
// comma-separated `key=value` pairs:
//
//	name=central-store,type=database,centralized=true;
//	name=cluster,type=kubernetes,orgs=acme|beta
//
// name and type are required. centralized defaults to false. orgs is a
// pipe-separated allowlist of organization names; omit it to offer the backend
// to everyone, but do not leave it empty, which would read as an allowlist
// that lets nobody in and is far more likely to be a mistake.
//
// A type's own settings are prefixed "setting.", so a misspelled key is an
// error rather than an ignored one: "orgs" typed as "org" would otherwise
// silently remove the allowlist.
//
//	name=central-store,type=example,centralized=true,setting.addr=https://store:8200
func ParseInstanceConfigs(spec string) ([]InstanceConfig, error) {
	var configs []InstanceConfig

	for _, entry := range strings.Split(spec, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}

		config := InstanceConfig{Settings: map[string]string{}}
		sawOrgs := false
		for _, pair := range strings.Split(entry, ",") {
			pair = strings.TrimSpace(pair)
			if pair == "" {
				continue
			}

			key, value, found := strings.Cut(pair, "=")
			if !found {
				return nil, fmt.Errorf("secret backend setting %q is not key=value", pair)
			}
			key, value = strings.TrimSpace(key), strings.TrimSpace(value)

			switch key {
			case "name":
				config.Name = value
			case "type":
				config.Type = value
			case "centralized":
				centralized, err := strconv.ParseBool(value)
				if err != nil {
					return nil, fmt.Errorf("secret backend %q: centralized must be true or false, got %q", config.Name, value)
				}
				config.Centralized = centralized
			case "orgs":
				sawOrgs = true
				for _, org := range strings.Split(value, "|") {
					if org = strings.TrimSpace(org); org != "" {
						config.Organizations = append(config.Organizations, org)
					}
				}
			default:
				if !strings.HasPrefix(key, settingPrefix) {
					return nil, fmt.Errorf(
						"secret backend %q: unknown key %q; type-specific settings must be prefixed %q",
						config.Name, key, settingPrefix)
				}
				config.Settings[strings.TrimPrefix(key, settingPrefix)] = value
			}
		}

		if config.Name == "" || config.Type == "" {
			return nil, fmt.Errorf("secret backend %q needs both a name and a type", entry)
		}
		if sawOrgs && len(config.Organizations) == 0 {
			return nil, fmt.Errorf("secret backend %q: orgs is empty; omit it to offer the backend to every organization", config.Name)
		}
		configs = append(configs, config)
	}

	return configs, nil
}

// BuiltInTypes is the catalogue of backend types this build knows about.
//
// A type a satellite resolves appears here with Open left nil, because the
// control plane never opens one; what it still knows is the shape of the
// type's keys, so a registration can be checked.
func BuiltInTypes(database Backend) map[string]TypeDefinition {
	return map[string]TypeDefinition{
		TypeDatabase: {
			Capabilities:      Capabilities{Writable: true, Verifiable: true},
			AlwaysCentralized: true,
			Open:              func(map[string]string) (Backend, error) { return database, nil },
		},
		secretref.KubernetesBackendType: {
			// Launchbay deliberately does not write cluster secrets, and
			// cannot read one to check a registration: only the satellite can
			// reach the cluster.
			Capabilities:        Capabilities{Writable: false, Verifiable: false},
			AlwaysDecentralized: true,
			ValidateKey:         secretref.ValidateKubernetesKey,
		},
		secretref.VaultBackendType: {
			// Vault can be written to and read back, so the type reports both
			// capabilities. In this version every instance is decentralized,
			// which is what actually refuses create and skips verification:
			// only the satellite holds a Vault token.
			Capabilities:        Capabilities{Writable: true, Verifiable: true},
			AlwaysDecentralized: true,
			ValidateKey:         secretref.ValidateVaultKey,
		},
	}
}

// NewRegistryFromConfig builds the registry an installation serves, from the
// built-in database backend and the operator's declarations.
func NewRegistryFromConfig(database Backend, spec string) (*Registry, error) {
	configs, err := ParseInstanceConfigs(spec)
	if err != nil {
		return nil, err
	}
	return NewRegistry(BuiltInTypes(database), configs)
}
