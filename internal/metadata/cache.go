package metadata

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"jumai/internal/model"
)

const (
	maxMemoryDataEntries      = 512
	maxMemoryImageEntries     = 256
	maxMemoryImageBytes       = 64 << 20 // 64 MiB
	maxSingleMemoryImageBytes = 4 << 20  // 4 MiB
	defaultCacheTTLHours      = 24
	defaultImageCacheTTLDays  = 7
	defaultCacheMaxSizeMB     = 512
	recentEntriesLimit        = 40
	lastAccessTouchThreshold  = 10 * time.Minute
)

type bypassCacheCtxKey struct{}

// WithBypassCache returns a derived context that skips cache reads while still refreshing cache entries on success.
func WithBypassCache(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, bypassCacheCtxKey{}, true)
}

func shouldBypassCache(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(bypassCacheCtxKey{}).(bool)
	return v
}

// IsCacheEnabled returns whether metadata & poster caching is enabled for cfg.
func IsCacheEnabled(cfg model.MetadataConfig) bool {
	return cfg.CacheEnabled == nil || *cfg.CacheEnabled
}

func normalizeCacheTTLHours(cfg model.MetadataConfig) int {
	h := cfg.CacheTTLHours
	if h <= 0 {
		return defaultCacheTTLHours
	}
	if h > 720 {
		return 720
	}
	return h
}

func normalizeImageCacheTTLDays(cfg model.MetadataConfig) int {
	d := cfg.ImageCacheTTLDays
	if d <= 0 {
		return defaultImageCacheTTLDays
	}
	if d > 365 {
		return 365
	}
	return d
}

func normalizeCacheMaxSizeMB(cfg model.MetadataConfig) int {
	mb := cfg.CacheMaxSizeMB
	if mb <= 0 {
		return defaultCacheMaxSizeMB
	}
	if mb < 32 {
		return 32
	}
	if mb > 10240 {
		return 10240
	}
	return mb
}

func cacheDetailTTL(cfg model.MetadataConfig) time.Duration {
	return time.Duration(normalizeCacheTTLHours(cfg)) * time.Hour
}

func cacheTrendingTTL(cfg model.MetadataConfig) time.Duration {
	d := cacheDetailTTL(cfg)
	if d > 2*time.Hour {
		return 2 * time.Hour
	}
	return d
}

func cacheSearchTTL(cfg model.MetadataConfig) time.Duration {
	d := cacheDetailTTL(cfg)
	if d > time.Hour {
		return time.Hour
	}
	return d
}

func cacheImageTTL(cfg model.MetadataConfig) time.Duration {
	return time.Duration(normalizeImageCacheTTLDays(cfg)) * 24 * time.Hour
}

func cacheMaxDiskBytes(cfg model.MetadataConfig) int64 {
	return int64(normalizeCacheMaxSizeMB(cfg)) * 1024 * 1024
}

type dataFetchMeta struct {
	Category string // "search" | "trending" | "detail" | "imdb" | "hydrate"
	Source   string // "tmdb" | "douban" | "hybrid"
	Label    string
}

type memDataEntry struct {
	key       string
	value     any
	category  string
	source    string
	label     string
	sizeBytes int64
	createdAt time.Time
	expiresAt time.Time
}

type memImageEntry struct {
	key         string
	data        []byte
	contentType string
	etag        string
	createdAt   time.Time
	expiresAt   time.Time
}

// lruItem wraps an entry stored inside a bounded TTL+LRU cache.
type lruItem[V any] struct {
	key       string
	value     V
	sizeBytes int64
	expiresAt time.Time
}

type lruCache[V any] struct {
	maxEntries int
	maxBytes   int64
	curBytes   int64
	ll         *list.List
	items      map[string]*list.Element
}

func newLRUCache[V any](maxEntries int, maxBytes int64) *lruCache[V] {
	return &lruCache[V]{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		ll:         list.New(),
		items:      make(map[string]*list.Element),
	}
}

func (c *lruCache[V]) len() int {
	return len(c.items)
}

func (c *lruCache[V]) bytes() int64 {
	return c.curBytes
}

func (c *lruCache[V]) has(key string, now time.Time) bool {
	el, ok := c.items[key]
	if !ok {
		return false
	}
	it := el.Value.(*lruItem[V])
	if !it.expiresAt.IsZero() && now.After(it.expiresAt) {
		c.removeElement(el)
		return false
	}
	return true
}

func (c *lruCache[V]) get(key string, now time.Time) (V, bool) {
	el, ok := c.items[key]
	if !ok {
		var zero V
		return zero, false
	}
	it := el.Value.(*lruItem[V])
	if !it.expiresAt.IsZero() && now.After(it.expiresAt) {
		c.removeElement(el)
		var zero V
		return zero, false
	}
	c.ll.MoveToFront(el)
	return it.value, true
}

