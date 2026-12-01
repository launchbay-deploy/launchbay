package satelliteexec

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"launchbay/internal/satellitemsg"
	"launchbay/internal/secretref"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func jobWithTokens(tokens map[string]secretref.TokenRef, jobToken string) *satellitemsg.ExecuteJobMessage {
	job := dockerJob(map[string]string{"A": "1"})
	job.SecretTokens = tokens
	job.JobToken = jobToken
	return job
}

// recordingResolver notes which tokens it was asked for.
type recordingResolver struct {
	asked  map[string]secretref.TokenRef
	values map[string]string
	err    error
}

func (r *recordingResolver) ResolveTokens(_ context.Context, _ *satellitemsg.ExecuteJobMessage, tokens map[string]secretref.TokenRef) (map[string]string, error) {
	r.asked = tokens
	return r.values, r.err
}

func TestCompositeResolver_RoutesByBackendType(t *testing.T) {
	kubernetes := &recordingResolver{values: map[string]string{"__LB_SECRET_0000000000000001__": "from-k8s"}}
	fallback := &recordingResolver{values: map[string]string{"__LB_SECRET_0000000000000002__": "from-api"}}
	resolver := NewCompositeResolver(fallback, map[string]TokenResolver{"kubernetes": kubernetes})

	values, err := resolver.Resolve(context.Background(), jobWithTokens(map[string]secretref.TokenRef{
		"__LB_SECRET_0000000000000001__": {BackendType: "kubernetes", SecretName: "A", Scope: "application"},
		"__LB_SECRET_0000000000000002__": {BackendType: "database", SecretName: "B", Scope: "organization"},
	}, "jt"))
	require.NoError(t, err)

	assert.Equal(t, map[string]string{
		"__LB_SECRET_0000000000000001__": "from-k8s",
		"__LB_SECRET_0000000000000002__": "from-api",
	}, values)
	assert.Equal(t, []string{"__LB_SECRET_0000000000000001__"}, keysOf(kubernetes.asked), "each resolver sees only its own tokens")
	assert.Equal(t, []string{"__LB_SECRET_0000000000000002__"}, keysOf(fallback.asked), "types with no resolver of their own go to the control plane")
}

func TestCompositeResolver_NoTokensAsksNobody(t *testing.T) {
	fallback := &recordingResolver{}
	resolver := NewCompositeResolver(fallback, nil)

	values, err := resolver.Resolve(context.Background(), dockerJob(map[string]string{"A": "1"}))
	require.NoError(t, err)
	assert.Empty(t, values)
	assert.Nil(t, fallback.asked)
}

// TestCompositeResolver_AMissingValueNamesTheSecret: the failure that reaches
// the deploy log must say which secret, at which scope, and never the key.
func TestCompositeResolver_AMissingValueNamesTheSecret(t *testing.T) {
	fallback := &recordingResolver{values: map[string]string{}} // answers, but not for this token
	resolver := NewCompositeResolver(fallback, nil)

	_, err := resolver.Resolve(context.Background(), jobWithTokens(map[string]secretref.TokenRef{
		"__LB_SECRET_0000000000000001__": {
			BackendType: "database", Backend: "database", BackendKey: "launchbay/acme/DB_PASSWORD/x",
			SecretName: "DB_PASSWORD", Scope: "application",
		},
	}, "jt"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DB_PASSWORD")
	assert.Contains(t, err.Error(), "application")
	assert.NotContains(t, err.Error(), "launchbay/acme", "the key is not for the deploy log")
}

func TestCompositeResolver_AResolverErrorNamesItsSecrets(t *testing.T) {
	fallback := &recordingResolver{err: errors.New("connection refused")}
	resolver := NewCompositeResolver(fallback, nil)

	_, err := resolver.Resolve(context.Background(), jobWithTokens(map[string]secretref.TokenRef{
		"__LB_SECRET_0000000000000001__": {BackendType: "database", SecretName: "DB_PASSWORD", Scope: "organization"},
	}, "jt"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DB_PASSWORD")
	assert.Contains(t, err.Error(), "connection refused")
}

// TestPullResolver_FetchesFromTheControlPlane covers the wire: which endpoint,
// which credentials, what body, and what comes back.
func TestPullResolver_FetchesFromTheControlPlane(t *testing.T) {
	var got struct {
		path, apiKey string
		body         pullRequestBody
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path = r.URL.Path
		got.apiKey = r.Header.Get("X-API-Key")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got.body))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"values": map[string]string{"__LB_SECRET_0000000000000001__": "hunter2"},
		})
	}))
	defer server.Close()

	resolver := NewPullResolver(server.Client(), server.URL, "org-123", "api-key-xyz")
	job := jobWithTokens(map[string]secretref.TokenRef{
		"__LB_SECRET_0000000000000001__": {BackendType: "database", SecretName: "DB_PASSWORD", Scope: "application"},
	}, "job-token-abc")

	values, err := resolver.ResolveTokens(context.Background(), job, job.SecretTokens)
	require.NoError(t, err)

	assert.Equal(t, map[string]string{"__LB_SECRET_0000000000000001__": "hunter2"}, values)
	assert.Equal(t, "/api/v1/organizations/org-123/satellites/jobs/"+job.JobID+"/secrets", got.path)
	assert.Equal(t, "api-key-xyz", got.apiKey, "the satellite authenticates as itself")
	assert.Equal(t, "job-token-abc", got.body.JobToken, "and presents the job's own token")
	assert.Equal(t, []string{"__LB_SECRET_0000000000000001__"}, got.body.Tokens)
}

