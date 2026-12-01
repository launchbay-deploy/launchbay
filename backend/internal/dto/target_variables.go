package dto

// ReplaceTargetVariablesRequestModel is all of an application's target
// variables, replacing the ones it has.
type ReplaceTargetVariablesRequestModel struct {
	Variables []TargetVariableRequestModel `json:"variables" doc:"Every target variable the application has after the change. Variables left out are removed."`
}

// TargetVariableRequestModel is one target variable to save.
type TargetVariableRequestModel struct {
	Name    string                            `json:"name" doc:"Read by steps as {{ vars.NAME }}. Letters, digits and underscores only, unique within the application." example:"target_server"`
	Entries []TargetVariableEntryRequestModel `json:"entries,omitempty" doc:"The variable's values and the deploy targets each applies to."`
}

// TargetVariableEntryRequestModel is one value of a target variable and the
// deploy targets it applies to.
type TargetVariableEntryRequestModel struct {
	Dimensions map[string][]string `json:"dimensions,omitempty" doc:"The deploy targets this entry applies to: for each dimension named, the values it applies to. A dimension not named matches anything, so an entry naming none is the default. Every dimension and value must be declared by the application's dimension group." example:"{\"environment\":[\"prod\"]}"`
	Value      *string             `json:"value,omitempty" doc:"The value, a literal string. An empty string is a value. Give either value or secret." example:"prod-server"`
	Secret     *string             `json:"secret,omitempty" doc:"The name of a secret, found by the scope walk from the application, whose placeholder a step reads in place of a value. Give either value or secret; a target variable's entries are all literals or all secrets." example:"DB_CREDS"`
	Priority   *int                `json:"priority,omitempty" doc:"0-99, default 50. For a deploy target, the entry with the highest priority applies, and among those the one naming the most dimensions." example:"50"`
}

// TargetVariablesResponseModel is all of an application's target variables.
type TargetVariablesResponseModel struct {
	Variables []TargetVariableResponseModel `json:"variables" doc:"The application's target variables. Empty when it has none."`
}

// TargetVariableResponseModel is one target variable.
type TargetVariableResponseModel struct {
	Name    string                             `json:"name" doc:"Read by steps as {{ vars.NAME }}"`
	Entries []TargetVariableEntryResponseModel `json:"entries" doc:"The variable's values and the deploy targets each applies to"`
}

// TargetVariableEntryResponseModel is one value of a target variable and the
// deploy targets it applies to.
type TargetVariableEntryResponseModel struct {
	Dimensions map[string][]string `json:"dimensions" doc:"The deploy targets this entry applies to: for each dimension named, the values it applies to. Empty for the default entry."`
	Value      *string             `json:"value,omitempty" doc:"The value, a literal string. Absent for a secret entry."`
	Secret     *string             `json:"secret,omitempty" doc:"The name of the secret the entry names. Absent for a literal entry."`
	Priority   int                 `json:"priority" doc:"0-99; higher wins"`
}

// TargetVariableValueResponseModel is what a target variable gives one deploy
// target: a literal value, or for a secret-valued target variable the secret
// its entry names. Never both, and never a secret's value or placeholder.
type TargetVariableValueResponseModel struct {
	Value  *string                            `json:"value,omitempty" doc:"The literal value. An empty string is a value. Absent for a secret-valued target variable."`
	Secret *TargetVariableSecretResponseModel `json:"secret,omitempty" doc:"The secret a secret-valued target variable gives. Absent for a literal value."`
}

// TargetVariableSecretResponseModel is the secret a secret-valued target
// variable gives a deploy target: its name and where it was found.
type TargetVariableSecretResponseModel struct {
	Name    string `json:"name" doc:"The secret's name" example:"DB_CREDS"`
	Scope   string `json:"scope" doc:"The scope the secret was found at: organization, application_group or application"`
	Backend string `json:"backend" doc:"The backend holding the secret"`
}

// TargetVariablesPreviewResponseModel is what a target variables document
// that has not been saved would give every valid combination of the
// application's dimension group. Rows are left out when the document has
// problems of its own other than ties and secrets no visible scope holds
// (a step sequence it would break is not the document's own problem): a
// table built from half of it would mislead.
type TargetVariablesPreviewResponseModel struct {
	Problems        []string                    `json:"problems" doc:"What would stop the document from being saved, the same messages saving it gives. Empty when it would save."`
	Dimensions      []string                    `json:"dimensions" doc:"The dimension group's dimensions other than open ones, in name order. Each row's dimension values are in this order. An open dimension is left out: no entry names one, so every value on it resolves alike."`
	Variables       []string                    `json:"variables" doc:"The target variables' names, in the document's order. Each row's cells are in this order."`
	Rows            []TargetVariablesPreviewRow `json:"rows" doc:"One row per valid combination, in the order the group gives them. Empty when the document has problems of its own other than ties and secrets no visible scope holds, which are shown on the cells they are on; a step sequence it would break leaves the rows in."`
	ReadBySteps     []bool                      `json:"read_by_steps" doc:"One per target variable, in the order of the preview's variables: whether the application's saved step sequence reads it. A deploy is refused when a variable its steps read has no value for its deploy target; a gap no step reads refuses nothing."`
	UndeclaredReads []string                    `json:"undeclared_reads" doc:"Target variable names the application's saved step sequence reads that the document does not declare, sorted. Every deploy is refused while there are any."`
}

// TargetVariablesPreviewRow is what every target variable gives one valid
// combination.
type TargetVariablesPreviewRow struct {
	Dimensions []string                     `json:"dimensions" doc:"The combination's value for each dimension, in the order of the preview's dimensions"`
	Cells      []TargetVariablesPreviewCell `json:"cells" doc:"One per target variable, in the order of the preview's variables"`
}

// TargetVariablesPreviewCell is one target variable's value for one valid
// combination: what the entry that applies gives and which entry that is,
// nothing when no entry matches, or the entries that tie with different
// values. What an entry gives has the deploy detail's shape
// (TargetVariableValueResponseModel): a literal value, or for a
// secret-valued target variable the secret a deploy would pin, never its
// value or placeholder.
type TargetVariablesPreviewCell struct {
	Value            *string                            `json:"value,omitempty" doc:"The literal value. Absent when the variable has no value here, entries tie, or the variable is secret-valued; an empty string is a value."`
	Secret           *TargetVariableSecretResponseModel `json:"secret,omitempty" doc:"For a secret-valued target variable, the secret the entry names as a deploy here would pin it: its name, the scope it is found at for this application, and its backend. Never its value."`
	UnpinnableSecret *string                            `json:"unpinnable_secret,omitempty" doc:"For a secret-valued target variable, the name the entry gives when no scope visible from the application holds a secret of that name (it was deleted after the target variable was saved, or is misspelt in a proposal), so it cannot be pinned. A deploy here is refused."`
	Entry            *int                               `json:"entry,omitempty" doc:"1-based position of the entry that applies"`
	TiedEntries      []int                              `json:"tied_entries,omitempty" doc:"1-based positions of the entries that tie here with different values, so none applies and saving is refused"`
}
