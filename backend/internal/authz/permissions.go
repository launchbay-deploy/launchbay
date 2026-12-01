// Package authz names the actions a role can be granted.
//
// The Role, Permission and RoleAssignment entities have existed for a while
// with free-form action strings and nothing enforcing them; only organization
// membership is checked today. This package is where the strings are written
// down, so that when enforcement arrives it has one vocabulary to work from
// rather than whatever each call site invented.
//
// Nothing here is enforced yet. See adr/authentication/authorization.md.
package authz

// Resource types an action applies to.
const (
	ResourceSecret = "secret"
)

// Scope levels a permission can be granted at. They mirror the levels a role
// assignment already carries.
const (
	ScopeOrganization     = "organization"
	ScopeApplicationGroup = "application_group"
	ScopeApplication      = "application"
)

// Secret actions.
//
// Reading a secret means reading its metadata: name, scope, and where the
// value is stored. No action grants reading a value, because no interface
// returns one. See adr/secrets/satellite-side-resolution.md.
const (
	ActionSecretRead   = "secret:read"
	ActionSecretWrite  = "secret:write"
	ActionSecretDelete = "secret:delete"
)

// Permission is one grantable action on one kind of resource.
type Permission struct {
	Action       string
	ResourceType string
	// Scopes are the levels this permission may be granted at.
	Scopes []string
}

// allScopes is every level, in widening order.
var allScopes = []string{ScopeApplication, ScopeApplicationGroup, ScopeOrganization}

// SecretPermissions is the secret vocabulary, grantable at every scope level a
// secret itself can live at.
func SecretPermissions() []Permission {
	return []Permission{
		{Action: ActionSecretRead, ResourceType: ResourceSecret, Scopes: allScopes},
		{Action: ActionSecretWrite, ResourceType: ResourceSecret, Scopes: allScopes},
		{Action: ActionSecretDelete, ResourceType: ResourceSecret, Scopes: allScopes},
	}
}
