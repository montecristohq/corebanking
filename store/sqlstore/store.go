// Package sqlstore provides database persistence for the core banking system.
// Domain query methods are defined in the sibling files; this file holds
// only the Store wrapper type and package-level helpers.
package sqlstore

import (
	"errors"

	_ "modernc.org/sqlite" // register "sqlite" driver

	"gitlab.com/possumco/dbstore"
)

// Store wraps a dbstore.Store with domain-specific query methods.
type Store struct {
	*dbstore.Store
}

// Wrap creates a Store from an existing dbstore.Store.
func Wrap(s *dbstore.Store) *Store {
	return &Store{Store: s}
}

// errNotFound is returned when a required record is not found.
var errNotFound = errors.New("not found")

// boolInt converts a bool to 1/0 for INTEGER columns.
func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
