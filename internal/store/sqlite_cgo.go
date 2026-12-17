//go:build cgo

package store

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>

static int jumai_bind_text(sqlite3_stmt *stmt, int idx, const char *val, int len) {
	return sqlite3_bind_text(stmt, idx, val, len, SQLITE_TRANSIENT);
}
*/
import "C"

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"jumai/internal/model"
)

type SQLiteStore struct {
	mu   sync.Mutex
	path string
	db   *C.sqlite3
}

// Open initializes a native SQLite3 database with WAL journaling and normalized entity tables.
func Open(dataDir string) (Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dataDir, "jumai.db")
	cPath := C.CString(dbPath)
	defer C.free(unsafe.Pointer(cPath))

	var db *C.sqlite3
	rc := C.sqlite3_open_v2(
		cPath,
		&db,
		C.SQLITE_OPEN_READWRITE|C.SQLITE_OPEN_CREATE|C.SQLITE_OPEN_FULLMUTEX,
		nil,
	)
	if rc != C.SQLITE_OK {
		errMsg := "sqlite open failed"
		if db != nil {
			errMsg = C.GoString(C.sqlite3_errmsg(db))
			C.sqlite3_close(db)
		}
		return nil, fmt.Errorf("open sqlite %s: %s", dbPath, errMsg)
	}

	s := &SQLiteStore{path: dbPath, db: db}
	if err := s.initSchema(); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *SQLiteStore) EngineName() string {
	return fmt.Sprintf("SQLite %s (WAL)", C.GoString(C.sqlite3_libversion()))
}

func (s *SQLiteStore) Path() string {
	return s.path
}

func (s *SQLiteStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		C.sqlite3_close(s.db)
		s.db = nil
	}
	return nil
}

func (s *SQLiteStore) execSQL(sqlStr string) error {
	if s.db == nil {
		return ErrStoreClosed
	}
	cSQL := C.CString(sqlStr)
	defer C.free(unsafe.Pointer(cSQL))
	var errMsg *C.char
	rc := C.sqlite3_exec(s.db, cSQL, nil, nil, &errMsg)
	if rc != C.SQLITE_OK {
		msg := "sqlite exec error"
		if errMsg != nil {
			msg = C.GoString(errMsg)
			C.sqlite3_free(unsafe.Pointer(errMsg))
		}
		return errors.New(msg)
	}
	return nil
}

func (s *SQLiteStore) initSchema() error {
	schema := `
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA busy_timeout = 5000;

CREATE TABLE IF NOT EXISTS kv_records (
	bucket TEXT NOT NULL,
	id     TEXT NOT NULL,
	ord    INTEGER NOT NULL DEFAULT 0,
	data   TEXT NOT NULL,
	PRIMARY KEY (bucket, id)
);
CREATE INDEX IF NOT EXISTS idx_kv_bucket_ord ON kv_records(bucket, ord);
`
	if err := s.execSQL(schema); err != nil {
		return err
	}

	// Check if workspace has been seeded
	exists, err := s.hasBucket("meta")
	if err != nil {
		return err
	}
	if !exists {
		initial := model.FullDatabaseState{
			Workspace: DefaultWorkspaceSnapshot(),
			Accounts:  []model.UserAccount{},
		}
		return s.saveUnlocked(initial)
	}
	return nil
}

func (s *SQLiteStore) hasBucket(bucket string) (bool, error) {
	if s.db == nil {
		return false, ErrStoreClosed
	}
	cSQL := C.CString("SELECT COUNT(1) FROM kv_records WHERE bucket = ?1;")
	defer C.free(unsafe.Pointer(cSQL))

	var stmt *C.sqlite3_stmt
	if C.sqlite3_prepare_v2(s.db, cSQL, -1, &stmt, nil) != C.SQLITE_OK {
		return false, errors.New(C.GoString(C.sqlite3_errmsg(s.db)))
	}
	defer C.sqlite3_finalize(stmt)

	cBucket := C.CString(bucket)
	defer C.free(unsafe.Pointer(cBucket))
	C.jumai_bind_text(stmt, 1, cBucket, C.int(len(bucket)))

	if C.sqlite3_step(stmt) == C.SQLITE_ROW {
		cnt := int(C.sqlite3_column_int(stmt, 0))
		return cnt > 0, nil
	}
	return false, nil
}

