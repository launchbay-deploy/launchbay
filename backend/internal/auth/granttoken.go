package auth

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// GrantAccessToken is the token type of an access token issued to a connected
// app under a grant. It is distinct from AccessToken so that neither kind can
// be validated as the other: ValidateToken demands AccessToken, and
// ValidateGrantAccessToken demands this.
const GrantAccessToken TokenType = "grant_access"

// GrantClaims are the claims of a grant access token.
//
// The audience is the one resource the grant is valid for (today the MCP
// server URL), and scope is space-separated as in RFC 9068.
type GrantClaims struct {
	UserID         uuid.UUID `json:"user_id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	GrantID        uuid.UUID `json:"grant_id"`
	Scope          string    `json:"scope"`
	TokenType      TokenType `json:"token_type"`
	jwt.RegisteredClaims
}

// Scopes returns the token's scopes as a list.
func (c *GrantClaims) Scopes() []string {
	return strings.Fields(c.Scope)
}

// GenerateGrantAccessToken signs an access token for a grant, bound to
// audience.
func GenerateGrantAccessToken(secret []byte, userID, orgID, grantID uuid.UUID, scopes []string, audience string, duration time.Duration) (string, time.Time, error) {
	now := time.Now()
	expires := now.Add(duration)
	claims := GrantClaims{
		UserID:         userID,
		OrganizationID: orgID,
		GrantID:        grantID,
		Scope:          strings.Join(scopes, " "),
		TokenType:      GrantAccessToken,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expires),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			Issuer:    "launchbay",
			Audience:  jwt.ClaimStrings{audience},
			ID:        uuid.NewString(),
		},
	}

	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed to sign token: %w", err)
	}
	return signed, expires, nil
}

// ValidateGrantAccessToken checks the signature, expiry, token type and that
// the audience is exactly audience. It does not check that the grant is still
// alive; that needs the database.
func ValidateGrantAccessToken(secret []byte, tokenString, audience string) (*GrantClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &GrantClaims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return secret, nil
	}, jwt.WithAudience(audience), jwt.WithExpirationRequired())
	if err != nil {
		return nil, fmt.Errorf("failed to parse token: %w", err)
	}

	claims, ok := token.Claims.(*GrantClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token")
	}
	if claims.TokenType != GrantAccessToken {
		return nil, fmt.Errorf("invalid token type: expected %s, got %s", GrantAccessToken, claims.TokenType)
	}
	if claims.GrantID == uuid.Nil || !slices.Equal(claims.Audience, jwt.ClaimStrings{audience}) {
		return nil, fmt.Errorf("invalid token")
	}
	return claims, nil
}
