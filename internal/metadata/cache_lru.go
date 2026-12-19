package metadata

import (
	"container/list"
	"context"
	"sync"
	"time"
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
