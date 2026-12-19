package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"jumai/internal/model"
)

var (
	reNfoTagTitle     = regexp.MustCompile(`(?is)<title>\s*([^<]+?)\s*</title>`)
	reNfoTagOrigTitle = regexp.MustCompile(`(?is)<originaltitle>\s*([^<]+?)\s*</originaltitle>`)
	reNfoTagYear      = regexp.MustCompile(`(?is)<year>\s*(\d{4})\s*</year>`)
	reNfoTagTMDB      = regexp.MustCompile(`(?is)<(?:tmdbid|uniqueid[^>]*type=["']tmdb["'][^>]*)>\s*(\d+)\s*</(?:tmdbid|uniqueid)>`)
	reNfoTagIMDb      = regexp.MustCompile(`(?is)<(?:imdbid|id|uniqueid[^>]*type=["']imdb["'][^>]*)>\s*(tt\d{5,10})\s*</(?:imdbid|id|uniqueid)>`)
	reNfoTagDouban    = regexp.MustCompile(`(?is)<(?:doubanid|uniqueid[^>]*type=["']douban["'][^>]*)>\s*(\d{5,12})\s*</(?:doubanid|uniqueid)>`)
	reNfoTagTagline   = regexp.MustCompile(`(?is)<tagline>\s*([^<]+?)\s*</tagline>`)
	reNormalizeGroup  = regexp.MustCompile(`[\s·:：\-—_!！?？,，.。'’"“”()（）\[\]【】]+`)
)

type scannedLocalMedia struct {
	filePath      string
	relPath       string
	fileName      string
	scanRoot      string
	sizeBytes     int64
	sizeGB        float64
	nfoHint       string
	nfoTmdbID     int
	nfoImdbID     string
	nfoBangumiID  int
	nfoAniListID  int
	nfoMangaDexID string
	boundTo       string
}

type boundFileIndex struct {
	byPath   map[string]boundFileMeta
	byDevIno map[string]boundFileMeta
}

func buildBoundFileIndex(seriesList []model.Series) boundFileIndex {
	byPath := indexBoundFiles(seriesList)
	byDevIno := make(map[string]boundFileMeta, len(byPath))
	for cleanPath, meta := range byPath {
		if st, err := os.Stat(cleanPath); err == nil && !st.IsDir() {
			if key, ok := fileDevInoKey(st); ok {
				byDevIno[key] = meta
			}
		}
	}
	return boundFileIndex{
		byPath:   byPath,
		byDevIno: byDevIno,
	}
}

func isIgnoredDirectoryName(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "@eadir", "#recycle", "$recycle.bin", "system volume information", "lost+found", "__macosx":
		return true
	}
	return false
}

func isExtraOrSampleDir(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "sample", "samples", "trailer", "trailers", "extras", "extra", "featurettes", "bonus", "behind the scenes", "deleted scenes", "花絮", "预告", "预告片", "特典映像":
		return true
	}
	return false
}

func extractNfoHint(videoPath, scanRoot string) (string, int, string) {
	dir := filepath.Dir(videoPath)
	stem := strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	candidates := []string{
		filepath.Join(dir, stem+".nfo"),
		filepath.Join(dir, "movie.nfo"),
		filepath.Join(dir, "tvshow.nfo"),
	}
	parentDir := filepath.Dir(dir)
	cleanScanRoot := filepath.Clean(scanRoot)
	if parentDir != dir && (parentDir == cleanScanRoot || strings.HasPrefix(parentDir, cleanScanRoot+string(os.PathSeparator))) {
		candidates = append(candidates, filepath.Join(parentDir, "tvshow.nfo"))
	}

	for _, nfoPath := range candidates {
		info, err := os.Stat(nfoPath)
		if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > 64*1024 {
			continue
		}
		raw, err := os.ReadFile(nfoPath)
		if err != nil {
			continue
		}
		text := string(raw)
		var parts []string
		var nfoTmdbID int
		var nfoImdbID string
		if m := reNfoTagTitle.FindStringSubmatch(text); len(m) == 2 {
			parts = append(parts, "title="+strings.TrimSpace(m[1]))
		}
		if m := reNfoTagOrigTitle.FindStringSubmatch(text); len(m) == 2 {
			parts = append(parts, "orig="+strings.TrimSpace(m[1]))
		}
		if m := reNfoTagYear.FindStringSubmatch(text); len(m) == 2 {
			parts = append(parts, "year="+m[1])
		}
		if m := reNfoTagTMDB.FindStringSubmatch(text); len(m) == 2 {
			if id, pErr := strconv.Atoi(strings.TrimSpace(m[1])); pErr == nil && id > 0 {
				nfoTmdbID = id
				parts = append(parts, "tmdb="+m[1])
			}
		}
		if m := reNfoTagIMDb.FindStringSubmatch(text); len(m) == 2 {
			nfoImdbID = strings.TrimSpace(m[1])
			parts = append(parts, "imdb="+nfoImdbID)
		}
		if m := reNfoTagDouban.FindStringSubmatch(text); len(m) == 2 {
			parts = append(parts, "douban="+strings.TrimSpace(m[1]))
		}
		if m := reNfoTagTagline.FindStringSubmatch(text); len(m) == 2 {
			parts = append(parts, "tagline="+strings.TrimSpace(m[1]))
		}
		if len(parts) > 0 {
			return strings.Join(parts, "; "), nfoTmdbID, nfoImdbID
		}
	}
	return "", 0, ""
}

type diskDiscoverEvent struct {
	relPath        string
	fileName       string
	status         string // "candidate" | "skipped_bound" | "skipped_sample"
	totalFound     int
	skippedBound   int
	skippedSamples int
	candidates     int
}

