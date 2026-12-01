package dbschema

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"launchbay/internal/secrets"
)

// secretBindingsAreAllValues refuses to upgrade a database in which a secret
// still has a dimension binding narrower than "all values".
//
// Secrets lost their binding: which deploy target gets which secret is a
// target variable's job now. The schema migration that follows drops the
// column, and a secret bound to prod would from then on apply to every target,
// so a deploy to staging could silently start using prod's credentials. Nothing
// is converted automatically. The operator moves the choice into a target
// variable's secret entries on the previous version and starts again.
//
// It also refuses two secrets of one name in one scope. The overlap check
// already refused two "all values" bindings of one name, so none should
// exist, but the unique index the schema migration adds would otherwise fail
// with an error that names no secret.
var secretBindingsAreAllValues = DataMigration{
	ID: "0001-secret-bindings-are-all-values",
	Run: func(ctx context.Context, tx Tx) error {
		hasBinding, err := columnExists(ctx, tx, "secrets", "binding")
		if err != nil {
			return err
		}
		if !hasBinding {
			// A database created by this version, or with no secrets table yet.
			return nil
		}

		rows, err := readLegacySecrets(ctx, tx)
		if err != nil {
			return fmt.Errorf("read secrets: %w", err)
		}

		var bound []string
		byOwner := map[string][]legacySecret{}
		var owners []string
		for _, s := range rows {
			if !secrets.BindingIsAllValues(s.binding) {
				bound = append(bound, fmt.Sprintf("%s (%s): %s", s.name, s.owner, secrets.DescribeBinding(s.binding)))
			}
			key := s.ownerKey + "\x00" + s.name
			if _, seen := byOwner[key]; !seen {
				owners = append(owners, key)
			}
			byOwner[key] = append(byOwner[key], s)
		}
		if len(bound) > 0 {
			return fmt.Errorf("secrets can no longer be bound to dimension values, and these secrets are "+
				"bound to fewer than every deploy target: %s. Nothing was changed. On the previous version, "+
				"move each choice into a target variable with secret entries (docs/target-variables.md) "+
				"and delete these secrets or widen their binding to all values, then start again",
				strings.Join(bound, "; "))
		}

		var duplicates []string
		for _, key := range owners {
			if same := byOwner[key]; len(same) > 1 {
				duplicates = append(duplicates, fmt.Sprintf("%s (%s) %d times", same[0].name, same[0].owner, len(same)))
			}
		}
		if len(duplicates) > 0 {
			return fmt.Errorf("a secret name must now be unique within its scope, and these are not: %s. "+
				"Nothing was changed. Delete all but one of each on the previous version, then start again",
				strings.Join(duplicates, "; "))
		}
		return nil
	},
}

type legacySecret struct {
	name     string
	owner    string // the scope, as a person reads it
	ownerKey string // the scope, uniquely
	binding  map[string][]string
}

func readLegacySecrets(ctx context.Context, tx Tx) ([]legacySecret, error) {
	rows, err := tx.QueryContext(ctx, `SELECT s.name, s.scope, s.binding, o.name, g.name, a.name,
			s.scope || ':' || COALESCE(s.application_id, s.application_group_id, s.organization_id)
		FROM secrets AS s
		JOIN organizations AS o ON o.id = s.organization_id
		LEFT JOIN application_groups AS g ON g.id = s.application_group_id
		LEFT JOIN applications AS a ON a.id = s.application_id
		ORDER BY o.name, s.scope, g.name, a.name, s.name, s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []legacySecret
	for rows.Next() {
		var (
			name, scope, orgName string
			rawBinding           []byte
			groupName, appName   sql.NullString
		)
		var ownerKey string
		if err := rows.Scan(&name, &scope, &rawBinding, &orgName, &groupName, &appName, &ownerKey); err != nil {
			return nil, err
		}
		s := legacySecret{name: name, ownerKey: ownerKey}
		if len(rawBinding) > 0 {
			if err := json.Unmarshal(rawBinding, &s.binding); err != nil {
				return nil, fmt.Errorf("secret %s has a binding that is not valid JSON: %w", name, err)
			}
		}
		switch scope {
		case "application":
			s.owner = fmt.Sprintf("application %q in organization %q", appName.String, orgName)
		case "application_group":
			s.owner = fmt.Sprintf("application group %q in organization %q", groupName.String, orgName)
		default:
			s.owner = fmt.Sprintf("organization %q", orgName)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
