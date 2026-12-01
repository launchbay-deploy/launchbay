package logic

import (
	"launchbay/internal/targetvar"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTargetVariablesTable_ARowPerCombinationAndACellPerVariable(t *testing.T) {
	variables := []targetvar.TargetVariable{
		{Name: "target_server", Entries: []targetvar.Entry{
			entry("non-prod-server", 50, nil),
			entry("prod-server", 50, map[string][]string{"env": {"prod"}}),
		}},
		{Name: "region", Entries: []targetvar.Entry{
			entry("eu", 50, map[string][]string{"provider": {"azure"}}),
		}},
	}
	combinations := []map[string]string{
		{"env": "dev", "provider": "aws"},
		{"env": "prod", "provider": "azure"},
	}

	rows := TargetVariablesTable(variables, combinations)

	assert.Equal(t, []TargetVariablesRow{
		{Target: combinations[0], Cells: []TargetVariableCell{
			{Entry: 0},
			{Entry: -1},
		}},
		{Target: combinations[1], Cells: []TargetVariableCell{
			{Entry: 1},
			{Entry: 0},
		}},
	}, rows, "rows keep the combinations' order, cells the variables' order; no matching entry is -1")
}

func TestTargetVariablesTable_AConflictingTieNamesTheTiedEntries(t *testing.T) {
	variables := []targetvar.TargetVariable{
		{Name: "target_server", Entries: []targetvar.Entry{
			entry("prod-server", 50, map[string][]string{"env": {"prod"}}),
			entry("aws-server", 50, map[string][]string{"provider": {"aws"}}),
		}},
	}

	rows := TargetVariablesTable(variables, []map[string]string{prodAWS})

	assert.Equal(t, []TargetVariableCell{{Entry: 0, Tied: []int{0, 1}}}, rows[0].Cells)
}

func TestTargetVariablesTable_NoCombinationsIsNoRows(t *testing.T) {
	rows := TargetVariablesTable([]targetvar.TargetVariable{{Name: "x"}}, nil)
	assert.Empty(t, rows)
	assert.NotNil(t, rows)
}

func TestTargetVariableReads_SaysWhichVariablesAreReadAndWhichReadsAreUndeclared(t *testing.T) {
	variables := []targetvar.TargetVariable{
		{Name: "target_server"},
		{Name: "unread"},
		{Name: "region"},
	}

	read, undeclared := TargetVariableReads(variables, []string{"db_host", "region", "target_server", "zone"})

	assert.Equal(t, []bool{true, false, true}, read, "one per variable, in the variables' order")
	assert.Equal(t, []string{"db_host", "zone"}, undeclared, "read by a step but not declared, in referenced's order")
}

func TestTargetVariableReads_NothingReadIsNeverNil(t *testing.T) {
	read, undeclared := TargetVariableReads([]targetvar.TargetVariable{{Name: "a"}}, nil)
	assert.Equal(t, []bool{false}, read)
	assert.NotNil(t, undeclared, "an empty list, not null, in a response")
	assert.Empty(t, undeclared)
}
