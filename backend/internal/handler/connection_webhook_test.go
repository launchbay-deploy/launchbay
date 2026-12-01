package handler

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"

	"launchbay/internal/config"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testWebhookSecret = "It's a Secret to Everybody"

// signature reproduces what GitHub puts in X-Hub-Signature-256.
func signature(t *testing.T, secret string, payload []byte) string {
	t.Helper()

	mac := hmac.New(sha256.New, []byte(secret))
	_, err := mac.Write(payload)
	require.NoError(t, err)

	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func webhookHandler(secret string) *ConnectionHandler {
	return NewConnectionHandler(nil, &config.Config{GitHubWebhookSecret: secret})
}

// TestSignGitHubPayload_MatchesGitHubsDocumentedExample pins the implementation
// against the worked example in GitHub's webhook documentation, so a future
// refactor cannot quietly change what is being signed.
func TestSignGitHubPayload_MatchesGitHubsDocumentedExample(t *testing.T) {
	got := signGitHubPayload("It's a Secret to Everybody", []byte("Hello, World!"))

	assert.Equal(t,
		"sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17",
		got)
}

func TestVerifyGitHubSignature_AcceptsGenuineDelivery(t *testing.T) {
	body := []byte(`{"action":"created","installation":{"id":42}}`)

	err := webhookHandler(testWebhookSecret).verifyGitHubSignature(&GitHubWebhookInput{
		RawBody:   body,
		Signature: signature(t, testWebhookSecret, body),
	})

	assert.NoError(t, err)
}

func TestVerifyGitHubSignature_RejectsForgedDelivery(t *testing.T) {
	// An attacker wants this processed: it would delete the connection for
	// installation 42, breaking that tenant's GitHub Actions deploys.
	forged := []byte(`{"action":"deleted","installation":{"id":42}}`)

	err := webhookHandler(testWebhookSecret).verifyGitHubSignature(&GitHubWebhookInput{
		RawBody:   forged,
		Signature: signature(t, "the-attacker-does-not-know-the-secret", forged),
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "signature mismatch")
}

func TestVerifyGitHubSignature_RejectsTamperedBody(t *testing.T) {
	original := []byte(`{"action":"created","installation":{"id":42}}`)
	sig := signature(t, testWebhookSecret, original)

	// Same valid signature, body swapped for a destructive one.
	tampered := []byte(`{"action":"deleted","installation":{"id":42}}`)

	err := webhookHandler(testWebhookSecret).verifyGitHubSignature(&GitHubWebhookInput{
		RawBody:   tampered,
		Signature: sig,
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "signature mismatch")
}

func TestVerifyGitHubSignature_RejectsUnsignedDelivery(t *testing.T) {
	err := webhookHandler(testWebhookSecret).verifyGitHubSignature(&GitHubWebhookInput{
		RawBody: []byte(`{"action":"deleted","installation":{"id":42}}`),
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing X-Hub-Signature-256")
}

// An unset secret must not be treated as "verification disabled".
func TestVerifyGitHubSignature_FailsClosedWhenSecretIsUnset(t *testing.T) {
	body := []byte(`{"action":"deleted","installation":{"id":42}}`)

	t.Run("with a signature present", func(t *testing.T) {
		err := webhookHandler("").verifyGitHubSignature(&GitHubWebhookInput{
			RawBody:   body,
			Signature: signature(t, testWebhookSecret, body),
		})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "GITHUB_WEBHOOK_SECRET is not configured")
	})

	t.Run("with no signature at all", func(t *testing.T) {
		err := webhookHandler("").verifyGitHubSignature(&GitHubWebhookInput{RawBody: body})

		require.Error(t, err)
	})
}

func TestVerifyGitHubSignature_RejectsMalformedSignatureHeader(t *testing.T) {
	body := []byte(`{"action":"created"}`)

	for _, sig := range []string{
		"not-a-signature",
		"sha256=",
		"sha1=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17",
		// Correct digest, missing the algorithm prefix GitHub always sends.
		hex.EncodeToString([]byte("whatever")),
	} {
		t.Run(sig, func(t *testing.T) {
			err := webhookHandler(testWebhookSecret).verifyGitHubSignature(&GitHubWebhookInput{
				RawBody:   body,
				Signature: sig,
			})

			assert.Error(t, err)
		})
	}
}

// A nil config must not be mistaken for a configured, empty secret.
func TestVerifyGitHubSignature_RejectsWhenConfigMissing(t *testing.T) {
	handler := NewConnectionHandler(nil, nil)

	err := handler.verifyGitHubSignature(&GitHubWebhookInput{
		RawBody:   []byte(`{}`),
		Signature: "sha256=abc",
	})

	assert.Error(t, err)
}

// TestGitHubWebhookEndpoint_SignatureIsEnforcedOverHTTP exercises the real
// request path. The unit tests above call verifyGitHubSignature directly, so
// they would still pass if huma failed to populate RawBody or bind the
// signature header - which would leave the endpoint broken in production.
func TestGitHubWebhookEndpoint_SignatureIsEnforcedOverHTTP(t *testing.T) {
	h := webhookHandler(testWebhookSecret)

	router := chi.NewMux()
	api := humachi.New(router, huma.DefaultConfig("test", "1.0.0"))
	h.RegisterRoutes(huma.NewGroup(api, "/api/v1"))

	// An action with no handler: exercises the full request path without
	// reaching the (nil) connection service.
	body := []byte(`{"action":"unhandled-by-launchbay","installation":{"id":42}}`)

	post := func(sig string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-GitHub-Event", "installation")
		if sig != "" {
			req.Header.Set("X-Hub-Signature-256", sig)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	t.Run("genuine delivery is accepted", func(t *testing.T) {
		rec := post(signature(t, testWebhookSecret, body))
		assert.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("forged delivery is rejected", func(t *testing.T) {
		rec := post(signature(t, "wrong-secret", body))
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("unsigned delivery is rejected", func(t *testing.T) {
		rec := post("")
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})
}
