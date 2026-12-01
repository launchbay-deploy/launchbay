// Package dbschema migrates the database to the current ent schema, together
// with the data changes that have to happen in the same step.
package dbschema

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/ent/schema"
	"launchbay/ent/user"

	"ariga.io/atlas/sql/migrate"
	atlas "ariga.io/atlas/sql/schema"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	entschema "entgo.io/ent/dialect/sql/schema"
)

// Migrate brings the database up to the current schema. Every process that
// migrates (the API, the seeder, the test templates) goes through here, so a
// data change attached to a schema change runs wherever the schema changes.
//
// Data migrations (see DataMigration) run first, so they can still see
// columns the schema is about to drop. If one fails, the schema is left as it
// was. They are serialised across processes; the schema step after them is
// not, which is fine as long as only the API drops columns.
func Migrate(ctx context.Context, client *ent.Client, opts ...entschema.MigrateOption) error {
	if err := RunDataMigrations(ctx, client, dataMigrations); err != nil {
		return err
	}
	opts = append(opts, entschema.WithApplyHook(backfillUserEmail, backfillApplicationNameKey))
	return client.Schema.Create(ctx, opts...)
}

// backfillUserEmailQuery copies email-shaped usernames into the email column.
//
// When several usernames differ only by case, one user gets the email and the
// others are left empty rather than failing the unique index. Linking used to
// compare the provider's email to the username exactly, so the user whose
// username is already lowercase is the one it used to match; failing that,
// the oldest. Only ASCII usernames are copied, where Postgres's lower() and
// the schema's Go lowercasing are guaranteed to agree.
const backfillUserEmailQuery = `
UPDATE users AS u
SET email = lower(u.username)
WHERE u.email IS NULL
  AND u.username ~ '^[[:ascii:]]+$'
  AND u.username ~ '^[^@[:space:]]+@[^@[:space:]]+\.[^@[:space:]]+$'
  AND u.id = (
    SELECT o.id FROM users AS o
    WHERE lower(o.username) = lower(u.username)
    ORDER BY o.username = lower(o.username) DESC, o.id
    LIMIT 1
  )`

// backfillUserEmail fills in users.email in the migration that adds the
// column, and only then: a later start must not refill an email someone
// cleared on purpose. It runs inside the migration's transaction.
func backfillUserEmail(next entschema.Applier) entschema.Applier {
	return entschema.ApplyFunc(func(ctx context.Context, conn dialect.ExecQuerier, plan *migrate.Plan) error {
		addsColumn := planAddsColumn(plan, user.Table, user.FieldEmail)

		if err := next.Apply(ctx, conn, plan); err != nil {
			return err
		}
		if !addsColumn {
			return nil
		}

		if err := conn.Exec(ctx, backfillUserEmailQuery, []any{}, nil); err != nil {
			return fmt.Errorf("backfill users.email: %w", err)
		}
		return nil
	})
}

// backfillApplicationNameKey fills in applications.name_key in the migration
// that adds the column, and only then: afterwards a schema hook keeps it in
// step with the name on every write. It runs inside the migration's
// transaction.
//
// Names are unique within an application group ignoring case from this
// migration on. If two names in one group already differ only by case, the
// migration fails before changing anything and names them, rather than
// picking a winner: which application should be renamed is not something a
// migration can know.
func backfillApplicationNameKey(next entschema.Applier) entschema.Applier {
	return entschema.ApplyFunc(func(ctx context.Context, conn dialect.ExecQuerier, plan *migrate.Plan) error {
		if !planAddsColumn(plan, application.Table, application.FieldNameKey) {
			return next.Apply(ctx, conn, plan)
		}

		names, err := readApplicationNames(ctx, conn)
		if err != nil {
			return fmt.Errorf("read application names: %w", err)
		}
		if err := caseOnlyDuplicates(names); err != nil {
			return err
		}

		if err := next.Apply(ctx, conn, plan); err != nil {
			return err
		}

		for _, n := range names {
			if err := conn.Exec(ctx, `UPDATE applications SET name_key = $1 WHERE id = $2`,
				[]any{schema.ApplicationNameKey(n.name), n.id}, nil); err != nil {
				return fmt.Errorf("backfill applications.name_key: %w", err)
			}
		}
		return nil
	})
}

type applicationName struct {
	id    int
	name  string
	group sql.NullInt64
	// groupName is only for saying which group a clash is in.
	groupName sql.NullString
}

func readApplicationNames(ctx context.Context, conn dialect.ExecQuerier) ([]applicationName, error) {
	var rows entsql.Rows
	query := `SELECT a.id, a.name, a.application_group_applications, g.name
		FROM applications AS a
		LEFT JOIN application_groups AS g ON g.id = a.application_group_applications
		ORDER BY a.id`
	if err := conn.Query(ctx, query, []any{}, &rows); err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []applicationName
	for rows.Next() {
		var n applicationName
		if err := rows.Scan(&n.id, &n.name, &n.group, &n.groupName); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	return names, rows.Err()
}

// caseOnlyDuplicates fails naming every set of applications in one group
// whose names differ only by case.
func caseOnlyDuplicates(names []applicationName) error {
	type slot struct {
		group int64
		key   string
	}
	bySlot := map[slot][]applicationName{}
	var order []slot
	for _, n := range names {
		if !n.group.Valid {
			continue
		}
		k := slot{n.group.Int64, schema.ApplicationNameKey(n.name)}
		if _, seen := bySlot[k]; !seen {
			order = append(order, k)
		}
		bySlot[k] = append(bySlot[k], n)
	}

	var clashes []string
	for _, k := range order {
		same := bySlot[k]
		if len(same) < 2 {
			continue
		}
		quoted := make([]string, len(same))
		for i, n := range same {
			quoted[i] = fmt.Sprintf("%q (id %d)", n.name, n.id)
		}
		clashes = append(clashes, fmt.Sprintf("in application group %q: %s",
			same[0].groupName.String, strings.Join(quoted, ", ")))
	}
	if len(clashes) == 0 {
		return nil
	}
	return fmt.Errorf("application names must now be unique within their group ignoring case, "+
		"and these differ only by case; rename all but one of each and start again: %s",
		strings.Join(clashes, "; "))
}

// planAddsColumn reports whether the plan adds the named column to an
// existing table.
func planAddsColumn(plan *migrate.Plan, table, column string) bool {
	for _, c := range plan.Changes {
		modify, ok := c.Source.(*atlas.ModifyTable)
		if !ok || modify.T.Name != table {
			continue
		}
		if atlas.Changes(modify.Changes).IndexAddColumn(column) != -1 {
			return true
		}
	}
	return false
}
