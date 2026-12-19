package store

import (
	"encoding/json"
	"sort"

	"jumai/internal/model"
)

// Logical bucket identifiers stored in kv_records.bucket.
const (
	BucketMeta            = "meta"
	BucketNaming          = "naming"
	BucketAutomation      = "automation"
	BucketMetadata        = "metadata"
	BucketAI              = "ai"
	BucketRssSync         = "rss_sync"
	BucketSeries          = "series"
	BucketQualityProfiles = "quality_profiles"
	BucketIndexers        = "indexers"
	BucketDownloadClients = "download_clients"
	BucketRootFolders     = "root_folders"
	BucketQueue           = "queue"
	BucketHistory         = "history"
	BucketBlocklist       = "blocklist"
	BucketCatalog         = "catalog"
	BucketNotifications   = "notifications"
	BucketScheduledTasks  = "scheduled_tasks"
	BucketAccounts        = "accounts"
)

var allBuckets = []string{
	BucketMeta,
	BucketNaming,
	BucketAutomation,
	BucketMetadata,
	BucketAI,
	BucketRssSync,
	BucketSeries,
	BucketQualityProfiles,
	BucketIndexers,
	BucketDownloadClients,
	BucketRootFolders,
	BucketQueue,
	BucketHistory,
	BucketBlocklist,
	BucketCatalog,
	BucketNotifications,
	BucketScheduledTasks,
	BucketAccounts,
}

// RowKey uniquely identifies a row inside kv_records.
type RowKey struct {
	Bucket string
	ID     string
}

// KVRow represents a serialized row ready for persistence or diff comparison.
type KVRow struct {
	Bucket string
	ID     string
	Ord    int
	Data   string
}

// EncodeBuckets serializes either all buckets (when buckets is empty) or only the named buckets
// from state, returning the encoded rows and the bucket scope map.
func EncodeBuckets(state model.FullDatabaseState, buckets []string) (map[RowKey]KVRow, map[string]bool, error) {
	scope := make(map[string]bool, len(allBuckets))
	if len(buckets) == 0 {
		for _, b := range allBuckets {
			scope[b] = true
		}
	} else {
		for _, b := range buckets {
			if b != "" {
				scope[b] = true
			}
		}
	}

	rows := make(map[RowKey]KVRow, 32)
	add := func(bucket, id string, ord int, v any) error {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		rows[RowKey{Bucket: bucket, ID: id}] = KVRow{
			Bucket: bucket,
			ID:     id,
			Ord:    ord,
			Data:   string(raw),
		}
		return nil
	}

	if scope[BucketMeta] {
		if err := add(BucketMeta, "schema_v1", 0, map[string]any{"version": 1}); err != nil {
			return nil, nil, err
		}
	}
	if scope[BucketNaming] {
		if err := add(BucketNaming, "default", 0, state.Workspace.Naming); err != nil {
			return nil, nil, err
		}
	}
	if scope[BucketAutomation] {
		if err := add(BucketAutomation, "default", 0, state.Workspace.Automation); err != nil {
			return nil, nil, err
		}
	}
	if scope[BucketMetadata] {
		if err := add(BucketMetadata, "default", 0, NormalizeMetadataConfig(state.Workspace.Metadata)); err != nil {
			return nil, nil, err
		}
	}
	if scope[BucketAI] {
		if err := add(BucketAI, "default", 0, NormalizeAIConfig(state.Workspace.AI)); err != nil {
			return nil, nil, err
		}
	}
	if scope[BucketRssSync] {
		if err := add(BucketRssSync, "default", 0, state.Workspace.RssSync); err != nil {
			return nil, nil, err
		}
	}
	if scope[BucketSeries] {
		for i, item := range state.Workspace.Series {
			if err := add(BucketSeries, item.ID, i, item); err != nil {
				return nil, nil, err
			}
		}
	}
	if scope[BucketQualityProfiles] {
		for i, item := range state.Workspace.QualityProfiles {
			if err := add(BucketQualityProfiles, item.ID, i, item); err != nil {
				return nil, nil, err
			}
		}
	}
	if scope[BucketIndexers] {
		for i, item := range state.Workspace.Indexers {
			if err := add(BucketIndexers, item.ID, i, item); err != nil {
				return nil, nil, err
			}
		}
	}
	if scope[BucketDownloadClients] {
		for i, item := range state.Workspace.DownloadClients {
			if err := add(BucketDownloadClients, item.ID, i, item); err != nil {
				return nil, nil, err
			}
		}
	}
	if scope[BucketRootFolders] {
		for i, item := range state.Workspace.RootFolders {
			if err := add(BucketRootFolders, item.ID, i, item); err != nil {
				return nil, nil, err
			}
		}
	}
	if scope[BucketQueue] {
		for i, item := range state.Workspace.Queue {
			if err := add(BucketQueue, item.ID, i, item); err != nil {
				return nil, nil, err
			}
		}
	}
	if scope[BucketHistory] {
		for i, item := range state.Workspace.History {
			if err := add(BucketHistory, item.ID, i, item); err != nil {
				return nil, nil, err
			}
		}
	}
	if scope[BucketBlocklist] {
		for i, item := range state.Workspace.Blocklist {
			if err := add(BucketBlocklist, item.ID, i, item); err != nil {
				return nil, nil, err
			}
		}
	}
	if scope[BucketCatalog] {
		for i, item := range state.Workspace.Catalog {
			if err := add(BucketCatalog, item.CatalogID, i, item); err != nil {
				return nil, nil, err
			}
		}
	}
	if scope[BucketNotifications] {
		for i, item := range state.Workspace.Notifications {
			if err := add(BucketNotifications, item.ID, i, item); err != nil {
				return nil, nil, err
			}
		}
	}
	if scope[BucketScheduledTasks] {
		for i, item := range state.Workspace.ScheduledTasks {
			if err := add(BucketScheduledTasks, item.ID, i, item); err != nil {
				return nil, nil, err
			}
		}
	}
	if scope[BucketAccounts] {
		for i, item := range state.Accounts {
			if err := add(BucketAccounts, item.Profile.ID, i, item); err != nil {
				return nil, nil, err
			}
		}
	}

	return rows, scope, nil
}

