# Database directives
- All database models should have a guid as the public id (the db field should always be `public_id` but publicly it should be `id`), the internal id of a table should never ever be exposed in a rest api nor used in public input/output models. However, use the default auto-incrementing integer as the internal id field
- Use Ent as ORM
- Always use postgres

# Model directives
- All view models (models used in the rest api) should separate between input and output models (use suffix `RequestModel` and `ResponseModel`)
- All response models should have a `List` and a `Detail` variant. The detail variant should be used as a response when Creating, Updating and getting a single item, and the list response should be used when listing all items
- All entities (except organizations themselves) must have a relation to an organization
- All rest api paths include "organizations/{organization_id}/", so that all organization-specific routes are prefixed with the organization id. 
- This also means that Create, Update payloads should not include the organization id as itshould be inferred from the organization id in the path. Response payloads should also exclude the organization id.
- Detail endpoint should not use a generid "id" path parameter, but a specific one such as "application-id", "user-id", etc.

# General
- Always check that the api compiles after having made changes
- Always check that e2e tests succeed after having made changes
- Rest api responses for create operations should return a 201 status code
- When building, make sure artifacts are always placed in "bin", not in repo root

# Routing and paths
- Openapi spec should be available on the root path, for example http://localhost:8080/openapi.json when running locally
- All route paths should include prefix "api/v1"
- Openapi spec should point to the "full path", for example, `/api/v1/organizations` so that clients using the openapi spec do not need any special path prefix configuration
- each route should have the prefix "api/v1", but huma itself should be registered at the "root".
- Exception: the MCP server (`/mcp`) and its OAuth endpoints (`/oauth/*`, `/.well-known/*`) live at the root on purpose. The well-known paths are fixed by RFC 8414/9728. Grant tokens are only accepted outside `/api/v1`, and `/api/v1` tokens are only accepted inside it. None of them are in the OpenAPI spec. Do not move them under `/api/v1`. See `adr/authentication/mcp-oauth.md`.

# Route table
- The route table lives in `internal/api`. The server (`cmd/api`), the OpenAPI dump (`cmd/openapi`) and the org-scope coverage test all register from that one definition - add a route there, not in a handler's own list.

# OpenAPI spec
- `frontend/openapi.json` is generated, not hand-edited. Regenerate with `go run ./cmd/openapi -o ../frontend/openapi.json`; CI fails if it drifts from the code.
- After a change to the API surface, regenerate the frontend client too: `cd ../frontend && npm run generate-client`