func (c *lruCache[V]) set(key string, val V, sizeBytes int64, expiresAt time.Time, now time.Time) {
	if sizeBytes < 0 {
		sizeBytes = 0
	}
	if el, ok := c.items[key]; ok {
		it := el.Value.(*lruItem[V])
		c.curBytes -= it.sizeBytes
		it.value = val
		it.sizeBytes = sizeBytes
		it.expiresAt = expiresAt
		c.curBytes += sizeBytes
		c.ll.MoveToFront(el)
	} else {
		it := &lruItem[V]{
			key:       key,
			value:     val,
			sizeBytes: sizeBytes,
			expiresAt: expiresAt,
		}
		el := c.ll.PushFront(it)
		c.items[key] = el
		c.curBytes += sizeBytes
	}
	c.evictOverflow(now)
}

func (c *lruCache[V]) remove(key string) {
	if el, ok := c.items[key]; ok {
		c.removeElement(el)
	}
}

func (c *lruCache[V]) clear() {
	c.ll.Init()
	c.items = make(map[string]*list.Element)
	c.curBytes = 0
}

func (c *lruCache[V]) pruneExpired(now time.Time) int {
	removed := 0
	for el := c.ll.Back(); el != nil; {
		prev := el.Prev()
		it := el.Value.(*lruItem[V])
		if !it.expiresAt.IsZero() && now.After(it.expiresAt) {
			c.removeElement(el)
			removed++
		}
		el = prev
	}
	return removed
}

func (c *lruCache[V]) removeElement(el *list.Element) {
	c.ll.Remove(el)
	it := el.Value.(*lruItem[V])
	delete(c.items, it.key)
	c.curBytes -= it.sizeBytes
	if c.curBytes < 0 {
		c.curBytes = 0
	}
}

func (c *lruCache[V]) evictOverflow(now time.Time) {
	c.pruneExpired(now)
	for (c.maxEntries > 0 && len(c.items) > c.maxEntries) || (c.maxBytes > 0 && c.curBytes > c.maxBytes) {
		back := c.ll.Back()
		if back == nil {
			break
		}
		c.removeElement(back)
	}
}

type sfCall[V any] struct {
	done chan struct{}
	val  V
	err  error
}

type flightGroup[V any] struct {
	mu    sync.Mutex
	calls map[string]*sfCall[V]
}

func newFlightGroup[V any]() *flightGroup[V] {
	return &flightGroup[V]{
		calls: make(map[string]*sfCall[V]),
	}
}

func (g *flightGroup[V]) do(ctx context.Context, key string, fn func(context.Context) (V, error)) (V, error) {
	if ctx != nil && ctx.Err() != nil {
		var zero V
		return zero, ctx.Err()
	}

	g.mu.Lock()
	if existing, ok := g.calls[key]; ok {
		g.mu.Unlock()
		if ctx == nil {
			<-existing.done
			return existing.val, existing.err
		}
		select {
		case <-existing.done:
			return existing.val, existing.err
		case <-ctx.Done():
			var zero V
			return zero, ctx.Err()
		}
	}

	call := &sfCall[V]{done: make(chan struct{})}
	g.calls[key] = call
	g.mu.Unlock()

	go func() {
		baseCtx := context.Background()
		if ctx != nil {
			baseCtx = context.WithoutCancel(ctx)
		}
		runCtx, cancel := context.WithTimeout(baseCtx, 25*time.Second)
		defer cancel()

		val, err := fn(runCtx)
		call.val = val
		call.err = err

		g.mu.Lock()
		delete(g.calls, key)
		close(call.done)
		g.mu.Unlock()
	}()

	if ctx == nil {
		<-call.done
		return call.val, call.err
	}
	select {
	case <-call.done:
		return call.val, call.err
	case <-ctx.Done():
		var zero V
		return zero, ctx.Err()
	}
}

type persistedDataEnvelope struct {
	Key        string          `json:"key"`
	Category   string          `json:"category"`
	Source     string          `json:"source"`
	Label      string          `json:"label"`
	CreatedAt  time.Time       `json:"createdAt"`
	ExpiresAt  time.Time       `json:"expiresAt"`
	LastAccess time.Time       `json:"lastAccess"`
	Payload    json.RawMessage `json:"payload"`
}

type persistedImageMeta struct {
	URL         string    `json:"url"`
	ContentType string    `json:"contentType"`
	ETag        string    `json:"etag"`
	SizeBytes   int64     `json:"sizeBytes"`
	CreatedAt   time.Time `json:"createdAt"`
	ExpiresAt   time.Time `json:"expiresAt"`
	LastAccess  time.Time `json:"lastAccess"`
}

type diskRecord struct {
	id         string // "<kind>:<digest>"
	kind       string // "data" | "image"
	key        string
	category   string
	source     string
	label      string
	dataPath   string
	metaPath   string
	sizeBytes  int64
	createdAt  time.Time
	expiresAt  time.Time
	lastAccess time.Time
}

func cacheDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func computeETag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:12]) + `"`
}

func cloneSeason(s model.Season) model.Season {
	out := s
	if s.Episodes != nil {
		out.Episodes = make([]model.Episode, len(s.Episodes))
		copy(out.Episodes, s.Episodes)
	}
	return out
}