// PlanDiff computes the minimal sorted upsert and delete sets needed to transition prev to next
// within the buckets listed in scope. Rows outside scope are never deleted.
func PlanDiff(prev, next map[RowKey]KVRow, scope map[string]bool) (upserts []KVRow, deletes []RowKey) {
	for key, nextRow := range next {
		if prevRow, ok := prev[key]; !ok || prevRow.Ord != nextRow.Ord || prevRow.Data != nextRow.Data {
			upserts = append(upserts, nextRow)
		}
	}
	for key := range prev {
		if scope[key.Bucket] {
			if _, ok := next[key]; !ok {
				deletes = append(deletes, key)
			}
		}
	}
	sort.Slice(upserts, func(i, j int) bool {
		if upserts[i].Bucket != upserts[j].Bucket {
			return upserts[i].Bucket < upserts[j].Bucket
		}
		if upserts[i].Ord != upserts[j].Ord {
			return upserts[i].Ord < upserts[j].Ord
		}
		return upserts[i].ID < upserts[j].ID
	})
	sort.Slice(deletes, func(i, j int) bool {
		if deletes[i].Bucket != deletes[j].Bucket {
			return deletes[i].Bucket < deletes[j].Bucket
		}
		return deletes[i].ID < deletes[j].ID
	})
	return upserts, deletes
}

// ApplyDiffToCache mutates cache in place after a durable commit succeeds.
func ApplyDiffToCache(cache map[RowKey]KVRow, upserts []KVRow, deletes []RowKey) {
	for _, k := range deletes {
		delete(cache, k)
	}
	for _, row := range upserts {
		cache[RowKey{Bucket: row.Bucket, ID: row.ID}] = row
	}
}
