package store

import (
	"errors"

	"jumai/internal/model"
)

var ErrStoreClosed = errors.New("storage engine is closed")

// Store abstracts durable persistence of Jumai's full database state.
type Store interface {
	Load() (model.FullDatabaseState, error)
	Save(state model.FullDatabaseState) error
	EngineName() string
	Path() string
	Close() error
}

// BucketStore is an optional Store capability that persists only the specified logical buckets
// using row-level diff/upsert semantics to avoid full-table rewrites.
type BucketStore interface {
	Store
	SaveBuckets(state model.FullDatabaseState, buckets ...string) error
}
