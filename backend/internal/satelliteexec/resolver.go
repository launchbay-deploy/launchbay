package satelliteexec

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"launchbay/internal/satellitemsg"
	"launchbay/internal/secretref"
)

// TokenResolver fetches values for the tokens of one backend type. Each type an
// satellite can reach itself (a Kubernetes Secret, a Vault) gets a resolver; any
// type it cannot is a centralized backend, and the control plane serves it.
type TokenResolver interface {
	ResolveTokens(ctx context.Context, job *satellitemsg.ExecuteJobMessage, tokens map[string]secretref.TokenRef) (map[string]string, error)
}

// CompositeResolver is the satellite's Resolver: it splits a job's token map by
// backend type, hands each group to that type's TokenResolver or to the
// control-plane fallback, and insists on an answer for every token.
type CompositeResolver struct {
	byType   map[string]TokenResolver
	fallback TokenResolver
}

// NewCompositeResolver builds a resolver. fallback handles every backend type
// not in byType and is normally a PullResolver pointed at the control plane.
func NewCompositeResolver(fallback TokenResolver, byType map[string]TokenResolver) *CompositeResolver {
	if byType == nil {
		byType = map[string]TokenResolver{}
	}
	return &CompositeResolver{byType: byType, fallback: fallback}
}

// Resolve implements Resolver.
func (c *CompositeResolver) Resolve(ctx context.Context, job *satellitemsg.ExecuteJobMessage) (map[string]string, error) {
	if len(job.SecretTokens) == 0 {
		return nil, nil
	}

	groups := map[string]map[string]secretref.TokenRef{}
	for token, ref := range job.SecretTokens {
		if groups[ref.BackendType] == nil {
			groups[ref.BackendType] = map[string]secretref.TokenRef{}
		}
		groups[ref.BackendType][token] = ref
	}

	values := make(map[string]string, len(job.SecretTokens))
	for _, backendType := range sortedTypes(groups) {
		group := groups[backendType]
		resolver, ok := c.byType[backendType]
		if !ok {
			resolver = c.fallback
		}

		resolved, err := resolver.ResolveTokens(ctx, job, group)
		if err != nil {
			return nil, fmt.Errorf("could not resolve %s: %w", describeSecrets(group), err)
		}

		for token, ref := range group {
			value, ok := resolved[token]
			if !ok {
				return nil, fmt.Errorf("no value was returned for secret %s (%s scope) from backend %q",
					ref.SecretName, ref.Scope, ref.Backend)
			}
			values[token] = value
		}
	}
	return values, nil
}

// describeSecrets names a group's secrets for an error message: names and
// scopes, never keys.
func describeSecrets(group map[string]secretref.TokenRef) string {
	parts := make([]string, 0, len(group))
	for _, ref := range group {
		parts = append(parts, fmt.Sprintf("%s (%s scope)", ref.SecretName, ref.Scope))
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func sortedTypes(groups map[string]map[string]secretref.TokenRef) []string {
	types := make([]string, 0, len(groups))
	for t := range groups {
		types = append(types, t)
	}
	sort.Strings(types)
	return types
}

// pullRequestBody is what the satellite sends to the control plane: the job's own
// token as proof, and the placeholders it needs values for.
type pullRequestBody struct {
	JobToken string   `json:"job_token"`
	Tokens   []string `json:"tokens"`
}

// PullResolver fetches values for centralized backends from the control plane.
// It authenticates as the satellite and presents the job token carried in the job
// message; the control plane serves only that job's tokens, only while the job
// runs. See adr/secrets/satellite-side-resolution.md.
type PullResolver struct {
	client  *http.Client
	baseURL string // scheme and host, e.g. https://launchbay.example.com
	orgID   string
	apiKey  string
}

// NewPullResolver returns a resolver for the given control plane.
func NewPullResolver(client *http.Client, baseURL, orgID, apiKey string) *PullResolver {
	if client == nil {
		client = http.DefaultClient
	}
	return &PullResolver{client: client, baseURL: strings.TrimRight(baseURL, "/"), orgID: orgID, apiKey: apiKey}
}

// ResolveTokens implements TokenResolver.
func (p *PullResolver) ResolveTokens(ctx context.Context, job *satellitemsg.ExecuteJobMessage, tokens map[string]secretref.TokenRef) (map[string]string, error) {
	if len(tokens) == 0 {
		return nil, nil
	}

	names := make([]string, 0, len(tokens))
	for token := range tokens {
		names = append(names, token)
	}
	sort.Strings(names)

	body, err := json.Marshal(pullRequestBody{JobToken: job.JobToken, Tokens: names})
	if err != nil {
		return nil, fmt.Errorf("failed to encode secret request: %w", err)
	}

	url := fmt.Sprintf("%s/api/v1/organizations/%s/satellites/jobs/%s/secrets", p.baseURL, p.orgID, job.JobID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to build secret request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", p.apiKey)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch secret values from the control plane: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("the control plane refused the secret request (HTTP %d): %s",
			resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	var out struct {
		Values map[string]string `json:"values"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("failed to decode secret values: %w", err)
	}
	return out.Values, nil
}