func cloneCatalogItem(it model.CatalogSeriesItem) model.CatalogSeriesItem {
	out := it
	if it.Genres != nil {
		out.Genres = append([]string(nil), it.Genres...)
	}
	if it.Cast != nil {
		out.Cast = append([]string(nil), it.Cast...)
	}
	if it.Directors != nil {
		out.Directors = append([]string(nil), it.Directors...)
	}
	if it.Seasons != nil {
		out.Seasons = make([]model.Season, len(it.Seasons))
		for i, sea := range it.Seasons {
			out.Seasons[i] = cloneSeason(sea)
		}
	}
	return out
}

func cloneCatalogItems(items []model.CatalogSeriesItem) []model.CatalogSeriesItem {
	if items == nil {
		return nil
	}
	out := make([]model.CatalogSeriesItem, len(items))
	for i, it := range items {
		out[i] = cloneCatalogItem(it)
	}
	return out
}

func cloneCachedValue(v any) any {
	switch typed := v.(type) {
	case model.CatalogSeriesItem:
		return cloneCatalogItem(typed)
	case []model.CatalogSeriesItem:
		return cloneCatalogItems(typed)
	default:
		return v
	}
}

var tmpWriteSeq atomic.Uint64

func writeFileAtomic(targetPath string, content []byte) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	seq := tmpWriteSeq.Add(1)
	tmpPath := fmt.Sprintf("%s.tmp.%d", targetPath, seq)
	if err := os.WriteFile(tmpPath, content, 0o644); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func (p *Provider) dataDir() string {
	if p.cacheDir == "" {
		return ""
	}
	return filepath.Join(p.cacheDir, "data")
}

func (p *Provider) imagesDir() string {
	if p.cacheDir == "" {
		return ""
	}
	return filepath.Join(p.cacheDir, "images")
}

func (p *Provider) initDiskCache() {
	if p.cacheDir == "" {
		return
	}
	dDir := p.dataDir()
	iDir := p.imagesDir()
	if err := os.MkdirAll(dDir, 0o755); err != nil {
		return
	}
	if err := os.MkdirAll(iDir, 0o755); err != nil {
		return
	}

	now := time.Now()
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()

	p.diskIndex = make(map[string]*diskRecord)

	// Load & clean structured metadata cache files
	if entries, err := os.ReadDir(dDir); err == nil {
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			name := ent.Name()
			fullPath := filepath.Join(dDir, name)
			if strings.Contains(name, ".tmp.") || !strings.HasSuffix(name, ".json") {
				_ = os.Remove(fullPath)
				continue
			}
			raw, rErr := os.ReadFile(fullPath)
			if rErr != nil {
				_ = os.Remove(fullPath)
				continue
			}
			var env persistedDataEnvelope
			if jErr := json.Unmarshal(raw, &env); jErr != nil || env.Key == "" || len(env.Payload) == 0 {
				_ = os.Remove(fullPath)
				continue
			}
			if !env.ExpiresAt.IsZero() && now.After(env.ExpiresAt) {
				_ = os.Remove(fullPath)
				continue
			}
			lastAcc := env.LastAccess
			if info, sErr := os.Stat(fullPath); sErr == nil && info.ModTime().After(lastAcc) {
				lastAcc = info.ModTime()
			}
			if lastAcc.IsZero() {
				lastAcc = env.CreatedAt
			}
			digest := strings.TrimSuffix(name, ".json")
			recID := "data:" + digest
			p.diskIndex[recID] = &diskRecord{
				id:         recID,
				kind:       "data",
				key:        env.Key,
				category:   env.Category,
				source:     env.Source,
				label:      env.Label,
				dataPath:   fullPath,
				sizeBytes:  int64(len(raw)),
				createdAt:  env.CreatedAt,
				expiresAt:  env.ExpiresAt,
				lastAccess: lastAcc,
			}
		}
	}

	// Load & clean cached image artifacts
	if entries, err := os.ReadDir(iDir); err == nil {
		metaNames := make(map[string]bool)
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			name := ent.Name()
			fullPath := filepath.Join(iDir, name)
			if strings.Contains(name, ".tmp.") {
				_ = os.Remove(fullPath)
				continue
			}
			if strings.HasSuffix(name, ".meta.json") {
				metaNames[strings.TrimSuffix(name, ".meta.json")] = true
			}
		}

		// Clean orphan .bin files lacking a .meta.json commit marker
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			name := ent.Name()
			if strings.HasSuffix(name, ".bin") {
				digest := strings.TrimSuffix(name, ".bin")
				if !metaNames[digest] {
					_ = os.Remove(filepath.Join(iDir, name))
				}
			}
		}

		for digest := range metaNames {
			metaPath := filepath.Join(iDir, digest+".meta.json")
			binPath := filepath.Join(iDir, digest+".bin")
			rawMeta, rErr := os.ReadFile(metaPath)
			binInfo, bErr := os.Stat(binPath)
			if rErr != nil || bErr != nil || binInfo.IsDir() {
				_ = os.Remove(metaPath)
				_ = os.Remove(binPath)
				continue
			}
			var meta persistedImageMeta
			if jErr := json.Unmarshal(rawMeta, &meta); jErr != nil || meta.URL == "" {
				_ = os.Remove(metaPath)
				_ = os.Remove(binPath)
				continue
			}
			if !meta.ExpiresAt.IsZero() && now.After(meta.ExpiresAt) {
				_ = os.Remove(metaPath)
				_ = os.Remove(binPath)
				continue
			}
			lastAcc := meta.LastAccess
			if binInfo.ModTime().After(lastAcc) {
				lastAcc = binInfo.ModTime()
			}
			if lastAcc.IsZero() {
				lastAcc = meta.CreatedAt
			}
			recID := "image:" + digest
			p.diskIndex[recID] = &diskRecord{
				id:         recID,
				kind:       "image",
				key:        meta.URL,
				category:   "image",
				source:     "image",
				label:      meta.URL,
				dataPath:   binPath,
				metaPath:   metaPath,
				sizeBytes:  binInfo.Size() + int64(len(rawMeta)),
				createdAt:  meta.CreatedAt,
				expiresAt:  meta.ExpiresAt,
				lastAccess: lastAcc,
			}
		}
	}

	p.enforceDiskQuotaLocked(cacheMaxDiskBytes(p.cfg), now)
}