func (s *SQLiteStore) Load() (model.FullDatabaseState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return model.FullDatabaseState{}, ErrStoreClosed
	}

	cSQL := C.CString("SELECT bucket, data FROM kv_records ORDER BY bucket, ord ASC;")
	defer C.free(unsafe.Pointer(cSQL))

	var stmt *C.sqlite3_stmt
	if C.sqlite3_prepare_v2(s.db, cSQL, -1, &stmt, nil) != C.SQLITE_OK {
		return model.FullDatabaseState{}, errors.New(C.GoString(C.sqlite3_errmsg(s.db)))
	}
	defer C.sqlite3_finalize(stmt)

	state := model.FullDatabaseState{
		Workspace: model.WorkspaceSnapshot{
			Metadata:        DefaultMetadataConfig(),
			AI:              DefaultAIConfig(),
			Series:          []model.Series{},
			QualityProfiles: []model.QualityProfile{},
			Indexers:        []model.Indexer{},
			DownloadClients: []model.DownloadClient{},
			RootFolders:     []model.RootFolder{},
			Queue:           []model.QueueItem{},
			History:         []model.HistoryRecord{},
			Blocklist:       []model.BlocklistItem{},
			Catalog:         []model.CatalogSeriesItem{},
			Notifications:   []model.NotificationItem{},
			ScheduledTasks:  []model.ScheduledTaskInfo{},
		},
		Accounts: []model.UserAccount{},
	}

	for C.sqlite3_step(stmt) == C.SQLITE_ROW {
		bucket := C.GoString((*C.char)(unsafe.Pointer(C.sqlite3_column_text(stmt, 0))))
		raw := C.GoString((*C.char)(unsafe.Pointer(C.sqlite3_column_text(stmt, 1))))
		data := []byte(raw)

		switch bucket {
		case "series":
			var item model.Series
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.Series = append(state.Workspace.Series, item)
			}
		case "quality_profiles":
			var item model.QualityProfile
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.QualityProfiles = append(state.Workspace.QualityProfiles, item)
			}
		case "indexers":
			var item model.Indexer
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.Indexers = append(state.Workspace.Indexers, item)
			}
		case "download_clients":
			var item model.DownloadClient
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.DownloadClients = append(state.Workspace.DownloadClients, item)
			}
		case "root_folders":
			var item model.RootFolder
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.RootFolders = append(state.Workspace.RootFolders, item)
			}
		case "queue":
			var item model.QueueItem
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.Queue = append(state.Workspace.Queue, item)
			}
		case "history":
			var item model.HistoryRecord
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.History = append(state.Workspace.History, item)
			}
		case "blocklist":
			var item model.BlocklistItem
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.Blocklist = append(state.Workspace.Blocklist, item)
			}
		case "catalog":
			var item model.CatalogSeriesItem
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.Catalog = append(state.Workspace.Catalog, item)
			}
		case "notifications":
			var item model.NotificationItem
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.Notifications = append(state.Workspace.Notifications, item)
			}
		case "scheduled_tasks":
			var item model.ScheduledTaskInfo
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.ScheduledTasks = append(state.Workspace.ScheduledTasks, item)
			}
		case "naming":
			_ = json.Unmarshal(data, &state.Workspace.Naming)
		case "automation":
			_ = json.Unmarshal(data, &state.Workspace.Automation)
		case "metadata":
			_ = json.Unmarshal(data, &state.Workspace.Metadata)
			state.Workspace.Metadata = NormalizeMetadataConfig(state.Workspace.Metadata)
		case "ai":
			_ = json.Unmarshal(data, &state.Workspace.AI)
			state.Workspace.AI = NormalizeAIConfig(state.Workspace.AI)
		case "rss_sync":
			_ = json.Unmarshal(data, &state.Workspace.RssSync)
			state.Workspace.RssSync.SeenItemsCount = len(state.Workspace.RssSync.SeenItems)
		case "accounts":
			var item model.UserAccount
			if json.Unmarshal(data, &item) == nil {
				state.Accounts = append(state.Accounts, item)
			}
		}
	}

	return state, nil
}

func (s *SQLiteStore) Save(state model.FullDatabaseState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveUnlocked(state)
}

