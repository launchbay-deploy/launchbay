package e2e

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Tests written before writes needed If-Match update and delete resources
// without caring about concurrency. Their request helpers send what a client
// that reads before it writes would: the ETag a GET of the same resource
// returns. Tests about If-Match itself send their own.

var (
	// conditionalWrite matches the updates and deletes these older tests make
	// that need If-Match: those of applications, their target variables and
	// dimension groups.
	conditionalWrite = regexp.MustCompile(`/((applications|dimension-groups)/[0-9a-f-]{36}|applications/[0-9a-f-]{36}/target-variables)$`)
	// reassignWrite matches reassigning an application's dimension group,
	// which needs the application's ETag.
	reassignWrite = regexp.MustCompile(`^(.*/applications/[0-9a-f-]{36})/reassign-dimension-group$`)
)

// ifMatchSource is the path whose ETag method on path must send as If-Match,
// and whether it needs one at all.
func ifMatchSource(method, path string) (string, bool) {
	path = strings.SplitN(path, "?", 2)[0]
	if (method == http.MethodPut || method == http.MethodDelete) && conditionalWrite.MatchString(path) {
		return path, true
	}
	if m := reassignWrite.FindStringSubmatch(path); method == http.MethodPost && m != nil {
		return m[1], true
	}
	return "", false
}

// needsIfMatch reports whether method on path needs If-Match.
func needsIfMatch(method, path string) bool {
	_, ok := ifMatchSource(method, path)
	return ok
}

// currentIfMatch is the If-Match to send with method on path through router:
// the current ETag of what it changes, or "" when the request needs none.
func currentIfMatch(t *testing.T, router http.Handler, method, path string) string {
	t.Helper()
	source, ok := ifMatchSource(method, path)
	if !ok {
		return ""
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, source, nil))
	// A write to something that does not exist still has to name a version
	// to get past If-Match to its 404; no resource has this one.
	if recorder.Code == http.StatusNotFound {
		return `"none"`
	}
	require.Equal(t, http.StatusOK, recorder.Code, "reading %s for its ETag: %s", source, recorder.Body.String())
	return recorder.Header().Get("ETag")
}

// quoted is an ETag as an If-Match header carries it.
func quoted(etag string) string {
	return `"` + etag + `"`
}