func (p *Provider) ApplyConfig(cfg model.MetadataConfig) {
	p.cacheMu.Lock()
	p.cfg = cfg
	p.enforceDiskQuotaLocked(cacheMaxDiskBytes(cfg), time.Now())
	p.cacheMu.Unlock()
}

func (p *Provider) currentGeneration() uint64 {
	p.cacheMu.Lock()
	g := p.generation
	p.cacheMu.Unlock()
	return g
}

func (p *Provider) removeDiskRecordLocked(rec *diskRecord) int64 {
	if rec == nil {
		return 0
	}
	if rec.dataPath != "" {
		_ = os.Remove(rec.dataPath)
	}
	if rec.metaPath != "" {
		_ = os.Remove(rec.metaPath)
	}
	delete(p.diskIndex, rec.id)
	return rec.sizeBytes
}

func (p *Provider) totalDiskBytesLocked() int64 {
	var total int64
	for _, rec := range p.diskIndex {
		total += rec.sizeBytes
	}
	return total
}

func (p *Provider) enforceDiskQuotaLocked(maxBytes int64, now time.Time) (removedExpired int, evictedCap int, freedBytes int64) {
	if p.cacheDir == "" {
		return 0, 0, 0
	}

	// First remove all expired records
	for id, rec := range p.diskIndex {
		if !rec.expiresAt.IsZero() && now.After(rec.expiresAt) {
			freedBytes += p.removeDiskRecordLocked(rec)
			delete(p.diskIndex, id)
			removedExpired++
		}
	}

	if maxBytes <= 0 {
		return removedExpired, 0, freedBytes
	}

	total := p.totalDiskBytesLocked()
	if total <= maxBytes {
		return removedExpired, 0, freedBytes
	}

	// Evict oldest-accessed entries down to 90% watermark to prevent write thrashing
	target := (maxBytes * 9) / 10
	if target < 0 {
		target = 0
	}
	all := make([]*diskRecord, 0, len(p.diskIndex))
	for _, rec := range p.diskIndex {
		all = append(all, rec)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].lastAccess.Equal(all[j].lastAccess) {
			return all[i].createdAt.Before(all[j].createdAt)
		}
		return all[i].lastAccess.Before(all[j].lastAccess)
	})

	for _, rec := range all {
		if total <= target {
			break
		}
		freed := p.removeDiskRecordLocked(rec)
		total -= freed
		freedBytes += freed
		evictedCap++
	}
	return removedExpired, evictedCap, freedBytes
}

func (p *Provider) touchDiskAccessLocked(rec *diskRecord, now time.Time) {
	if rec == nil {
		return
	}
	prev := rec.lastAccess
	rec.lastAccess = now
	if now.Sub(prev) > lastAccessTouchThreshold {
		if rec.dataPath != "" {
			_ = os.Chtimes(rec.dataPath, now, now)
		}
		if rec.metaPath != "" {
			_ = os.Chtimes(rec.metaPath, now, now)
		}
	}
}

func (p *Provider) getCachedData(key string) (any, bool) {
	now := time.Now()
	p.cacheMu.Lock()
	entry, ok := p.memData.get(key, now)
	p.cacheMu.Unlock()
	if !ok {
		return nil, false
	}
	return cloneCachedValue(entry.value), true
}

func (p *Provider) getDiskData(key string, dst any) (memDataEntry, bool) {
	if p.cacheDir == "" {
		return memDataEntry{}, false
	}
	recID := "data:" + cacheDigest(key)
	now := time.Now()

	p.cacheMu.Lock()
	rec, ok := p.diskIndex[recID]
	if !ok {
		p.cacheMu.Unlock()
		return memDataEntry{}, false
	}
	if !rec.expiresAt.IsZero() && now.After(rec.expiresAt) {
		p.removeDiskRecordLocked(rec)
		p.cacheMu.Unlock()
		return memDataEntry{}, false
	}
	path := rec.dataPath
	p.touchDiskAccessLocked(rec, now)
	p.cacheMu.Unlock()

	raw, err := os.ReadFile(path)
	if err != nil {
		p.cacheMu.Lock()
		if cur, exists := p.diskIndex[recID]; exists {
			p.removeDiskRecordLocked(cur)
		}
		p.cacheMu.Unlock()
		return memDataEntry{}, false
	}

	var env persistedDataEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || len(env.Payload) == 0 {
		p.cacheMu.Lock()
		if cur, exists := p.diskIndex[recID]; exists {
			p.removeDiskRecordLocked(cur)
		}
		p.cacheMu.Unlock()
		return memDataEntry{}, false
	}
	if !env.ExpiresAt.IsZero() && now.After(env.ExpiresAt) {
		p.cacheMu.Lock()
		if cur, exists := p.diskIndex[recID]; exists {
			p.removeDiskRecordLocked(cur)
		}
		p.cacheMu.Unlock()
		return memDataEntry{}, false
	}
	if err := json.Unmarshal(env.Payload, dst); err != nil {
		return memDataEntry{}, false
	}

	entry := memDataEntry{
		key:       key,
		category:  env.Category,
		source:    env.Source,
		label:     env.Label,
		sizeBytes: int64(len(raw)),
		createdAt: env.CreatedAt,
		expiresAt: env.ExpiresAt,
	}
	return entry, true
}

