package dbschema

import (
	"context"
	"fmt"
	"strings"
)

// agentTablesBecomeSatellites renames the agent tables to the satellite
// tables (#43), keeping their rows.
//
// The remote component was called an agent until 2.0. Its three tables, the
// agent_id column on its jobs, and every constraint, index and identity
// sequence named after them are renamed so that they carry exactly the names
// the schema now generates, and the schema migration that follows finds
// nothing to change. Without this, the schema migration would create empty
// satellite tables next to the old ones.
var agentTablesBecomeSatellites = DataMigration{
	ID: "0003-agent-tables-become-satellites",
	Run: func(ctx context.Context, tx Tx) error {
		hasAgents, err := tableExists(ctx, tx, "agents")
		if err != nil {
			return err
		}
		if !hasAgents {
			// A database created by this version, or with no tables yet.
			return nil
		}

		for _, stmt := range []string{
			`ALTER TABLE agents RENAME TO satellites`,
			`ALTER TABLE agent_jobs RENAME TO satellite_jobs`,
			`ALTER TABLE agent_tokens RENAME TO satellite_tokens`,
			`ALTER TABLE satellite_jobs RENAME COLUMN agent_id TO satellite_id`,
		} {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", stmt, err)
			}
		}

		// Constraints first: renaming a primary key or unique constraint also
		// renames the index behind it, so those are gone from the index list
		// below by the time it is read.
		renames, err := agentNamedObjects(ctx, tx, `
			SELECT 'ALTER TABLE ' || quote_ident(t.relname) || ' RENAME CONSTRAINT ' || quote_ident(c.conname) || ' TO ', c.conname
			FROM pg_constraint c
			JOIN pg_class t ON t.oid = c.conrelid
			JOIN pg_namespace n ON n.oid = t.relnamespace
			WHERE n.nspname = current_schema() AND c.conname LIKE '%agent%'`)
		if err != nil {
			return fmt.Errorf("list constraints named after agents: %w", err)
		}
		if err := renameAll(ctx, tx, renames); err != nil {
			return err
		}

		renames, err = agentNamedObjects(ctx, tx, `
			SELECT CASE c.relkind WHEN 'S' THEN 'ALTER SEQUENCE ' ELSE 'ALTER INDEX ' END || quote_ident(c.relname) || ' RENAME TO ', c.relname
			FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = current_schema() AND c.relkind IN ('i', 'S') AND c.relname LIKE '%agent%'`)
		if err != nil {
			return fmt.Errorf("list indexes and sequences named after agents: %w", err)
		}
		return renameAll(ctx, tx, renames)
	},
}

// rename is one ALTER statement up to "TO ", and the name it renames.
type rename struct{ alter, name string }

func agentNamedObjects(ctx context.Context, tx Tx, query string) ([]rename, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var renames []rename
	for rows.Next() {
		var r rename
		if err := rows.Scan(&r.alter, &r.name); err != nil {
			return nil, err
		}
		renames = append(renames, r)
	}
	return renames, rows.Err()
}

func renameAll(ctx context.Context, tx Tx, renames []rename) error {
	for _, r := range renames {
		stmt := r.alter + quoteIdent(strings.ReplaceAll(r.name, "agent", "satellite"))
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("%s: %w", stmt, err)
		}
	}
	return nil
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// tableExists reports whether the current schema has a table.
func tableExists(ctx context.Context, tx Tx, table string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT 1 FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name = $1`, table)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), rows.Err()
}
