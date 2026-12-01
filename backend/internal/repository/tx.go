package repository

import (
	"context"

	"launchbay/ent"
)

// inTx runs fn in a transaction and commits it, or rolls it back when dryRun
// is set, so a dry run does everything a real write does except keep it.
// Whatever fn reads back inside the transaction is what the write would
// have produced.
func inTx[T any](ctx context.Context, client *ent.Client, dryRun bool, fn func(tx *ent.Tx) (T, error)) (T, error) {
	var zero T
	tx, err := client.Tx(ctx)
	if err != nil {
		return zero, err
	}
	defer func() { _ = tx.Rollback() }()

	result, err := fn(tx)
	if err != nil {
		return zero, err
	}
	if dryRun {
		return result, nil
	}
	if err := tx.Commit(); err != nil {
		return zero, err
	}
	return result, nil
}