func (p *Provider) storeCachedData(cfg model.MetadataConfig, gen uint64, key string, meta dataFetchMeta, val any, ttl time.Duration) {
	if ttl <= 0 {
		ttl = cacheDetailTTL(cfg)
	}
	now := time.Now()
	expiresAt := now.Add(ttl)

	cloned := cloneCachedValue(val)
	switch typed := cloned.(type) {
	case model.CatalogSeriesItem:
		if strings.TrimSpace(typed.Title) != "" {
			if typed.Year > 0 {
				meta.Label = fmt.Sprintf("%s (%d)", typed.Title, typed.Year)
			} else {
				meta.Label = typed.Title
			}
		}
		if typed.Source != "" {
			meta.Source = string(typed.Source)
		}
	case []model.CatalogSeriesItem:
		if len(typed) > 0 && meta.Label != "" {
			meta.Label = fmt.Sprintf("%s (%d 条)", meta.Label, len(typed))
		}
	}

	var envBytes []byte
	if p.cacheDir != "" {
		if payload, err := json.Marshal(cloned); err == nil {
			env := persistedDataEnvelope{
				Key:        key,
				Category:   meta.Category,
				Source:     meta.Source,
				Label:      meta.Label,
				CreatedAt:  now,
				ExpiresAt:  expiresAt,
				LastAccess: now,
				Payload:    payload,
			}
			envBytes, _ = json.Marshal(env)
		}
	}

	digest := cacheDigest(key)
	var dataPath string
	if len(envBytes) > 0 && p.cacheDir != "" {
		dataPath = filepath.Join(p.dataDir(), digest+".json")
		if p.currentGeneration() != gen {
			return
		}
		if err := writeFileAtomic(dataPath, envBytes); err != nil {
			dataPath = ""
		}
	}

	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	if p.generation != gen {
		if dataPath != "" {
			_ = os.Remove(dataPath)
		}
		return
	}

	sizeBytes := int64(len(envBytes))
	p.memData.set(key, memDataEntry{
		key:       key,
		value:     cloned,
		category:  meta.Category,
		source:    meta.Source,
		label:     meta.Label,
		sizeBytes: sizeBytes,
		createdAt: now,
		expiresAt: expiresAt,
	}, 0, expiresAt, now)

	if dataPath != "" {
		recID := "data:" + digest
		p.diskIndex[recID] = &diskRecord{
			id:         recID,
			kind:       "data",
			key:        key,
			category:   meta.Category,
			source:     meta.Source,
			label:      meta.Label,
			dataPath:   dataPath,
			sizeBytes:  sizeBytes,
			createdAt:  now,
			expiresAt:  expiresAt,
			lastAccess: now,
		}
		p.enforceDiskQuotaLocked(cacheMaxDiskBytes(cfg), now)
	}
}

// cachedFetch resolves key through L1 memory -> L2 disk -> singleflight upstream fetcher.
func cachedFetch[T any](
	ctx context.Context,
	p *Provider,
	cfg model.MetadataConfig,
	key string,
	meta dataFetchMeta,
	ttl time.Duration,
	flights *flightGroup[T],
	fetcher func(context.Context) (T, error),
) (T, bool, error) {
	if ctx != nil && ctx.Err() != nil {
		var zero T
		return zero, false, ctx.Err()
	}

	enabled := IsCacheEnabled(cfg)
	bypass := shouldBypassCache(ctx)

	if enabled && !bypass {
		if rawVal, ok := p.getCachedData(key); ok {
			if typed, okCast := rawVal.(T); okCast {
				p.cacheMu.Lock()
				p.hits++
				p.memoryHits++
				p.cacheMu.Unlock()
				return typed, true, nil
			}
		}

		var diskVal T
		if entry, ok := p.getDiskData(key, &diskVal); ok {
			clonedVal := cloneCachedValue(diskVal)
			entry.value = clonedVal
			now := time.Now()
			p.cacheMu.Lock()
			p.memData.set(key, entry, 0, entry.expiresAt, now)
			p.hits++
			p.diskHits++
			p.cacheMu.Unlock()
			return clonedVal.(T), true, nil
		}
	}

	p.cacheMu.Lock()
	p.misses++
	gen := p.generation
	p.cacheMu.Unlock()

	sfKey := key
	if bypass {
		sfKey = "bypass:" + key
	}

	res, err := flights.do(ctx, sfKey, func(runCtx context.Context) (T, error) {
		if enabled && !bypass {
			if rawVal, ok := p.getCachedData(key); ok {
				if typed, okCast := rawVal.(T); okCast {
					return typed, nil
				}
			}
		}
		fetched, fErr := fetcher(runCtx)
		if fErr != nil {
			var zero T
			return zero, fErr
		}
		if enabled {
			p.storeCachedData(cfg, gen, key, meta, fetched, ttl)
		}
		return fetched, nil
	})
	if err != nil {
		var zero T
		return zero, false, err
	}
	if typed, ok := cloneCachedValue(res).(T); ok {
		return typed, false, nil
	}
	return res, false, nil
}

