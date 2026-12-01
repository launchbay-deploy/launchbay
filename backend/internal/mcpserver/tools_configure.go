package mcpserver

import (
	"errors"
	"fmt"
	"strings"

	"launchbay/internal/precondition"
)

// What the configure tools share. Each mirrors a REST write that requires
// If-Match and accepts ?dry_run=true (adr/optimistic-concurrency/if-match.md):
// the tool takes the If-Match value as etag and dry_run as itself, and turns
// REST's 428 and 412 into errors a model can act on.

// requireETag is the tool error REST answers with 428: a write must name the
// version it replaces, which readTool returns.
func requireETag(etag, readTool string) error {
	if strings.TrimSpace(etag) == "" {
		return fmt.Errorf("nothing was changed: etag is required. Read the current version with %s and send the etag it returns, so a change someone else made since is not overwritten", readTool)
	}
	return nil
}

// writeError is toolError for a write, with REST's 412 put in words: what
// the model read is out of date, so it must read again with readTool before
// writing.
func writeError(err error, readTool string) error {
	if errors.Is(err, precondition.ErrStale) {
		return fmt.Errorf("nothing was changed: it has changed since the etag you sent was read, possibly by someone in launchbay. Read it again with %s, apply your change to what it returns, and save with the new etag", readTool)
	}
	return fmt.Errorf("nothing was changed: %w", toolError(err))
}

// etagAfter is the etag to send with the next write: the one stored, or
// after a dry run, which stored nothing, the one sent, which matched it.
func etagAfter(dryRun bool, sent, stored string) string {
	if dryRun {
		return precondition.Bare(sent)
	}
	return stored
}

// outcome is a write's summary: done, or for a dry run, that it would have
// succeeded and changed nothing.
func outcome(dryRun bool, done string) string {
	if dryRun {
		return "Dry run: it would succeed, and nothing was changed. To do it, call again without dry_run, with the same etag if it takes one."
	}
	return done
}
