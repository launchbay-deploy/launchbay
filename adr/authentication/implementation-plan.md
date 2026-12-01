# Authentication & Authorization Implementation Plan

## Executive Summary

This document outlines the implementation plan for adding authentication and authorization to the LaunchBay platform. The plan addresses three key areas identified in the ADR documents:

1. **User Authentication** - Username/password with support for multiple identity providers
2. **API Key Authentication** - Service account access via API keys
3. **Authorization** - Role-based access control at organization, application group, and application levels

## Current State

The LaunchBay API currently has:
- ✅ Complete REST API with organization-scoped routes
- ✅ User entity (but no authentication mechanism)
- ✅ Organization-based multi-tenancy
- ✅ Ent ORM with PostgreSQL
- ❌ No authentication middleware
- ❌ No authorization/permission system
- ❌ No token management

## Design Decisions

### Option Analysis: Authorization System

The ADR mentions two options for authorization:
1. **Internal authorization scheme** - Build custom RBAC system
2. **OpenFGA** - Use open-source authorization service

**Recommendation: Start with Internal Scheme**

Rationale:
- Simpler initial implementation
- No external service dependency
- Full control over permission model
- Easier to iterate and modify
- Can migrate to OpenFGA later if needed
- Better alignment with existing architecture (all services in-process)

We can revisit OpenFGA if:
- Permission model becomes too complex
- Performance issues with permission checks
- Need for real-time permission sync across multiple services

### Authentication Strategy

**Two Authentication Methods:**
1. **User Authentication** - JWT tokens for interactive users
2. **API Key Authentication** - Long-lived keys for service accounts

Both will use the same authorization system for permission checks.

## Database Schema Changes

### 1. New Ent Entities

#### UserIdentity
Stores authentication credentials for users (supports multiple auth methods per user).

```go
// ent/schema/useridentity.go
type UserIdentity struct {
    ent.Schema
}

func (UserIdentity) Fields() []ent.Field {
    return []ent.Field{
        field.Int("id"),
        field.UUID("public_id", uuid.UUID{}).Default(uuid.New).Unique(),
        field.String("provider").Comment("auth method: password, google, github, etc."),
        field.String("provider_user_id").Comment("username for password, oauth sub for providers"),
        field.String("password_hash").Optional().Sensitive().Comment("bcrypt hash for password provider"),
        field.JSON("metadata", map[string]interface{}{}).Optional().Comment("provider-specific metadata"),
        field.Time("created_at").Default(time.Now).Immutable(),
        field.Time("last_used_at").Optional(),
    }
}

func (UserIdentity) Edges() []ent.Edge {
    return []ent.Edge{
        edge.From("user", User.Type).Ref("identities").Unique().Required(),
    }
}

func (UserIdentity) Indexes() []ent.Index {
    return []ent.Index{
        index.Fields("provider", "provider_user_id").Unique(),
    }
}
```

#### APIKey
API keys for programmatic access, scoped to organizations.

```go
// ent/schema/apikey.go
type APIKey struct {
    ent.Schema
}

func (APIKey) Fields() []ent.Field {
    return []ent.Field{
        field.Int("id"),
        field.UUID("public_id", uuid.UUID{}).Default(uuid.New).Unique(),
        field.String("name").Comment("user-friendly name for the key"),
        field.String("key_hash").Unique().Comment("bcrypt hash of the API key"),
        field.String("key_prefix").Comment("first 8 chars of key for identification"),
        field.Bool("is_active").Default(true),
        field.Time("created_at").Default(time.Now).Immutable(),
        field.Time("last_used_at").Optional(),
        field.Time("expires_at").Optional().Comment("optional expiration time"),
    }
}

func (APIKey) Edges() []ent.Edge {
    return []ent.Edge{
        edge.From("organization", Organization.Type).Ref("api_keys").Unique().Required(),
        edge.From("created_by", User.Type).Ref("created_api_keys").Unique().Optional(),
    }
}
```

#### Role
Defines roles that can be assigned at different scopes.

```go
// ent/schema/role.go
type Role struct {
    ent.Schema
}

func (Role) Fields() []ent.Field {
    return []ent.Field{
        field.Int("id"),
        field.UUID("public_id", uuid.UUID{}).Default(uuid.New).Unique(),
        field.String("name").Comment("role name: admin, developer, viewer, deployer, etc."),
        field.String("description").Optional(),
        field.Enum("scope_type").Values("organization", "application_group", "application"),
        field.Time("created_at").Default(time.Now).Immutable(),
    }
}

func (Role) Edges() []ent.Edge {
    return []ent.Edge{
        edge.From("organization", Organization.Type).Ref("roles").Unique().Required(),
        edge.To("permissions", Permission.Type),
    }
}
```

