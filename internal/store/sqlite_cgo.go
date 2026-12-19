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
	mu          sync.Mutex
	path        string
	db          *C.sqlite3
	cachedRows  map[RowKey]KVRow
	cacheLoaded bool
}

// Open initializes a native SQLite3 database with WAL journaling and kv_records table.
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

	s := &SQLiteStore{
		path:       dbPath,
		db:         db,
		cachedRows: make(map[RowKey]KVRow),
	}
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

	exists, err := s.hasBucket(BucketMeta)
	if err != nil {
		return err
	}
	if !exists {
		initial := model.FullDatabaseState{
			Workspace: DefaultWorkspaceSnapshot(),
			Accounts:  []model.UserAccount{},
		}
		if err := s.saveBucketsUnlocked(initial, nil); err != nil {
			return err
		}
		s.cacheLoaded = true
		return nil
	}
	return nil
}

func (s *SQLiteStore) loadCacheUnlocked() error {
	if s.db == nil {
		return ErrStoreClosed
	}
	cSQL := C.CString("SELECT bucket, id, ord, data FROM kv_records;")
	defer C.free(unsafe.Pointer(cSQL))

	var stmt *C.sqlite3_stmt
	if C.sqlite3_prepare_v2(s.db, cSQL, -1, &stmt, nil) != C.SQLITE_OK {
		return errors.New(C.GoString(C.sqlite3_errmsg(s.db)))
	}
	defer C.sqlite3_finalize(stmt)

	cache := make(map[RowKey]KVRow)
	for C.sqlite3_step(stmt) == C.SQLITE_ROW {
		bucket := C.GoString((*C.char)(unsafe.Pointer(C.sqlite3_column_text(stmt, 0))))
		id := C.GoString((*C.char)(unsafe.Pointer(C.sqlite3_column_text(stmt, 1))))
		ord := int(C.sqlite3_column_int(stmt, 2))
		raw := C.GoString((*C.char)(unsafe.Pointer(C.sqlite3_column_text(stmt, 3))))
		cache[RowKey{Bucket: bucket, ID: id}] = KVRow{
			Bucket: bucket,
			ID:     id,
			Ord:    ord,
			Data:   raw,
		}
	}
	s.cachedRows = cache
	s.cacheLoaded = true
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

	cSQL := C.CString("SELECT bucket, id, ord, data FROM kv_records ORDER BY bucket, ord ASC;")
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

	loadedCache := make(map[RowKey]KVRow)

	for C.sqlite3_step(stmt) == C.SQLITE_ROW {
		bucket := C.GoString((*C.char)(unsafe.Pointer(C.sqlite3_column_text(stmt, 0))))
		id := C.GoString((*C.char)(unsafe.Pointer(C.sqlite3_column_text(stmt, 1))))
		ord := int(C.sqlite3_column_int(stmt, 2))
		raw := C.GoString((*C.char)(unsafe.Pointer(C.sqlite3_column_text(stmt, 3))))
		data := []byte(raw)

		loadedCache[RowKey{Bucket: bucket, ID: id}] = KVRow{
			Bucket: bucket,
			ID:     id,
			Ord:    ord,
			Data:   raw,
		}

		switch bucket {
		case BucketSeries:
			var item model.Series
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.Series = append(state.Workspace.Series, item)
			}
		case BucketQualityProfiles:
			var item model.QualityProfile
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.QualityProfiles = append(state.Workspace.QualityProfiles, item)
			}
		case BucketIndexers:
			var item model.Indexer
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.Indexers = append(state.Workspace.Indexers, item)
			}
		case BucketDownloadClients:
			var item model.DownloadClient
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.DownloadClients = append(state.Workspace.DownloadClients, item)
			}
		case BucketRootFolders:
			var item model.RootFolder
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.RootFolders = append(state.Workspace.RootFolders, item)
			}
		case BucketQueue:
			var item model.QueueItem
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.Queue = append(state.Workspace.Queue, item)
			}
		case BucketHistory:
			var item model.HistoryRecord
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.History = append(state.Workspace.History, item)
			}
		case BucketBlocklist:
			var item model.BlocklistItem
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.Blocklist = append(state.Workspace.Blocklist, item)
			}
		case BucketCatalog:
			var item model.CatalogSeriesItem
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.Catalog = append(state.Workspace.Catalog, item)
			}
		case BucketNotifications:
			var item model.NotificationItem
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.Notifications = append(state.Workspace.Notifications, item)
			}
		case BucketScheduledTasks:
			var item model.ScheduledTaskInfo
			if json.Unmarshal(data, &item) == nil {
				state.Workspace.ScheduledTasks = append(state.Workspace.ScheduledTasks, item)
			}
		case BucketNaming:
			_ = json.Unmarshal(data, &state.Workspace.Naming)
		case BucketAutomation:
			_ = json.Unmarshal(data, &state.Workspace.Automation)
		case BucketMetadata:
			_ = json.Unmarshal(data, &state.Workspace.Metadata)
			state.Workspace.Metadata = NormalizeMetadataConfig(state.Workspace.Metadata)
		case BucketAI:
			_ = json.Unmarshal(data, &state.Workspace.AI)
			state.Workspace.AI = NormalizeAIConfig(state.Workspace.AI)
		case BucketRssSync:
			_ = json.Unmarshal(data, &state.Workspace.RssSync)
			state.Workspace.RssSync.SeenItemsCount = len(state.Workspace.RssSync.SeenItems)
		case BucketAccounts:
			var item model.UserAccount
			if json.Unmarshal(data, &item) == nil {
				state.Accounts = append(state.Accounts, item)
			}
		}
	}

	s.cachedRows = loadedCache
	s.cacheLoaded = true
	return state, nil
}