func (p *Provider) getCachedImage(cleanURL string) (memImageEntry, bool) {
	now := time.Now()
	p.cacheMu.Lock()
	entry, ok := p.memImages.get(cleanURL, now)
	p.cacheMu.Unlock()
	if !ok {
		return memImageEntry{}, false
	}
	return entry, true
}

func (p *Provider) getDiskImage(cleanURL string) (memImageEntry, bool) {
	if p.cacheDir == "" {
		return memImageEntry{}, false
	}
	recID := "image:" + cacheDigest(cleanURL)
	now := time.Now()

	p.cacheMu.Lock()
	rec, ok := p.diskIndex[recID]
	if !ok {
		p.cacheMu.Unlock()
		return memImageEntry{}, false
	}
	if !rec.expiresAt.IsZero() && now.After(rec.expiresAt) {
		p.removeDiskRecordLocked(rec)
		p.cacheMu.Unlock()
		return memImageEntry{}, false
	}
	binPath := rec.dataPath
	metaPath := rec.metaPath
	p.touchDiskAccessLocked(rec, now)
	p.cacheMu.Unlock()

	rawMeta, mErr := os.ReadFile(metaPath)
	data, bErr := os.ReadFile(binPath)
	if mErr != nil || bErr != nil || len(data) == 0 {
		p.cacheMu.Lock()
		if cur, exists := p.diskIndex[recID]; exists {
			p.removeDiskRecordLocked(cur)
		}
		p.cacheMu.Unlock()
		return memImageEntry{}, false
	}

	var meta persistedImageMeta
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		p.cacheMu.Lock()
		if cur, exists := p.diskIndex[recID]; exists {
			p.removeDiskRecordLocked(cur)
		}
		p.cacheMu.Unlock()
		return memImageEntry{}, false
	}
	if !meta.ExpiresAt.IsZero() && now.After(meta.ExpiresAt) {
		p.cacheMu.Lock()
		if cur, exists := p.diskIndex[recID]; exists {
			p.removeDiskRecordLocked(cur)
		}
		p.cacheMu.Unlock()
		return memImageEntry{}, false
	}

	etag := meta.ETag
	if etag == "" {
		etag = computeETag(data)
	}
	return memImageEntry{
		key:         cleanURL,
		data:        data,
		contentType: meta.ContentType,
		etag:        etag,
		createdAt:   meta.CreatedAt,
		expiresAt:   meta.ExpiresAt,
	}, true
}

func (p *Provider) storeCachedImage(cfg model.MetadataConfig, gen uint64, cleanURL string, data []byte, contentType, etag string, ttl time.Duration) {
	if ttl <= 0 {
		ttl = cacheImageTTL(cfg)
	}
	now := time.Now()
	expiresAt := now.Add(ttl)

	digest := cacheDigest(cleanURL)
	var binPath, metaPath string
	var metaBytes []byte

	if p.cacheDir != "" {
		binPath = filepath.Join(p.imagesDir(), digest+".bin")
		metaPath = filepath.Join(p.imagesDir(), digest+".meta.json")
		meta := persistedImageMeta{
			URL:         cleanURL,
			ContentType: contentType,
			ETag:        etag,
			SizeBytes:   int64(len(data)),
			CreatedAt:   now,
			ExpiresAt:   expiresAt,
			LastAccess:  now,
		}
		metaBytes, _ = json.Marshal(meta)
		if p.currentGeneration() != gen {
			return
		}
		if err := writeFileAtomic(binPath, data); err != nil {
			binPath = ""
			metaPath = ""
		} else if err := writeFileAtomic(metaPath, metaBytes); err != nil {
			_ = os.Remove(binPath)
			binPath = ""
			metaPath = ""
		}
	}

	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	if p.generation != gen {
		if binPath != "" {
			_ = os.Remove(binPath)
		}
		if metaPath != "" {
			_ = os.Remove(metaPath)
		}
		return
	}

	if int64(len(data)) <= maxSingleMemoryImageBytes {
		p.memImages.set(cleanURL, memImageEntry{
			key:         cleanURL,
			data:        bytes.Clone(data),
			contentType: contentType,
			etag:        etag,
			createdAt:   now,
			expiresAt:   expiresAt,
		}, int64(len(data)), expiresAt, now)
	}

	if binPath != "" && metaPath != "" {
		recID := "image:" + digest
		p.diskIndex[recID] = &diskRecord{
			id:         recID,
			kind:       "image",
			key:        cleanURL,
			category:   "image",
			source:     "image",
			label:      cleanURL,
			dataPath:   binPath,
			metaPath:   metaPath,
			sizeBytes:  int64(len(data)) + int64(len(metaBytes)),
			createdAt:  now,
			expiresAt:  expiresAt,
			lastAccess: now,
		}
		p.enforceDiskQuotaLocked(cacheMaxDiskBytes(cfg), now)
	}
}