#### Permission
Defines specific actions that roles can perform.

```go
// ent/schema/permission.go
type Permission struct {
    ent.Schema
}

func (Permission) Fields() []ent.Field {
    return []ent.Field{
        field.Int("id"),
        field.UUID("public_id", uuid.UUID{}).Default(uuid.New).Unique(),
        field.String("action").Comment("e.g., deploy_app, create_version, create_app, etc."),
        field.String("resource_type").Comment("e.g., application, version, deploy, etc."),
    }
}

func (Permission) Edges() []ent.Edge {
    return []ent.Edge{
        edge.From("roles", Role.Type).Ref("permissions"),
    }
}
```

#### RoleAssignment
Assigns roles to users or API keys at specific scopes.

```go
// ent/schema/roleassignment.go
type RoleAssignment struct {
    ent.Schema
}

func (RoleAssignment) Fields() []ent.Field {
    return []ent.Field{
        field.Int("id"),
        field.UUID("public_id", uuid.UUID{}).Default(uuid.New).Unique(),
        field.Enum("assignee_type").Values("user", "api_key"),
        field.String("scope_id").Optional().Comment("public_id of org/app_group/app, null for org-level"),
        field.Time("created_at").Default(time.Now).Immutable(),
    }
}

func (RoleAssignment) Edges() []ent.Edge {
    return []ent.Edge{
        edge.To("role", Role.Type).Unique().Required(),
        edge.From("user", User.Type).Ref("role_assignments").Unique(),
        edge.From("api_key", APIKey.Type).Ref("role_assignments").Unique(),
        edge.From("organization", Organization.Type).Ref("role_assignments").Unique().Required(),
    }
}
```

### 2. Schema Modifications

Update existing User entity to add identity relationship:

```go
// ent/schema/user.go - Add to existing Edges()
edge.To("identities", UserIdentity.Type),
edge.To("created_api_keys", APIKey.Type),
edge.To("role_assignments", RoleAssignment.Type),
```

Update Organization entity:

```go
// ent/schema/organization.go - Add to existing Edges()
edge.To("api_keys", APIKey.Type),
edge.To("roles", Role.Type),
edge.To("role_assignments", RoleAssignment.Type),
```

## Implementation Phases

### Phase 1: Database & Core Auth Infrastructure (Week 1)

**1.1 Create Ent Schemas**
- [ ] Create `UserIdentity` schema
- [ ] Create `APIKey` schema
- [ ] Create `Role` schema
- [ ] Create `Permission` schema
- [ ] Create `RoleAssignment` schema
- [ ] Update `User` schema with new edges
- [ ] Update `Organization` schema with new edges
- [ ] Run `go generate ./ent` to generate code
- [ ] Create database migration

**1.2 Create Auth Utilities**
- [ ] `internal/auth/jwt.go` - JWT token generation and validation
- [ ] `internal/auth/password.go` - Password hashing and verification (bcrypt)
- [ ] `internal/auth/apikey.go` - API key generation and validation
- [ ] `internal/auth/context.go` - Store/retrieve auth context from request context

**1.3 Create Auth DTOs**
```go
// internal/dto/auth.go
type LoginRequestModel struct {
    Username string `json:"username"`
    Password string `json:"password"`
}

type LoginResponseModel struct {
    AccessToken  string `json:"access_token"`
    RefreshToken string `json:"refresh_token"`
    ExpiresIn    int    `json:"expires_in"`
    TokenType    string `json:"token_type"` // "Bearer"
}

type RefreshTokenRequestModel struct {
    RefreshToken string `json:"refresh_token"`
}

type CreateAPIKeyRequestModel struct {
    Name      string  `json:"name"`
    ExpiresAt *string `json:"expires_at,omitempty"` // ISO8601 date
}

type CreateAPIKeyResponseModel struct {
    ID        string `json:"id"` // public_id
    Name      string `json:"name"`
    Key       string `json:"key"` // ONLY returned on creation
    KeyPrefix string `json:"key_prefix"`
    CreatedAt string `json:"created_at"`
    ExpiresAt string `json:"expires_at,omitempty"`
}

type APIKeyListResponseModel struct {
    ID        string `json:"id"` // public_id
    Name      string `json:"name"`
    KeyPrefix string `json:"key_prefix"`
    IsActive  bool   `json:"is_active"`
    CreatedAt string `json:"created_at"`
    LastUsedAt string `json:"last_used_at,omitempty"`
    ExpiresAt string `json:"expires_at,omitempty"`
}
```

### Phase 2: Authentication Endpoints (Week 1-2)

