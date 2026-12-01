// Package secretref holds the shapes a resolved secret reference travels in:
// what a deploy recorded when it resolved a name, and what a placeholder token
// in a job stands for. It is a leaf package with no dependencies inside the
// repo, because both the ent schema and the satellite message contract need these
// types and neither may import the secrets domain package (which reaches the
// ent client through the dimension logic).
//
// Nothing here ever carries a value. See adr/secrets/satellite-side-resolution.md.
package secretref

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"github.com/google/uuid"
)

// DeployReference is one secret a deploy resolved when it was created: which
// name, which secret won the walk, and the placeholder that stands for it in
// every rendered step of that deploy.
//
// TargetVariable is set when the secret was pinned for a secret-valued target
// variable rather than for a {{ secrets.NAME }} in the step sequence: it names
// the variable, whose recorded value on the deploy is Token.
type DeployReference struct {
	Name           string    `json:"name"`
	SecretID       uuid.UUID `json:"secret_id"`
	Scope          string    `json:"scope"`
	Backend        string    `json:"backend"`
	Token          string    `json:"token"`
	TargetVariable string    `json:"target_variable,omitempty"`
}

// TokenRef says what a placeholder token in a job's config stands for: which
// backend to ask and for which key, plus the secret's name and scope so a
// failure to resolve it can be reported without naming the key.
type TokenRef struct {
	Backend     string `json:"backend"`      // instance name, as configured
	BackendType string `json:"backend_type"` // type name, which chooses the satellite's resolver
	BackendKey  string `json:"backend_key"`  // address of the value within the backend
	SecretName  string `json:"secret_name"`  // for messages
	Scope       string `json:"scope"`        // for messages
}

// TokensByName is the substitution map a deploy's {{ secrets.NAME }}
// references imply. A reference pinned for a target variable is not among
// them: its token reaches a step through the variable's value instead.
func TokensByName(refs []DeployReference) map[string]string {
	tokens := make(map[string]string, len(refs))
	for _, ref := range refs {
		if ref.TargetVariable != "" {
			continue
		}
		tokens[ref.Name] = ref.Token
	}
	return tokens
}

// ByTargetVariable is the references pinned for secret-valued target
// variables, by the variable's name.
func ByTargetVariable(refs []DeployReference) map[string]DeployReference {
	pinned := map[string]DeployReference{}
	for _, ref := range refs {
		if ref.TargetVariable != "" {
			pinned[ref.TargetVariable] = ref
		}
	}
	return pinned
}

// tokenPrefix and tokenSuffix frame a placeholder so it cannot be mistaken for
// a value, and so the satellite can recognise one in output it is masking.
const (
	tokenPrefix = "__LB_SECRET_"
	tokenSuffix = "__"
)

// NewToken is a fresh opaque placeholder. It carries no information about the
// secret it stands for; the token map does.
func NewToken() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("failed to generate secret token: %w", err)
	}
	return tokenPrefix + hex.EncodeToString(raw[:]) + tokenSuffix, nil
}

// WrapError names the secret an error concerns. The name and scope are what a
// user needs and what a deploy log may carry; the backend key is neither, so
// no caller has to remember which half is safe to mention.
func (r TokenRef) WrapError(err error) error {
	return fmt.Errorf("secret %s (%s scope): %w", r.SecretName, r.Scope, err)
}