func (s *SQLiteStore) saveUnlocked(state model.FullDatabaseState) error {
	if s.db == nil {
		return ErrStoreClosed
	}
	if err := s.execSQL("BEGIN IMMEDIATE TRANSACTION;"); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = s.execSQL("ROLLBACK;")
		}
	}()

	if err := s.execSQL("DELETE FROM kv_records;"); err != nil {
		return err
	}

	cSQL := C.CString("INSERT INTO kv_records (bucket, id, ord, data) VALUES (?1, ?2, ?3, ?4);")
	defer C.free(unsafe.Pointer(cSQL))

	var stmt *C.sqlite3_stmt
	if C.sqlite3_prepare_v2(s.db, cSQL, -1, &stmt, nil) != C.SQLITE_OK {
		return errors.New(C.GoString(C.sqlite3_errmsg(s.db)))
	}
	defer C.sqlite3_finalize(stmt)

	insertRow := func(bucket, id string, ord int, v any) error {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		C.sqlite3_reset(stmt)
		C.sqlite3_clear_bindings(stmt)

		cBucket := C.CString(bucket)
		cID := C.CString(id)
		cData := C.CString(string(raw))
		defer func() {
			C.free(unsafe.Pointer(cBucket))
			C.free(unsafe.Pointer(cID))
			C.free(unsafe.Pointer(cData))
		}()

		C.jumai_bind_text(stmt, 1, cBucket, C.int(len(bucket)))
		C.jumai_bind_text(stmt, 2, cID, C.int(len(id)))
		C.sqlite3_bind_int(stmt, 3, C.int(ord))
		C.jumai_bind_text(stmt, 4, cData, C.int(len(raw)))

		if rc := C.sqlite3_step(stmt); rc != C.SQLITE_DONE {
			return errors.New(C.GoString(C.sqlite3_errmsg(s.db)))
		}
		return nil
	}

	if err := insertRow("meta", "schema_v1", 0, map[string]any{"version": 1}); err != nil {
		return err
	}
	if err := insertRow("naming", "default", 0, state.Workspace.Naming); err != nil {
		return err
	}
	if err := insertRow("automation", "default", 0, state.Workspace.Automation); err != nil {
		return err
	}
	if err := insertRow("metadata", "default", 0, NormalizeMetadataConfig(state.Workspace.Metadata)); err != nil {
		return err
	}
	if err := insertRow("ai", "default", 0, NormalizeAIConfig(state.Workspace.AI)); err != nil {
		return err
	}
	if err := insertRow("rss_sync", "default", 0, state.Workspace.RssSync); err != nil {
		return err
	}

	for i, item := range state.Workspace.Series {
		if err := insertRow("series", item.ID, i, item); err != nil {
			return err
		}
	}
	for i, item := range state.Workspace.QualityProfiles {
		if err := insertRow("quality_profiles", item.ID, i, item); err != nil {
			return err
		}
	}
	for i, item := range state.Workspace.Indexers {
		if err := insertRow("indexers", item.ID, i, item); err != nil {
			return err
		}
	}
	for i, item := range state.Workspace.DownloadClients {
		if err := insertRow("download_clients", item.ID, i, item); err != nil {
			return err
		}
	}
	for i, item := range state.Workspace.RootFolders {
		if err := insertRow("root_folders", item.ID, i, item); err != nil {
			return err
		}
	}
	for i, item := range state.Workspace.Queue {
		if err := insertRow("queue", item.ID, i, item); err != nil {
			return err
		}
	}
	for i, item := range state.Workspace.History {
		if err := insertRow("history", item.ID, i, item); err != nil {
			return err
		}
	}
	for i, item := range state.Workspace.Blocklist {
		if err := insertRow("blocklist", item.ID, i, item); err != nil {
			return err
		}
	}
	for i, item := range state.Workspace.Catalog {
		if err := insertRow("catalog", item.CatalogID, i, item); err != nil {
			return err
		}
	}
	for i, item := range state.Workspace.Notifications {
		if err := insertRow("notifications", item.ID, i, item); err != nil {
			return err
		}
	}
	for i, item := range state.Workspace.ScheduledTasks {
		if err := insertRow("scheduled_tasks", item.ID, i, item); err != nil {
			return err
		}
	}
	for i, item := range state.Accounts {
		if err := insertRow("accounts", item.Profile.ID, i, item); err != nil {
			return err
		}
	}

	if err := s.execSQL("COMMIT;"); err != nil {
		return err
	}
	committed = true
	return nil
}