**2.1 Create Auth Repository**
- [ ] `internal/repository/auth_repository.go` - Data access for auth operations
  - `CreateUserIdentity(ctx, userID, provider, providerUserID, passwordHash)`
  - `GetUserIdentityByProvider(ctx, provider, providerUserID)`
  - `GetUserByUsername(ctx, username)`
  - `UpdateLastUsed(ctx, identityID)`

**2.2 Create API Key Repository**
- [ ] `internal/repository/apikey_repository.go`
  - `CreateAPIKey(ctx, orgID, name, keyHash, keyPrefix, expiresAt)`
  - `GetAPIKeyByPrefix(ctx, prefix)`
  - `ListAPIKeys(ctx, orgID)`
  - `UpdateLastUsed(ctx, keyID)`
  - `DeactivateAPIKey(ctx, keyID)`

**2.3 Create Auth Service**
- [ ] `internal/service/auth_service.go`
  - `Login(ctx, username, password) (*LoginResponse, error)`
  - `RefreshToken(ctx, refreshToken) (*LoginResponse, error)`
  - `ValidateToken(ctx, token) (*AuthContext, error)`
  - `ValidateAPIKey(ctx, key) (*AuthContext, error)`

**2.4 Create API Key Service**
- [ ] `internal/service/apikey_service.go`
  - `CreateAPIKey(ctx, orgID, userID, name, expiresAt) (*APIKey, string, error)` // returns entity and raw key
  - `ListAPIKeys(ctx, orgID) ([]*APIKey, error)`
  - `DeactivateAPIKey(ctx, orgID, keyID) error`

**2.5 Create Auth Handlers**
- [ ] `internal/handler/auth_handler.go`
  - `POST /api/v1/auth/login`
  - `POST /api/v1/auth/refresh`
  - `GET /api/v1/auth/me` - Get current user info

**2.6 Create API Key Handlers**
- [ ] `internal/handler/apikey_handler.go`
  - `POST /api/v1/organizations/{organization_id}/api-keys`
  - `GET /api/v1/organizations/{organization_id}/api-keys`
  - `GET /api/v1/organizations/{organization_id}/api-keys/{api_key_id}`
  - `DELETE /api/v1/organizations/{organization_id}/api-keys/{api_key_id}`

**2.7 Create Authentication Middleware**
- [ ] `internal/middleware/auth.go`
  - `AuthMiddleware()` - Validates JWT or API key, extracts auth context
  - `RequireAuth()` - Ensures user is authenticated
  - `OptionalAuth()` - Extracts auth if present, but doesn't require it

### Phase 3: Authorization System (Week 2)

**3.1 Create Default Permissions**

Define standard permissions as constants:
```go
// internal/auth/permissions.go
const (
    // Application permissions
    PermCreateApp    = "create_app"
    PermReadApp      = "read_app"
    PermUpdateApp    = "update_app"
    PermDeleteApp    = "delete_app"

    // Version permissions
    PermCreateVersion = "create_version"
    PermReadVersion   = "read_version"
    PermUpdateVersion = "update_version"
    PermDeleteVersion = "delete_version"

    // Deploy permissions
    PermDeployApp   = "deploy_app"
    PermReadDeploy  = "read_deploy"
    PermCancelDeploy = "cancel_deploy"

    // Application Group permissions
    PermCreateAppGroup = "create_app_group"
    PermReadAppGroup   = "read_app_group"
    PermUpdateAppGroup = "update_app_group"
    PermDeleteAppGroup = "delete_app_group"

    // Organization permissions
    PermReadOrg      = "read_org"
    PermUpdateOrg    = "update_org"
    PermManageUsers  = "manage_users"
    PermManageAPIKeys = "manage_api_keys"
    PermManageRoles  = "manage_roles"
)
```

**3.2 Create Default Roles**

Seeder script to create default roles per organization:
- **Organization Admin** - Full access to everything in org
- **Organization Developer** - Can create/deploy apps, create versions
- **Organization Viewer** - Read-only access
- **Application Group Admin** - Full access to specific app group
- **Application Admin** - Full access to specific application
- **Deployer** - Can only deploy existing versions

**3.3 Create Authorization Service**
- [ ] `internal/service/authorization_service.go`
  - `HasPermission(ctx, userOrAPIKeyID, action, resourceType, resourceID) bool`
  - `GetUserPermissions(ctx, userID, orgID) ([]Permission, error)`
  - `CheckPermission(ctx, action, resource) error` - Returns error if not authorized

**3.4 Create Role/Permission Repositories**
- [ ] `internal/repository/role_repository.go`
  - CRUD operations for roles
  - Assign/revoke permissions to/from roles
