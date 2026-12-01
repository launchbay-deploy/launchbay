package service

import (
	"fmt"
	"strings"

	apperrors "launchbay/internal/errors"

	"github.com/google/uuid"
)

// resolveByIDOrName finds the one of items whose ID or name is idOrName, for
// the lookups connected apps make by whatever the user called something.
// what names the kind of thing in the error, which lists every name there is.
func resolveByIDOrName[T any](items []T, idOrName, what string, id func(T) uuid.UUID, name func(T) string) (*T, error) {
	idOrName = strings.TrimSpace(idOrName)
	names := make([]string, len(items))
	for i := range items {
		if id(items[i]).String() == idOrName || name(items[i]) == idOrName {
			return &items[i], nil
		}
		names[i] = name(items[i])
	}
	return nil, apperrors.NewNotFoundError(fmt.Sprintf("no %s %q; there are: %s", what, idOrName, strings.Join(names, ", ")))
}