// ClearCache removes all cached metadata and images from both L1 memory and L2 disk.
func (p *Provider) ClearCache() {
	_, _ = p.ClearCacheScope("all")
}

// ClearDataCache removes cached structured metadata entries while preserving cached images.
func (p *Provider) ClearDataCache() {
	_, _ = p.ClearCacheScope("data")
}

// ClearCacheScope clears "all", "data", or "images" from L1 memory and L2 disk.
func (p *Provider) ClearCacheScope(scope string) (removed int, freedBytes int64) {
	norm := strings.ToLower(strings.TrimSpace(scope))
	if norm != "data" && norm != "images" {
		norm = "all"
	}

	now := time.Now()
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()

	p.generation++
	p.lastClearedAt = now

	if norm == "all" || norm == "data" {
		seen := make(map[string]bool)
		for _, rec := range p.diskIndex {
			if rec.kind == "data" {
				seen[rec.key] = true
				freedBytes += p.removeDiskRecordLocked(rec)
				removed++
			}
		}
		for el := p.memData.ll.Front(); el != nil; el = el.Next() {
			it := el.Value.(*lruItem[memDataEntry])
			if !seen[it.key] {
				removed++
			}
		}
		p.memData.clear()
		if p.cacheDir != "" {
			if entries, err := os.ReadDir(p.dataDir()); err == nil {
				for _, ent := range entries {
					if !ent.IsDir() {
						_ = os.Remove(filepath.Join(p.dataDir(), ent.Name()))
					}
				}
			}
		}
	}

	if norm == "all" || norm == "images" {
		seen := make(map[string]bool)
		for _, rec := range p.diskIndex {
			if rec.kind == "image" {
				seen[rec.key] = true
				freedBytes += p.removeDiskRecordLocked(rec)
				removed++
			}
		}
		for el := p.memImages.ll.Front(); el != nil; el = el.Next() {
			it := el.Value.(*lruItem[memImageEntry])
			if !seen[it.key] {
				removed++
				if p.cacheDir == "" {
					freedBytes += it.sizeBytes
				}
			}
		}
		p.memImages.clear()
		if p.cacheDir != "" {
			if entries, err := os.ReadDir(p.imagesDir()); err == nil {
				for _, ent := range entries {
					if !ent.IsDir() {
						_ = os.Remove(filepath.Join(p.imagesDir(), ent.Name()))
					}
				}
			}
		}
	}

	return removed, freedBytes
}

// PruneCache removes expired entries from L1/L2 and enforces the configured disk size limit.
func (p *Provider) PruneCache(cfg model.MetadataConfig) (removedExpired int, evictedForCap int, freedBytes int64) {
	now := time.Now()
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()

	p.cfg = cfg
	p.lastPrunedAt = now

	removedExpired += p.memData.pruneExpired(now)
	removedExpired += p.memImages.pruneExpired(now)

	diskExp, diskCap, diskFreed := p.enforceDiskQuotaLocked(cacheMaxDiskBytes(cfg), now)
	if diskExp > removedExpired {
		removedExpired = diskExp
	}
	evictedForCap += diskCap
	freedBytes += diskFreed
	return removedExpired, evictedForCap, freedBytes
}

// MarkWarmed records the timestamp of the latest metadata cache pre-warming run.
func (p *Provider) MarkWarmed(at time.Time) {
	if at.IsZero() {
		at = time.Now()
	}
	p.cacheMu.Lock()
	p.lastWarmedAt = at
	p.cacheMu.Unlock()
}