- [ ] `internal/repository/roleassignment_repository.go`
  - Assign roles to users/API keys
  - List role assignments
  - Revoke role assignments

**3.5 Create Authorization Middleware**
- [ ] `internal/middleware/authz.go`
  - `RequirePermission(action, resourceType)` - Middleware factory
  - Extracts resource ID from path parameters
  - Checks permission via authorization service

**3.6 Create Role Management Endpoints**
- [ ] `internal/handler/role_handler.go`
  - `GET /api/v1/organizations/{org_id}/roles`
  - `POST /api/v1/organizations/{org_id}/roles`
  - `GET /api/v1/organizations/{org_id}/roles/{role_id}`
  - `PUT /api/v1/organizations/{org_id}/roles/{role_id}`
  - `DELETE /api/v1/organizations/{org_id}/roles/{role_id}`

**3.7 Create Role Assignment Endpoints**
- [ ] `internal/handler/roleassignment_handler.go`
  - `POST /api/v1/organizations/{org_id}/users/{user_id}/roles` - Assign role to user
  - `GET /api/v1/organizations/{org_id}/users/{user_id}/roles` - List user's roles
  - `DELETE /api/v1/organizations/{org_id}/users/{user_id}/roles/{assignment_id}` - Revoke role
  - `POST /api/v1/organizations/{org_id}/api-keys/{key_id}/roles` - Assign role to API key
  - `GET /api/v1/organizations/{org_id}/api-keys/{key_id}/roles` - List API key's roles

### Phase 4: Integration & Migration (Week 3)

**4.1 Update Existing Handlers**
- [ ] Add auth middleware to all protected routes
- [ ] Add authorization checks to sensitive operations
- [ ] Update existing handlers to use auth context

Example:
```go
// Before
func (h *ApplicationHandler) CreateApplication(ctx context.Context, input *CreateApplicationInput) (*CreateApplicationOutput, error) {
    // ... create app
}

// After
func (h *ApplicationHandler) CreateApplication(ctx context.Context, input *CreateApplicationInput) (*CreateApplicationOutput, error) {
    // Auth middleware already validated token/key and set auth context
    authCtx := auth.GetAuthContext(ctx)

    // Check permission
    if err := h.authzService.CheckPermission(ctx, PermCreateApp, "application_group", input.Body.ApplicationGroupID); err != nil {
        return nil, huma.Error403Forbidden("insufficient permissions")
    }

    // ... create app
}
```

**4.2 Database Migration Strategy**

Since users already exist without authentication:
- [ ] Create migration script that creates default "password" identity for existing users
- [ ] Set temporary password or require password reset
- [ ] Assign default "Organization Admin" role to existing users

**4.3 Update Tests**
- [ ] Add auth utilities to test helpers
- [ ] Create test users with identities
- [ ] Generate test JWT tokens
- [ ] Update e2e tests to include auth headers
- [ ] Add specific auth/authz test cases

**4.4 Seeder Updates**
- [ ] Update seeder to create user identities
- [ ] Create default roles and permissions
- [ ] Assign roles to seeded users

### Phase 5: Documentation & Polish (Week 3-4)

**5.1 API Documentation**
- [ ] Update OpenAPI spec with auth endpoints
- [ ] Document authentication schemes (Bearer token, API key)
- [ ] Add security requirements to protected endpoints

**5.2 User Documentation**
- [ ] How to authenticate
- [ ] How to create API keys
- [ ] Role and permission model explanation
- [ ] Migration guide for existing users

**5.3 Configuration**
- [ ] Add JWT signing key configuration
- [ ] Add token expiration configuration
- [ ] Add API key length/format configuration

**5.4 Security Hardening**
- [ ] Rate limiting on login endpoint
- [ ] Account lockout after failed attempts
- [ ] Audit logging for auth events
- [ ] Secure password requirements
- [ ] API key rotation mechanism

## Security Considerations

### Token Security
- **JWT Signing**: Use RS256 (RSA) or HS256 (HMAC) with strong secret
- **Token Expiration**: Access tokens expire in 1 hour, refresh tokens in 7 days
- **Token Storage**: Never log or expose tokens in error messages

### Password Security
- **Hashing**: bcrypt with cost factor 12
- **Requirements**: Minimum 8 characters, complexity requirements
- **Storage**: Password hashes are marked `Sensitive()` in Ent

### API Key Security
- **Format**: `launchbay_<random_32_bytes_hex>` (prefix for identification)
- **Storage**: Only hash stored in DB, full key shown once on creation
- **Prefix**: First 8 chars stored for user identification (e.g., "launchbay_a1b2c3d4...")