func collectMediaFilesForAIScan(
	ctx context.Context,
	scanRoots []string,
	recursive bool,
	maxDepth int,
	skipBound bool,
	skipSamples bool,
	minSizeMB float64,
	boundIdx boundFileIndex,
	maxFiles int,
	onDiscover func(diskDiscoverEvent),
) (files []scannedLocalMedia, totalFound int, skippedBound int, skippedSamples int, truncated bool) {
	if maxDepth <= 0 {
		maxDepth = 16
	}
	if maxDepth > 32 {
		maxDepth = 32
	}
	hasFileLimit := maxFiles > 0

	seen := make(map[string]bool)
	isCancelled := func() bool {
		return ctx != nil && ctx.Err() != nil
	}

	for _, root := range scanRoots {
		if isCancelled() {
			break
		}
		cleanRoot := filepath.Clean(root)
		info, err := os.Stat(cleanRoot)
		if err != nil {
			continue
		}

		addFile := func(fullPath string, st os.FileInfo, inExtraDir bool) {
			if isCancelled() || seen[fullPath] {
				return
			}
			name := filepath.Base(fullPath)
			if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "._") {
				return
			}
			if !IsMediaFile(name) {
				return
			}
			isComic := IsMediaComicFile(name)
			totalFound++
			rel, rErr := filepath.Rel(cleanRoot, fullPath)
			if rErr != nil || rel == "." {
				rel = name
			}
			relSlash := filepath.ToSlash(rel)

			emitDiscover := func(status string) {
				if onDiscover == nil {
					return
				}
				onDiscover(diskDiscoverEvent{
					relPath:        relSlash,
					fileName:       name,
					status:         status,
					totalFound:     totalFound,
					skippedBound:   skippedBound,
					skippedSamples: skippedSamples,
					candidates:     len(files),
				})
			}

			stem := strings.TrimSuffix(name, filepath.Ext(name))
			parentBase := filepath.Base(filepath.Dir(fullPath))
			if skipSamples && (inExtraDir || reSkipSampleFile.MatchString(stem) || isExtraOrSampleDir(parentBase)) {
				skippedSamples++
				emitDiscover("skipped_sample")
				return
			}
			if !isComic && minSizeMB > 0 && float64(st.Size())/(1024*1024) < minSizeMB {
				skippedSamples++
				emitDiscover("skipped_sample")
				return
			}
			var boundLabel string
			bm, isBound := boundIdx.byPath[fullPath]
			if !isBound {
				if devIno, ok := fileDevInoKey(st); ok {
					bm, isBound = boundIdx.byDevIno[devIno]
				}
			}
			if isBound {
				boundLabel = fmt.Sprintf("《%s》%s", bm.seriesTitle, bm.episodeCode)
				if skipBound {
					skippedBound++
					emitDiscover("skipped_bound")
					return
				}
			}
			if hasFileLimit && len(files) >= maxFiles {
				truncated = true
				return
			}
			seen[fullPath] = true
			var nfoHint, nfoImdbID, nfoMangaDexID string
			var nfoTmdbID, nfoBangumiID, nfoAniListID int
			if isComic {
				nfoHint, nfoBangumiID, nfoAniListID, nfoMangaDexID = ExtractComicInfoHint(fullPath, cleanRoot)
			} else {
				nfoHint, nfoTmdbID, nfoImdbID = extractNfoHint(fullPath, cleanRoot)
			}
			files = append(files, scannedLocalMedia{
				filePath:      fullPath,
				relPath:       relSlash,
				fileName:      name,
				scanRoot:      cleanRoot,
				sizeBytes:     st.Size(),
				sizeGB:        computeFileSizeGB(st.Size()),
				nfoHint:       nfoHint,
				nfoTmdbID:     nfoTmdbID,
				nfoImdbID:     nfoImdbID,
				nfoBangumiID:  nfoBangumiID,
				nfoAniListID:  nfoAniListID,
				nfoMangaDexID: nfoMangaDexID,
				boundTo:       boundLabel,
			})
			emitDiscover("candidate")
		}

		if !info.IsDir() {
			addFile(cleanRoot, info, false)
			continue
		}

		seenDirs := make(map[string]bool)
		var walk func(cur string, depth int, inExtraDir bool)
		walk = func(cur string, depth int, inExtraDir bool) {
			if isCancelled() {
				return
			}
			if hasFileLimit && len(files) >= maxFiles {
				truncated = true
				return
			}
			realDir := cur
			if resolved, rErr := filepath.EvalSymlinks(cur); rErr == nil && resolved != "" {
				realDir = resolved
			}
			if seenDirs[realDir] {
				return
			}
			seenDirs[realDir] = true
			entries, rErr := os.ReadDir(cur)
			if rErr != nil {
				return
			}
			sort.Slice(entries, func(i, j int) bool {
				return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
			})
			for _, de := range entries {
				if isCancelled() {
					return
				}
				name := de.Name()
				if isIgnoredDirectoryName(name) {
					continue
				}
				full := filepath.Join(cur, name)
				st, sErr := os.Stat(full)
				if sErr != nil {
					continue
				}
				if st.IsDir() {
					if recursive && depth < maxDepth {
						walk(full, depth+1, inExtraDir || isExtraOrSampleDir(name))
					}
					continue
				}
				addFile(filepath.Clean(full), st, inExtraDir)
			}
		}
		walk(cleanRoot, 0, false)
	}

	return files, totalFound, skippedBound, skippedSamples, truncated
}
