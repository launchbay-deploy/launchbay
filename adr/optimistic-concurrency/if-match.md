# Updates and deletes must name the version they replace

People in the GUI and connected apps acting through MCP edit the same step sequences, step types, dimension groups, applications (which carry their deployment rules) and target variables, and until now the last write won silently. For those resources, a GET returns an `ETag` that is a checksum of the stored resource. Every update and delete must send it back as `If-Match`. A mismatch is refused with `412 Precondition Failed`, and a request without `If-Match` gets `428 Precondition Required`. MCP tools return the ETag from their get tools and take it as an `etag` field on writes. A dry run through MCP returns the `etag` that was sent, the one to save with; REST's dry run answers with the `ETag` the proposed resource would have, and a dry-run create with an ID that was never stored. The same endpoints accept `?dry_run=true`, which runs the whole request, including the `If-Match` check, and rolls it back, so validating and saving can never disagree.

## Considered options

- **Optional `If-Match`.** Rejected: only clients that opt in would be protected, and a careless client could still overwrite silently. Making it required meant changing the GUI in the same release.
- **A revision column per table.** Rejected: it needs a migration per resource. A checksum needs no schema change.
- **huma's `conditional` package.** Not used: it would also add If-None-Match, If-Modified-Since and If-Unmodified-Since to every write without honouring them, it cannot answer 428, and it treats `If-Match: *` as a match, which would let a client skip the check. A small `precondition` package does just If-Match and dry runs.
- **Checks in MCP only.** Rejected: MCP mirrors REST (`adr/authentication/mcp-oauth.md`). A safeguard worth having belongs where every client gets it.
- **Separate `/validate` endpoints.** Rejected in favour of `dry_run` on the real endpoints, which shares one code path with saving.

## Consequences

- API-key scripts that update or delete these resources must GET first and send `If-Match`.
- Other resources still accept unconditional writes. Extend this to them when someone needs it, rather than all at once.
