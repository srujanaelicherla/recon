// Package id creates time-ordered identifiers for primary keys.
package id

import "github.com/google/uuid"

func New() (uuid.UUID, error) {
	return uuid.NewV7()
}
