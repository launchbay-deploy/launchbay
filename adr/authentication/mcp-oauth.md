# Launchbay is its own OAuth authorization server for MCP

Launchbay serves an MCP server at `/mcp` on the API, so that people can use Claude Desktop, claude.ai, Claude Code and other MCP clients as their own launchbay user. Those clients expect the MCP authorization spec: OAuth 2.1 with PKCE, discovered through protected-resource and authorization-server metadata. We make launchbay the authorization server. A client registers itself (Dynamic Client Registration), `/oauth/authorize` sends the user to a consent page in the SPA, the user signs in there with the installation's sign-in method and approves, and launchbay issues tokens tied to a stored **grant** (see `backend/CONTEXT.md`).

## Considered options

- **Send MCP clients straight to the identity provider.** Rejected for the reasons in `oidc-sign-in.md`: provider access tokens can't be validated uniformly (Google's are opaque, Entra's need a registered API scope), and it can't work in password mode. Hiding the provider behind launchbay means it works the same in both sign-in methods.
- **Personal access tokens pasted into client config.** Claude Desktop and claude.ai custom connectors expect OAuth, so this would only serve Claude Code and scripts. It may be added later for headless use.
- **Reusing the existing access and refresh JWTs.** Rejected: they can't be revoked short of deleting the user, and they don't record which client holds them. A long-lived credential held by an LLM client needs a revoke button and an audit trail.
- **Client ID Metadata Documents instead of DCR.** Preferred by the newer MCP spec, but clients are still adopting it; DCR works with every MCP client today. The consent screen is the real control, not registration. We can add CIMD next to DCR later.

## Consequences

- Launchbay gains an OAuth surface (`/.well-known/*`, `/oauth/register|authorize|token`). It is mounted only when an installation sets `MCP_ENABLED`, which also requires the new `API_PUBLIC_URL` because metadata must advertise absolute URLs. This may become an org setting later.
- Grant tokens are bound to the MCP server (RFC 8707 audience) and rejected on `/api/v1`. A later CLI browser login would reuse the same flow with a grant for the REST API.
- Grants carry scopes (`read`, `deploy`, `configure`). Roles aren't enforced yet, so today scopes are the only way to narrow what a connected app can do. Once roles are enforced, a grant can do only what both its scopes and the user's roles allow.
- MCP tools mirror the REST API and the GUI: the same operations, validation and limits, including edits in place, deletes and reassigning. MCP adds no restrictions of its own. A safeguard worth having belongs in REST, where every client gets it, and MCP inherits it. Tools that edit in place or delete are annotated `destructiveHint` and say in their description what they affect. That is a warning, not a restriction.
- `configure` (off by default, like `deploy`) covers writing step sequences, step types, dimension groups, deployment rules and target variables. It was added with the **skill** (see `adr/mcp-skill/skill-delivery.md`). Secret backends, secret values and satellites stay out of MCP.
- Disabling someone at the identity provider does not end their grants; they last until revoked, until 30 days unused, or until the user is deleted in launchbay. Same shape as the session gap in `oidc-sign-in.md`, with a longer window.
- MCP deploys go through the same deployment requirements and approvals as any other deploy, and record both the user and the connected app.
