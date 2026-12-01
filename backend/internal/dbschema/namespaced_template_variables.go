package dbschema

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"

	"launchbay/internal/templatevar"
)

// stepSequencesUseNamespaces rewrites every application's stored step
// sequence from flat template variables to the namespaced ones, best-effort
// (templatevar.RewriteFlatNames), using the dimensions of the application's
// own dimension group.
//
// Deploys are not touched: each keeps the step sequence and the flat variables
// it was created with, which still match each other, so a deploy in flight or
// retried later renders as it always would. Registry step types are not
// rewritten either; their own spec has a separate, flat context.
//
// Authors are expected to review their step sequences after the upgrade. A
// name the rewrite could not have known about becomes version.metadata.<name>.
// See adr/target-variables/one-variable-model.md.
var stepSequencesUseNamespaces = DataMigration{
	ID: "0002-namespaced-template-variables",
	Run: func(ctx context.Context, tx Tx) error {
		for _, required := range [][2]string{
			{"applications", "step_sequence_definition"},
			{"applications", "dimension_group_id"},
			{"dimension_groups", "config"},
		} {
			exists, err := columnExists(ctx, tx, required[0], required[1])
			if err != nil {
				return err
			}
			if !exists {
				// A database with no applications table yet.
				return nil
			}
		}

		stored, err := readStepSequences(ctx, tx)
		if err != nil {
			return fmt.Errorf("read step sequences: %w", err)
		}
		for _, app := range stored {
			rewritten := templatevar.RewriteFlatNames(app.definition, app.dimensions)
			if reflect.DeepEqual(rewritten, app.definition) {
				continue
			}
			encoded, err := json.Marshal(rewritten)
			if err != nil {
				return fmt.Errorf("encode the step sequence of application %d: %w", app.id, err)
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE applications SET step_sequence_definition = $1 WHERE id = $2`,
				string(encoded), app.id); err != nil {
				return fmt.Errorf("save the step sequence of application %d: %w", app.id, err)
			}
		}
		return nil
	},
}

type storedStepSequence struct {
	id         int
	definition map[string]interface{}
	dimensions []string
}

// readStepSequences reads every application's step sequence, with the names
// of the dimensions its dimension group declares.
func readStepSequences(ctx context.Context, tx Tx) ([]storedStepSequence, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.id, a.step_sequence_definition, g.config
		FROM applications a JOIN dimension_groups g ON g.id = a.dimension_group_id
		WHERE a.step_sequence_definition IS NOT NULL
		ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []storedStepSequence
	for rows.Next() {
		var id int
		var definition, config []byte
		if err := rows.Scan(&id, &definition, &config); err != nil {
			return nil, err
		}

		// Numbers are kept as written, not made float64 and back.
		decoder := json.NewDecoder(bytes.NewReader(definition))
		decoder.UseNumber()
		var document map[string]interface{}
		// Not a JSON object: nothing a deploy could run, and nothing to
		// rewrite. Best-effort, so it is left as it is.
		if err := decoder.Decode(&document); err != nil || document == nil {
			continue
		}

		var group struct {
			Dimensions map[string]json.RawMessage `json:"dimensions"`
		}
		if len(config) > 0 {
			if err := json.Unmarshal(config, &group); err != nil {
				return nil, fmt.Errorf("application %d: decode its dimension group: %w", id, err)
			}
		}
		dimensions := make([]string, 0, len(group.Dimensions))
		for name := range group.Dimensions {
			dimensions = append(dimensions, name)
		}
		sort.Strings(dimensions)

		out = append(out, storedStepSequence{id: id, definition: document, dimensions: dimensions})
	}
	return out, rows.Err()
}