// CacheStats returns live L1 memory and L2 disk cache telemetry.
func (p *Provider) CacheStats(cfg model.MetadataConfig, includeEntries bool) model.MetadataCacheStats {
	now := time.Now()
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()

	p.cfg = cfg

	stats := model.MetadataCacheStats{
		Enabled:            IsCacheEnabled(cfg),
		Persistent:         p.cacheDir != "",
		CacheDir:           p.cacheDir,
		TTLHours:           normalizeCacheTTLHours(cfg),
		ImageTTLDays:       normalizeImageCacheTTLDays(cfg),
		MaxSizeMB:          normalizeCacheMaxSizeMB(cfg),
		MemoryDataEntries:  p.memData.len(),
		MemoryImageEntries: p.memImages.len(),
		MemoryImageBytes:   p.memImages.bytes(),
		Hits:               p.hits,
		MemoryHits:         p.memoryHits,
		DiskHits:           p.diskHits,
		Misses:             p.misses,
	}

	totalOps := stats.Hits + stats.Misses
	if totalOps > 0 {
		stats.HitRatePercent = float64((stats.Hits*1000)/totalOps) / 10.0
	}
	if !p.lastWarmedAt.IsZero() {
		stats.LastWarmedAt = p.lastWarmedAt.Format("2006-01-02 15:04:05")
	}
	if !p.lastPrunedAt.IsZero() {
		stats.LastPrunedAt = p.lastPrunedAt.Format("2006-01-02 15:04:05")
	}
	if !p.lastClearedAt.IsZero() {
		stats.LastClearedAt = p.lastClearedAt.Format("2006-01-02 15:04:05")
	}

	// Collect entries from diskIndex (if persistent) + memory-only entries (if no disk or not yet indexed)
	entriesList := make([]model.MetadataCacheEntryInfo, 0, len(p.diskIndex)+p.memData.len()+p.memImages.len())
	seenDataKeys := make(map[string]bool)
	seenImageKeys := make(map[string]bool)

	for _, rec := range p.diskIndex {
		expired := !rec.expiresAt.IsZero() && now.After(rec.expiresAt)
		if expired {
			stats.ExpiredEntries++
		}
		if rec.kind == "data" {
			seenDataKeys[rec.key] = true
			if !expired {
				stats.DataEntries++
				switch rec.source {
				case "tmdb":
					stats.TmdbDataEntries++
				case "douban":
					stats.DoubanDataEntries++
				case "hybrid":
					stats.HybridDataEntries++
				}
			}
			stats.DataSizeBytes += rec.sizeBytes
		} else {
			seenImageKeys[rec.key] = true
			if !expired {
				stats.ImageEntries++
			}
			stats.ImageSizeBytes += rec.sizeBytes
		}

		if includeEntries {
			inMem := false
			if rec.kind == "data" {
				inMem = p.memData.has(rec.key, now)
			} else {
				inMem = p.memImages.has(rec.key, now)
			}
			entriesList = append(entriesList, model.MetadataCacheEntryInfo{
				Key:        rec.key,
				Kind:       rec.kind,
				Category:   rec.category,
				Source:     rec.source,
				Label:      rec.label,
				SizeBytes:  rec.sizeBytes,
				CreatedAt:  rec.createdAt.Format("2006-01-02 15:04:05"),
				ExpiresAt:  rec.expiresAt.Format("2006-01-02 15:04:05"),
				LastAccess: rec.lastAccess.Format("2006-01-02 15:04:05"),
				InMemory:   inMem,
				Expired:    expired,
			})
		}
	}

	// Include memory-only entries when running in memory-only mode (e.g. unit tests or unpersisted)
	for el := p.memData.ll.Front(); el != nil; el = el.Next() {
		item := el.Value.(*lruItem[memDataEntry])
		if seenDataKeys[item.key] {
			continue
		}
		entry := item.value
		expired := !entry.expiresAt.IsZero() && now.After(entry.expiresAt)
		if expired {
			stats.ExpiredEntries++
			continue
		}
		stats.DataEntries++
		switch entry.source {
		case "tmdb":
			stats.TmdbDataEntries++
		case "douban":
			stats.DoubanDataEntries++
		case "hybrid":
			stats.HybridDataEntries++
		}
		if includeEntries {
			entriesList = append(entriesList, model.MetadataCacheEntryInfo{
				Key:        entry.key,
				Kind:       "data",
				Category:   entry.category,
				Source:     entry.source,
				Label:      entry.label,
				SizeBytes:  entry.sizeBytes,
				CreatedAt:  entry.createdAt.Format("2006-01-02 15:04:05"),
				ExpiresAt:  entry.expiresAt.Format("2006-01-02 15:04:05"),
				LastAccess: entry.createdAt.Format("2006-01-02 15:04:05"),
				InMemory:   true,
				Expired:    false,
			})
		}
	}

	for el := p.memImages.ll.Front(); el != nil; el = el.Next() {
		item := el.Value.(*lruItem[memImageEntry])
		if seenImageKeys[item.key] {
			continue
		}
		entry := item.value
		expired := !entry.expiresAt.IsZero() && now.After(entry.expiresAt)
		if expired {
			stats.ExpiredEntries++
			continue
		}
		stats.ImageEntries++
		if includeEntries {
			entriesList = append(entriesList, model.MetadataCacheEntryInfo{
				Key:        entry.key,
				Kind:       "image",
				Category:   "image",
				Source:     "image",
				Label:      entry.key,
				SizeBytes:  int64(len(entry.data)),
				CreatedAt:  entry.createdAt.Format("2006-01-02 15:04:05"),
				ExpiresAt:  entry.expiresAt.Format("2006-01-02 15:04:05"),
				LastAccess: entry.createdAt.Format("2006-01-02 15:04:05"),
				InMemory:   true,
				Expired:    false,
			})
		}
	}

	stats.TotalSizeBytes = stats.DataSizeBytes + stats.ImageSizeBytes
	if includeEntries && len(entriesList) > 0 {
		sort.Slice(entriesList, func(i, j int) bool {
			return entriesList[i].LastAccess > entriesList[j].LastAccess
		})
		if len(entriesList) > recentEntriesLimit {
			entriesList = entriesList[:recentEntriesLimit]
		}
		stats.RecentEntries = entriesList
	}
	return stats
}
