// Package precondition holds what every configuration endpoint shares for
// conditional writes and dry runs: the ETag of a stored resource, the
// required If-Match header, and the dry_run query parameter. See
// adr/optimistic-concurrency/if-match.md.
package precondition

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// Matches reports whether an If-Match header value names the resource whose
// ETag is current. The header may list several ETags, quoted or not. A weak
// ETag is compared as if it were strong, because launchbay only issues
// strong ones and something in between may have weakened it. `*` names no
// version, so it never matches: a client has to say what it read.
func Matches(header, current string) bool {
	for _, value := range strings.Split(header, ",") {
		if Bare(value) == current {
			return true
		}
	}
	return false
}

// Bare is one ETag as a client may send it, quoted, weak or padded, reduced
// to the value launchbay issued.
func Bare(etag string) string {
	return strings.Trim(strings.TrimPrefix(strings.TrimSpace(etag), "W/"), `"`)
}

// ErrStale is returned by a write whose If-Match names a version of the
// resource other than the stored one.
var ErrStale = errors.New("the resource has changed since it was read")

// Check returns ErrStale unless ifMatch names resource as it is stored. A
// write calls it after locking the resource and before changing it.
func Check(ifMatch string, resource any) error {
	if !Matches(ifMatch, ETag(resource)) {
		return ErrStale
	}
	return nil
}

// ETag is the ETag of a stored resource: a checksum of its JSON form. Maps
// encode with sorted keys, so equal resources always have equal ETags.
func ETag(resource any) string {
	encoded, err := json.Marshal(resource)
	if err != nil {
		// Everything stored is JSON already; this cannot happen.
		panic(fmt.Sprintf("precondition: resource is not JSON: %v", err))
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:16])
}

// Header is how an ETag is written in a response header: quoted.
func Header(etag string) string {
	return `"` + etag + `"`
}

// IfMatch is embedded in the input of every write that must name the version
// of the resource it replaces. Embedding it is enough: a request without the
// header is refused with 428 before the handler runs.
type IfMatch struct {
	Value string `header:"If-Match" doc:"Required. The ETag of the resource as last read. A write without it is refused with 428, and one naming an older version with 412."`
}

// Resolve refuses a write that does not say which version it replaces. The
// header is not marked required in the schema because huma would then answer
// 422; HTTP has 428 for exactly this.
func (m *IfMatch) Resolve(huma.Context) []error {
	if strings.TrimSpace(m.Value) == "" {
		return []error{missingIfMatch{}}
	}
	return nil
}

// missingIfMatch is the 428 for a write without If-Match.
type missingIfMatch struct{}

func (missingIfMatch) Error() string {
	return "If-Match is required: read the resource first and send the ETag it came with"
}

func (missingIfMatch) GetStatus() int { return http.StatusPreconditionRequired }

func (e missingIfMatch) ErrorDetail() *huma.ErrorDetail {
	return &huma.ErrorDetail{Message: e.Error(), Location: "header.If-Match"}
}

// DryRun is embedded in the input of every write that can be tried without
// keeping it.
type DryRun struct {
	Enabled bool `query:"dry_run" doc:"Run the whole request, every check included, and answer exactly as it would, but keep nothing."`
}

// StaleError turns ErrStale into the 412 a client gets for it, and leaves
// any other error alone.
func StaleError(err error) error {
	if errors.Is(err, ErrStale) {
		return huma.NewError(http.StatusPreconditionFailed,
			"the resource has changed since it was read: read it again, reapply your change and send its new ETag")
	}
	return err
}

// WriteErrors are the statuses a conditional write adds to an operation's
// documented responses.
var WriteErrors = []int{http.StatusPreconditionFailed, http.StatusPreconditionRequired}
