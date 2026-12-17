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
