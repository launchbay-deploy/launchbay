package e2e

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A fixed or rotating dimension's values are DNS labels, like an open
// value, and each is listed once. Anything else is refused when the group is
// saved, never rewritten.

func TestDimensionValues_DimensionGroupRefusesAValueThatIsNotADNSLabelOrIsRepeated(t *testing.T) {
	f := setupVariableNamesFixture(t)

	w := f.createDimensionGroup(t, "repeated", map[string][]string{"tier": {"dunk", "dunk", "dink"}})
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `dimension \"tier\" lists \"dunk\" more than once`)

	w = f.createDimensionGroup(t, "spaced", map[string][]string{"tier": {"dunk", "dunk ", ""}})
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `dimension \"tier\" lists \"\", \"dunk \": a dimension value must be a DNS label`)

	w = f.createDimensionGroup(t, "fine", map[string][]string{"tier": {"dunk", "dink"}})
	assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
}
