package store

import "jumai/internal/model"

// Store abstracts durable persistence of Jumai's full database state.
type Store interface {
	Load() (model.FullDatabaseState, error)
	Save(state model.FullDatabaseState) error
	EngineName() string
	Path() string
	Close() error
}