### Authorization Security
- **Principle of Least Privilege**: Default to most restrictive permissions
- **Hierarchical Permissions**: Organization admin > app group admin > app admin
- **Resource Isolation**: Users can only access resources in their organization

## Testing Strategy

### Unit Tests
- Password hashing/verification
- JWT generation/validation
- API key generation/validation
- Permission checking logic

### Integration Tests
- User login flow
- API key creation and usage
- Role assignment and permission checks
- Token refresh

### E2E Tests
- Full authentication flow
- Protected endpoint access
- Permission denial scenarios
- Multi-user scenarios

## Configuration Variables

Add to `internal/config/config.go`:

```go
type Config struct {
    // ... existing fields

    // JWT Configuration
    JWTSecret            string `envconfig:"JWT_SECRET" required:"true"`
    JWTAccessExpiration  int    `envconfig:"JWT_ACCESS_EXPIRATION" default:"3600"`     // 1 hour
    JWTRefreshExpiration int    `envconfig:"JWT_REFRESH_EXPIRATION" default:"604800"`  // 7 days

    // Password Configuration
    PasswordMinLength int `envconfig:"PASSWORD_MIN_LENGTH" default:"8"`

    // API Key Configuration
    APIKeyLength int `envconfig:"API_KEY_LENGTH" default:"32"` // bytes
}
```

## Rollout Plan

### Development
1. Create feature branch `feature/authentication`
2. Implement phases 1-3
3. Test locally with docker-compose
4. Update all e2e tests

### Staging
1. Run database migrations
2. Create default roles and permissions
3. Migrate existing users
4. Test with staging data

### Production
1. Schedule maintenance window
2. Backup database
3. Run migrations
4. Create default roles
5. Notify users to set passwords
6. Monitor for issues

## Open Questions

1. **Multi-tenancy for Users**: Should a user be able to belong to multiple organizations?
   - Current implementation: One user per organization
   - Recommendation: Keep simple for now, revisit if needed

2. **OAuth Providers**: Which OAuth providers to support initially?
   - Recommendation: Start with username/password, add Google/GitHub in Phase 6

3. **Password Reset**: How to handle password reset without email?
   - Recommendation: Admin can reset user passwords, add email later

4. **API Key Scoping**: Should API keys have more granular permissions than roles?
   - Recommendation: Use same role system, can enhance later

5. **Session Management**: Should we track active sessions?
   - Recommendation: Not initially, add if needed for security

## Future Enhancements (Post-MVP)

### Phase 6: Enhanced Authentication
- [ ] OAuth 2.0 support (Google, GitHub, GitLab)
- [ ] SAML for enterprise SSO
- [ ] Multi-factor authentication (TOTP)

### Phase 7: Advanced Authorization
- [ ] Attribute-based access control (ABAC)
- [ ] Custom permission policies
- [ ] Temporary permission grants
- [ ] Permission inheritance

### Phase 8: Audit & Compliance
- [ ] Comprehensive audit logging
- [ ] Permission change history
- [ ] Compliance reports
- [ ] Session management UI

### Phase 9: Migration to OpenFGA (if needed)
- [ ] Evaluate OpenFGA integration
- [ ] Migrate permission model
- [ ] Update authorization service
- [ ] Performance comparison

## Success Metrics

- [ ] All existing e2e tests pass with authentication
- [ ] Zero authentication bypasses (verified by security audit)
- [ ] Login latency < 200ms
- [ ] Permission check latency < 50ms
- [ ] 100% of API endpoints protected
- [ ] Documentation complete and reviewed

## Timeline Summary

| Phase | Duration | Dependencies |
|-------|----------|--------------|
| Phase 1: Database & Infrastructure | 3 days | None |
| Phase 2: Authentication Endpoints | 4 days | Phase 1 |
| Phase 3: Authorization System | 4 days | Phase 1 |
| Phase 4: Integration & Migration | 3 days | Phases 2, 3 |
| Phase 5: Documentation & Polish | 2 days | Phase 4 |
| **Total** | **~3 weeks** | |

## Conclusion

This implementation plan provides a comprehensive approach to adding authentication and authorization to LaunchBay. The phased approach allows for incremental development and testing, while the use of standard patterns (JWT, RBAC) ensures security and maintainability.

The plan prioritizes:
1. **Security** - Modern best practices for auth/authz
2. **Simplicity** - Start with internal implementation
3. **Extensibility** - Design allows future enhancements
4. **Consistency** - Follows existing LaunchBay patterns

Next steps:
1. Review and approve this plan
2. Create implementation tasks/tickets
3. Begin Phase 1 development
