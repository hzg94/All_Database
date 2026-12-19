package store

import (
	"testing"

	"jumai/internal/model"
)

func sampleState() model.FullDatabaseState {
	return model.FullDatabaseState{
		Workspace: model.WorkspaceSnapshot{
			Metadata: DefaultMetadataConfig(),
			AI:       DefaultAIConfig(),
			Series: []model.Series{
				{ID: "ser-1", Title: "Alpha"},
				{ID: "ser-2", Title: "Beta"},
			},
			Notifications: []model.NotificationItem{
				{ID: "n-1", Title: "Hello", Read: false},
			},
			Catalog: []model.CatalogSeriesItem{
				{CatalogID: "cat-1", Title: "Catalog One"},
			},
		},
		Accounts: []model.UserAccount{
			{Profile: model.UserProfile{ID: "u-1", Username: "admin"}},
		},
	}
}

func TestEncodeBucketsFullAndScoped(t *testing.T) {
	st := sampleState()
	full, scope, err := EncodeBuckets(st, nil)
	if err != nil {
		t.Fatalf("full EncodeBuckets failed: %v", err)
	}
	if !scope[BucketMeta] || !scope[BucketSeries] || !scope[BucketAccounts] {
		t.Fatalf("expected all buckets in full scope")
	}
	if _, ok := full[RowKey{Bucket: BucketCatalog, ID: "cat-1"}]; !ok {
		t.Fatalf("expected catalog row keyed by CatalogID")
	}
	if _, ok := full[RowKey{Bucket: BucketAccounts, ID: "u-1"}]; !ok {
		t.Fatalf("expected account row keyed by Profile.ID")
	}

	scoped, scScope, err := EncodeBuckets(st, []string{BucketNotifications})
	if err != nil {
		t.Fatalf("scoped EncodeBuckets failed: %v", err)
	}
	if len(scScope) != 1 || !scScope[BucketNotifications] {
		t.Fatalf("unexpected scoped map: %v", scScope)
	}
	if len(scoped) != 1 {
		t.Fatalf("expected 1 encoded row in notifications bucket, got %d", len(scoped))
	}
}

func TestPlanDiffAndApplyDiffToCache(t *testing.T) {
	st := sampleState()
	cache, allScope, err := EncodeBuckets(st, nil)
	if err != nil {
		t.Fatalf("EncodeBuckets: %v", err)
	}

	// No-op diff produces zero upserts and deletes
	up, del := PlanDiff(cache, cache, allScope)
	if len(up) != 0 || len(del) != 0 {
		t.Fatalf("expected no-op diff, got up=%d del=%d", len(up), len(del))
	}

	// Mutate only notifications: mark n-1 read, add n-2; also verify untouched series are NOT deleted
	st.Workspace.Notifications = []model.NotificationItem{
		{ID: "n-2", Title: "New", Read: false},
		{ID: "n-1", Title: "Hello", Read: true},
	}
	st.Workspace.Series = nil // Even if caller mutates other slices, scoped diff ignores them

	nextScoped, scoped, err := EncodeBuckets(st, []string{BucketNotifications})
	if err != nil {
		t.Fatalf("EncodeBuckets scoped: %v", err)
	}
	up, del = PlanDiff(cache, nextScoped, scoped)
	if len(up) != 2 || len(del) != 0 {
		t.Fatalf("expected 2 upserts and 0 deletes, got up=%d del=%d", len(up), len(del))
	}
	ApplyDiffToCache(cache, up, del)
	if _, ok := cache[RowKey{Bucket: BucketSeries, ID: "ser-1"}]; !ok {
		t.Fatalf("expected series row outside scope to stay in cache")
	}

	// Delete notification n-1 inside scoped bucket
	st.Workspace.Notifications = []model.NotificationItem{
		{ID: "n-2", Title: "New", Read: false},
	}
	nextScoped, scoped, err = EncodeBuckets(st, []string{BucketNotifications})
	if err != nil {
		t.Fatalf("EncodeBuckets scoped delete: %v", err)
	}
	up, del = PlanDiff(cache, nextScoped, scoped)
	if len(up) != 0 || len(del) != 1 || del[0] != (RowKey{Bucket: BucketNotifications, ID: "n-1"}) {
		t.Fatalf("unexpected delete diff: up=%v del=%v", up, del)
	}
	ApplyDiffToCache(cache, up, del)
	if _, ok := cache[RowKey{Bucket: BucketNotifications, ID: "n-1"}]; ok {
		t.Fatalf("expected n-1 removed from cache")
	}
}

func TestStoreOpenSaveLoadRoundTrip(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	loaded, err := st.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	loaded.Workspace.Series = append(loaded.Workspace.Series, model.Series{ID: "ser-rt", Title: "RoundTrip"})
	if err := st.Save(loaded); err != nil {
		t.Fatalf("Save: %v", err)
	}
	reloaded, err := st.Load()
	if err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if len(reloaded.Workspace.Series) != 1 || reloaded.Workspace.Series[0].ID != "ser-rt" {
		t.Fatalf("unexpected reloaded series: %+v", reloaded.Workspace.Series)
	}
}
