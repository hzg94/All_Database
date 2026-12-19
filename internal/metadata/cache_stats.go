package metadata

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"jumai/internal/model"
)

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
				case "omdb":
					stats.OmdbDataEntries++
				case "bangumi":
					stats.BangumiDataEntries++
				case "anilist":
					stats.AniListDataEntries++
				case "mangadex":
					stats.MangaDexDataEntries++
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
		case "omdb":
			stats.OmdbDataEntries++
		case "bangumi":
			stats.BangumiDataEntries++
		case "anilist":
			stats.AniListDataEntries++
		case "mangadex":
			stats.MangaDexDataEntries++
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
