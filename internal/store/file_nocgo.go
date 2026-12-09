//go:build !cgo

package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"jumai/internal/model"
)

type FileStore struct {
	mu   sync.Mutex
	path string
}

// Open creates a pure-Go atomic JSON store when built with CGO_ENABLED=0.
func Open(dataDir string) (Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	fp := filepath.Join(dataDir, "jumai-state.json")
	fs := &FileStore{path: fp}
	if _, err := os.Stat(fp); os.IsNotExist(err) {
		initial := model.FullDatabaseState{
			Workspace: DefaultWorkspaceSnapshot(),
			Accounts:  []model.UserAccount{},
		}
		if err := fs.Save(initial); err != nil {
			return nil, err
		}
	}
	return fs, nil
}

func (f *FileStore) EngineName() string {
	return "Atomic JSON Store (Pure Go)"
}

func (f *FileStore) Path() string {
	return f.path
}

func (f *FileStore) Close() error {
	return nil
}

func (f *FileStore) Load() (model.FullDatabaseState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, err := os.ReadFile(f.path)
	if err != nil {
		return model.FullDatabaseState{}, err
	}
	var st model.FullDatabaseState
	if err := json.Unmarshal(raw, &st); err != nil {
		return model.FullDatabaseState{}, err
	}
	st.Workspace.Metadata = NormalizeMetadataConfig(st.Workspace.Metadata)
	st.Workspace.AI = NormalizeAIConfig(st.Workspace.AI)
	st.Workspace.RssSync.SeenItemsCount = len(st.Workspace.RssSync.SeenItems)
	return st, nil
}

func (f *FileStore) Save(state model.FullDatabaseState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp := f.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.path)
}
