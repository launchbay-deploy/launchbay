package dbschema

import (
	"context"
	"encoding/json"
	"fmt"

	"launchbay/internal/dto"
	"launchbay/internal/validation"
)

// semverVersioningBecomesVersionType retires applications.semver_versioning
// (#54), which the schema migration after it drops.
//
// The version type is now the only switch for semver ordering: an application
// orders its versions by semver exactly when its version type is semver. The
// flag defaulted to true and nothing in the UI changed it, so most
// applications without a version type were ordered by semver. Such an
// application keeps its ordering by getting the semver version type, but only
// where that changes nothing else: it must have versions, and every one of
// them must already be a valid semver version, either bare or all behind a
// "v" prefix. Otherwise the new version type would start refusing versions
// like the ones it has; it is left without one and is ordered by creation
// from now on.
//
// An application whose version type is already semver keeps it, and is
// ordered by semver even if the flag said otherwise: taking the version type
// away would stop validating its versions.
var semverVersioningBecomesVersionType = DataMigration{
	ID: "0004-semver-versioning-becomes-version-type",
	Run: func(ctx context.Context, tx Tx) error {
		hasFlag, err := columnExists(ctx, tx, "applications", "semver_versioning")
		if err != nil {
			return err
		}
		if !hasFlag {
			// A database created by this version, or with no tables yet.
			return nil
		}

		apps, err := semverOrderedWithoutVersionType(ctx, tx)
		if err != nil {
			return fmt.Errorf("list applications ordered by semver without a version type: %w", err)
		}
		for _, id := range apps {
			versions, err := versionsOf(ctx, tx, id)
			if err != nil {
				return fmt.Errorf("read the versions of application %d: %w", id, err)
			}
			versionType := semverVersionTypeFitting(versions)
			if versionType == nil {
				continue
			}
			encoded, err := json.Marshal(versionType)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE applications
				SET version_requirements = jsonb_set(
					CASE WHEN jsonb_typeof(version_requirements) = 'object' THEN version_requirements ELSE '{}'::jsonb END,
					'{version_type}', $1::jsonb)
				WHERE id = $2`, string(encoded), id); err != nil {
				return fmt.Errorf("give application %d the semver version type: %w", id, err)
			}
		}
		return nil
	},
}

func semverOrderedWithoutVersionType(ctx context.Context, tx Tx) ([]int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM applications
		WHERE semver_versioning
		  AND jsonb_typeof(version_requirements -> 'version_type') IS DISTINCT FROM 'object'
		ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func versionsOf(ctx context.Context, tx Tx, application int) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT version FROM versions WHERE application_versions = $1`, application)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var versions []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		versions = append(versions, v)
	}
	return versions, rows.Err()
}

// semverVersionTypeFitting is the semver version type every one of versions
// is valid for, bare or with a "v" prefix, or nil when there is none or there
// are no versions to go by.
func semverVersionTypeFitting(versions []string) *dto.VersionType {
	if len(versions) == 0 {
		return nil
	}
	v := "v"
	for _, prefix := range []*string{nil, &v} {
		versionType := &dto.VersionType{Type: "semver", Prefix: prefix}
		if allValid(versions, versionType) {
			return versionType
		}
	}
	return nil
}

func allValid(versions []string, versionType *dto.VersionType) bool {
	requirements := &dto.VersionRequirements{VersionType: versionType}
	for _, version := range versions {
		if validation.ValidateVersionAgainstRequirements(version, nil, requirements, false) != nil {
			return false
		}
	}
	return true
}
