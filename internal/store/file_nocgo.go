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
	mu     sync.Mutex
	path   string
	closed bool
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
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return nil
}

func (f *FileStore) Load() (model.FullDatabaseState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return model.FullDatabaseState{}, ErrStoreClosed
	}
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
	if st.Workspace.Series == nil {
		st.Workspace.Series = []model.Series{}
	}
	if st.Workspace.QualityProfiles == nil {
		st.Workspace.QualityProfiles = []model.QualityProfile{}
	}
	if st.Workspace.Indexers == nil {
		st.Workspace.Indexers = []model.Indexer{}
	}
	if st.Workspace.DownloadClients == nil {
		st.Workspace.DownloadClients = []model.DownloadClient{}
	}
	if st.Workspace.RootFolders == nil {
		st.Workspace.RootFolders = []model.RootFolder{}
	}
	if st.Workspace.Queue == nil {
		st.Workspace.Queue = []model.QueueItem{}
	}
	if st.Workspace.History == nil {
		st.Workspace.History = []model.HistoryRecord{}
	}
	if st.Workspace.Blocklist == nil {
		st.Workspace.Blocklist = []model.BlocklistItem{}
	}
	if st.Workspace.Catalog == nil {
		st.Workspace.Catalog = []model.CatalogSeriesItem{}
	}
	if st.Workspace.Notifications == nil {
		st.Workspace.Notifications = []model.NotificationItem{}
	}
	if st.Workspace.ScheduledTasks == nil {
		st.Workspace.ScheduledTasks = []model.ScheduledTaskInfo{}
	}
	if st.Accounts == nil {
		st.Accounts = []model.UserAccount{}
	}
	return st, nil
}

func (f *FileStore) Save(state model.FullDatabaseState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return ErrStoreClosed
	}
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
