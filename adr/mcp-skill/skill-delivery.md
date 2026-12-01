# The skill is delivered through the MCP server, and its reference material stays there

Launchbay gives connected apps a **skill** (see `backend/CONTEXT.md`) that teaches their model to author step sequences, step types, dimension groups, deployment rules and target variables. A read-scoped MCP tool returns the skill's files in its response. Claude Code writes them to disk, and on Claude Desktop or claude.ai the model zips them for the user to upload. The skill itself is thin: it says when to act and tells the model to call `get_guide(topic)` for reference material. The guides are the docs in `docs/`, copied into the backend by a generate step with a CI drift check, so the skill, the human docs and the installation's version always agree.

## Considered options

- **Publish the skill on a public website or in a plugin marketplace.** Rejected: everything a connected app learns about launchbay should sit behind a grant. A public skill would also describe whatever version the website has, not the installation the user connects to.
- **Have launchbay build and serve a zip.** Rejected: it adds file building and temporary download URLs to the API for something the connected app can do itself.
- **Put the full reference material in the skill.** Rejected: an installed copy goes stale when the installation upgrades. With the reference material on the server, a stale skill only means outdated advice about when to act. The skill's frontmatter records the installation version, `get_guide` returns the current one, and when they differ the model asks the user to reinstall.
- **Serve the guides as MCP resources.** Rejected for now: not every connected app supports resources, but every one supports tools.
- **Separate guides written for connected apps.** Rejected: two sources would drift. Gaps found while writing the skill get fixed in the human docs.