func (s *SQLiteStore) Save(state model.FullDatabaseState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveBucketsUnlocked(state, nil)
}

func (s *SQLiteStore) SaveBuckets(state model.FullDatabaseState, buckets ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveBucketsUnlocked(state, buckets)
}

func (s *SQLiteStore) saveBucketsUnlocked(state model.FullDatabaseState, buckets []string) error {
	if s.db == nil {
		return ErrStoreClosed
	}
	if !s.cacheLoaded {
		if err := s.loadCacheUnlocked(); err != nil {
			return err
		}
	}
	if s.cachedRows == nil {
		s.cachedRows = make(map[RowKey]KVRow)
	}

	nextRows, scope, err := EncodeBuckets(state, buckets)
	if err != nil {
		return err
	}
	upserts, deletes := PlanDiff(s.cachedRows, nextRows, scope)
	if len(upserts) == 0 && len(deletes) == 0 {
		return nil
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

	if len(upserts) > 0 {
		cUpsertSQL := C.CString("INSERT INTO kv_records (bucket, id, ord, data) VALUES (?1, ?2, ?3, ?4) ON CONFLICT(bucket, id) DO UPDATE SET ord = excluded.ord, data = excluded.data;")
		defer C.free(unsafe.Pointer(cUpsertSQL))

		var upsertStmt *C.sqlite3_stmt
		if C.sqlite3_prepare_v2(s.db, cUpsertSQL, -1, &upsertStmt, nil) != C.SQLITE_OK {
			return errors.New(C.GoString(C.sqlite3_errmsg(s.db)))
		}
		defer C.sqlite3_finalize(upsertStmt)

		execUpsert := func(row KVRow) error {
			C.sqlite3_reset(upsertStmt)
			C.sqlite3_clear_bindings(upsertStmt)

			cBucket := C.CString(row.Bucket)
			cID := C.CString(row.ID)
			cData := C.CString(row.Data)
			defer func() {
				C.free(unsafe.Pointer(cBucket))
				C.free(unsafe.Pointer(cID))
				C.free(unsafe.Pointer(cData))
			}()

			C.jumai_bind_text(upsertStmt, 1, cBucket, C.int(len(row.Bucket)))
			C.jumai_bind_text(upsertStmt, 2, cID, C.int(len(row.ID)))
			C.sqlite3_bind_int(upsertStmt, 3, C.int(row.Ord))
			C.jumai_bind_text(upsertStmt, 4, cData, C.int(len(row.Data)))

			if rc := C.sqlite3_step(upsertStmt); rc != C.SQLITE_DONE {
				return errors.New(C.GoString(C.sqlite3_errmsg(s.db)))
			}
			return nil
		}

		for _, row := range upserts {
			if err := execUpsert(row); err != nil {
				return err
			}
		}
	}

	if len(deletes) > 0 {
		cDeleteSQL := C.CString("DELETE FROM kv_records WHERE bucket = ?1 AND id = ?2;")
		defer C.free(unsafe.Pointer(cDeleteSQL))

		var deleteStmt *C.sqlite3_stmt
		if C.sqlite3_prepare_v2(s.db, cDeleteSQL, -1, &deleteStmt, nil) != C.SQLITE_OK {
			return errors.New(C.GoString(C.sqlite3_errmsg(s.db)))
		}
		defer C.sqlite3_finalize(deleteStmt)

		execDelete := func(k RowKey) error {
			C.sqlite3_reset(deleteStmt)
			C.sqlite3_clear_bindings(deleteStmt)

			cBucket := C.CString(k.Bucket)
			cID := C.CString(k.ID)
			defer func() {
				C.free(unsafe.Pointer(cBucket))
				C.free(unsafe.Pointer(cID))
			}()

			C.jumai_bind_text(deleteStmt, 1, cBucket, C.int(len(k.Bucket)))
			C.jumai_bind_text(deleteStmt, 2, cID, C.int(len(k.ID)))

			if rc := C.sqlite3_step(deleteStmt); rc != C.SQLITE_DONE {
				return errors.New(C.GoString(C.sqlite3_errmsg(s.db)))
			}
			return nil
		}

		for _, k := range deletes {
			if err := execDelete(k); err != nil {
				return err
			}
		}
	}

	if err := s.execSQL("COMMIT;"); err != nil {
		return err
	}
	committed = true
	ApplyDiffToCache(s.cachedRows, upserts, deletes)
	return nil
}