func TestPullResolver_ARefusalIsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"detail":"job is not running"}`, http.StatusForbidden)
	}))
	defer server.Close()

	resolver := NewPullResolver(server.Client(), server.URL, "org", "key")
	job := jobWithTokens(map[string]secretref.TokenRef{"__LB_SECRET_0000000000000001__": {BackendType: "database"}}, "jt")

	_, err := resolver.ResolveTokens(context.Background(), job, job.SecretTokens)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "403")
	assert.Contains(t, err.Error(), "job is not running")
}

func TestPullResolver_NoTokensMakesNoRequest(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer server.Close()

	resolver := NewPullResolver(server.Client(), server.URL, "org", "key")
	values, err := resolver.ResolveTokens(context.Background(), dockerJob(nil), nil)
	require.NoError(t, err)
	assert.Empty(t, values)
	assert.False(t, called)
}

// TestExecute_ResolvedValuesAreMaskedInOutput is the satellite's half of the log
// guarantee: whatever the container prints, the value never reaches the
// deploy log. Repeated occurrences and occurrences inside longer lines too.
func TestExecute_ResolvedValuesAreMaskedInOutput(t *testing.T) {
	runner := &fakeRunner{
		result:   Result{Status: "failed", Output: []string{"connecting with hunter2", "hunter2hunter2", "clean"}, Error: "auth failed for hunter2"},
		streamed: []string{"live: hunter2 and hunter2", "fine"},
	}
	ex := New(fakeResolver{values: map[string]string{"__LB_SECRET_1__": "hunter2"}}, runner)

	var streamed [][]string
	res := ex.Execute(context.Background(), podJob(map[string]interface{}{
		"containers": []interface{}{map[string]interface{}{
			"image": "alpine",
			"env":   []interface{}{map[string]interface{}{"name": "PW", "value": "__LB_SECRET_1__"}},
		}},
	}, nil), func(lines []string) { streamed = append(streamed, lines) })

	assert.Equal(t, [][]string{{"live: *** and ***", "fine"}}, streamed)
	assert.Equal(t, []string{"connecting with ***", "******", "clean"}, res.Output)
	assert.Equal(t, "auth failed for ***", res.Error)
}

func TestExecute_UnresolvableTokenFailsWithTheSecretName(t *testing.T) {
	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(NewCompositeResolver(&recordingResolver{values: map[string]string{}}, nil), runner)

	res := ex.Execute(context.Background(), jobWithTokens(map[string]secretref.TokenRef{
		"__LB_SECRET_0000000000000001__": {BackendType: "database", BackendKey: "launchbay/acme/K", SecretName: "DB_PASSWORD", Scope: "application_group"},
	}, "jt"), nil)

	assert.Equal(t, "failed", res.Status)
	assert.Contains(t, res.Error, "DB_PASSWORD")
	assert.Contains(t, res.Error, "application_group")
	assert.NotContains(t, res.Error, "launchbay/acme")
	assert.Empty(t, runner.dockerRuns, "the runner is never called")
}

func keysOf(m map[string]secretref.TokenRef) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
