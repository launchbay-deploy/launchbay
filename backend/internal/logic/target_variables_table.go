package logic

import "launchbay/internal/targetvar"

// TargetVariablesRow is what every target variable gives one deploy target:
// Cells has one cell per variable, in the variables' order.
type TargetVariablesRow struct {
	Target map[string]string
	Cells  []TargetVariableCell
}

// TargetVariableCell is which entry of a target variable applies to a deploy
// target, as ApplicableEntry decides it, so a table built from these and a
// deploy can never disagree. Entry is its position, or -1 when no entry
// matches and the variable has no value there. Tied is the position of every
// entry that ties with a different value (see ApplicableEntry), nil when
// there is no conflict.
type TargetVariableCell struct {
	Entry int
	Tied  []int
}

// TargetVariablesTable resolves every target variable for every one of
// combinations, the valid combinations of the application's dimension group,
// keeping both orders. It is how the Variables tab previews a document before
// it is saved.
func TargetVariablesTable(variables []targetvar.TargetVariable, combinations []map[string]string) []TargetVariablesRow {
	rows := make([]TargetVariablesRow, 0, len(combinations))
	for _, combination := range combinations {
		cells := make([]TargetVariableCell, len(variables))
		for i, variable := range variables {
			index, tied, _ := ApplicableEntry(variable.Entries, combination)
			cells[i] = TargetVariableCell{Entry: index, Tied: tied}
		}
		rows = append(rows, TargetVariablesRow{Target: combination, Cells: cells})
	}
	return rows
}

// TargetVariableReads says which target variables a step sequence reads, given
// referenced, the names of those it reads without saying they are optional:
// read has one entry per variable, in the variables' order, and undeclared is
// every name in referenced the variables do not declare, in referenced's
// order. A deploy is refused when a variable it reads has no value for its
// deploy target, or when it reads one that is not declared at all (see
// TargetVariablesWithNoValue), so this is what lets a preview say which gaps
// matter.
func TargetVariableReads(variables []targetvar.TargetVariable, referenced []string) (read []bool, undeclared []string) {
	isReferenced := make(map[string]bool, len(referenced))
	for _, name := range referenced {
		isReferenced[name] = true
	}
	declared := make(map[string]bool, len(variables))
	read = make([]bool, len(variables))
	for i, variable := range variables {
		declared[variable.Name] = true
		read[i] = isReferenced[variable.Name]
	}
	undeclared = []string{}
	for _, name := range referenced {
		if !declared[name] {
			undeclared = append(undeclared, name)
		}
	}
	return read, undeclared
}
