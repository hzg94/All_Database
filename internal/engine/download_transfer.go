package engine

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"jumai/internal/indexer"
	"jumai/internal/model"
)

// SubmittedDownloadTask describes a task accepted by a real remote download client.
type SubmittedDownloadTask struct {
	ExternalID  string
	InfoHash    string
	Name        string
	Status      string // "downloading" | "queued" | "paused" | "completed"
	ClientState string
	Progress    float64
	SpeedMBps   float64
	EtaMinutes  int
	SizeGB      float64
	SavePath    string
	ContentPath string
	Files       []string
}

// LiveDownloadTask represents real-time status fetched from a remote download client's queue/history.
type LiveDownloadTask struct {
	ExternalID         string
	PreviousExternalID string
	InfoHash           string
	InfoHashV2         string
	Name               string
	Status             string // "downloading" | "queued" | "paused" | "completed" | "failed"
	ClientState        string
	Progress           float64 // 0 - 100
	SpeedMBps          float64
	EtaMinutes         int
	TotalBytes         int64
	SavePath           string
	ContentPath        string
	Files              []string
	ErrorMessage       string
}

// NormalizeInfoHash normalizes a 40-char hex or 32-char Base32 BTIH into lowercase 40-char hex.
func NormalizeInfoHash(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(clean), "magnet:") {
		clean = indexer.ExtractInfoHashFromMagnet(clean)
	}
	if len(clean) == 40 {
		if _, err := hex.DecodeString(clean); err == nil {
			return strings.ToLower(clean)
		}
	}
	if len(clean) == 32 {
		dec, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(clean))
		if err == nil && len(dec) == 20 {
			return hex.EncodeToString(dec)
		}
	}
	return strings.ToLower(clean)
}

// ============================================================================
// Minimal Pure-Go Bencode Scanner for .torrent InfoHash & Metadata Extraction
// ============================================================================

type TorrentMetainfo struct {
	InfoHash  string
	Name      string
	TotalSize int64
}

// ParseTorrentBytesInfo parses a raw .torrent bencoded byte slice and extracts its exact SHA-1 info_hash, name, and byte size.
func ParseTorrentBytesInfo(data []byte) (TorrentMetainfo, bool) {
	if len(data) < 12 || data[0] != 'd' {
		return TorrentMetainfo{}, false
	}
	pos := 1
	var meta TorrentMetainfo
	foundInfo := false

	for pos < len(data) && data[pos] != 'e' {
		key, nextPos, ok := readBencodeBytes(data, pos)
		if !ok {
			return TorrentMetainfo{}, false
		}
		pos = nextPos
		if string(key) == "info" {
			valStart := pos
			infoMeta, valEnd, ok := parseBencodeInfoDict(data, pos)
			if !ok {
				return TorrentMetainfo{}, false
			}
			sum := sha1.Sum(data[valStart:valEnd])
			meta.InfoHash = hex.EncodeToString(sum[:])
			meta.Name = infoMeta.Name
			meta.TotalSize = infoMeta.TotalSize
			foundInfo = true
			pos = valEnd
		} else {
			nextVal, ok := skipBencodeValue(data, pos)
			if !ok {
				return TorrentMetainfo{}, false
			}
			pos = nextVal
		}
	}
	if !foundInfo || meta.InfoHash == "" {
		return TorrentMetainfo{}, false
	}
	return meta, true
}

func readBencodeBytes(data []byte, pos int) ([]byte, int, bool) {
	if pos >= len(data) || data[pos] < '0' || data[pos] > '9' {
		return nil, pos, false
	}
	colon := bytes.IndexByte(data[pos:], ':')
	if colon <= 0 {
		return nil, pos, false
	}
	length, err := strconv.Atoi(string(data[pos : pos+colon]))
	if err != nil || length < 0 {
		return nil, pos, false
	}
	start := pos + colon + 1
	end := start + length
	if end > len(data) {
		return nil, pos, false
	}
	return data[start:end], end, true
}

func readBencodeInt(data []byte, pos int) (int64, int, bool) {
	if pos >= len(data) || data[pos] != 'i' {
		return 0, pos, false
	}
	endIdx := bytes.IndexByte(data[pos+1:], 'e')
	if endIdx <= 0 {
		return 0, pos, false
	}
	val, err := strconv.ParseInt(string(data[pos+1:pos+1+endIdx]), 10, 64)
	if err != nil {
		return 0, pos, false
	}
	return val, pos + 1 + endIdx + 1, true
}

func skipBencodeValue(data []byte, pos int) (int, bool) {
	if pos >= len(data) {
		return pos, false
	}
	switch {
	case data[pos] == 'i':
		_, next, ok := readBencodeInt(data, pos)
		return next, ok
	case data[pos] == 'l':
		cur := pos + 1
		for cur < len(data) && data[cur] != 'e' {
			next, ok := skipBencodeValue(data, cur)
			if !ok {
				return pos, false
			}
			cur = next
		}
		if cur >= len(data) || data[cur] != 'e' {
			return pos, false
		}
		return cur + 1, true
	case data[pos] == 'd':
		cur := pos + 1
		for cur < len(data) && data[cur] != 'e' {
			_, kEnd, ok := readBencodeBytes(data, cur)
			if !ok {
				return pos, false
			}
			vEnd, ok := skipBencodeValue(data, kEnd)
			if !ok {
				return pos, false
			}
			cur = vEnd
		}
		if cur >= len(data) || data[cur] != 'e' {
			return pos, false
		}
		return cur + 1, true
	case data[pos] >= '0' && data[pos] <= '9':
		_, next, ok := readBencodeBytes(data, pos)
		return next, ok
	default:
		return pos, false
	}
}

func parseBencodeInfoDict(data []byte, pos int) (TorrentMetainfo, int, bool) {
	if pos >= len(data) || data[pos] != 'd' {
		return TorrentMetainfo{}, pos, false
	}
	cur := pos + 1
	var out TorrentMetainfo
	for cur < len(data) && data[cur] != 'e' {
		keyBytes, kEnd, ok := readBencodeBytes(data, cur)
		if !ok {
			return TorrentMetainfo{}, pos, false
		}
		key := string(keyBytes)
		switch key {
		case "name.utf-8", "name":
			if valBytes, vEnd, ok := readBencodeBytes(data, kEnd); ok {
				if key == "name.utf-8" || out.Name == "" {
					out.Name = strings.TrimSpace(string(valBytes))
				}
				cur = vEnd
				continue
			}
		case "length":
			if length, vEnd, ok := readBencodeInt(data, kEnd); ok {
				out.TotalSize += length
				cur = vEnd
				continue
			}
		case "files":
			if curFilesSize, vEnd, ok := parseBencodeFilesList(data, kEnd); ok {
				out.TotalSize += curFilesSize
				cur = vEnd
				continue
			}
		}
		vEnd, ok := skipBencodeValue(data, kEnd)
		if !ok {
			return TorrentMetainfo{}, pos, false
		}
		cur = vEnd
	}
	if cur >= len(data) || data[cur] != 'e' {
		return TorrentMetainfo{}, pos, false
	}
	return out, cur + 1, true
}

func parseBencodeFilesList(data []byte, pos int) (int64, int, bool) {
	if pos >= len(data) || data[pos] != 'l' {
		return 0, pos, false
	}
	cur := pos + 1
	var total int64
	for cur < len(data) && data[cur] != 'e' {
		if data[cur] != 'd' {
			next, ok := skipBencodeValue(data, cur)
			if !ok {
				return 0, pos, false
			}
			cur = next
			continue
		}
		dCur := cur + 1
		for dCur < len(data) && data[dCur] != 'e' {
			kBytes, kEnd, ok := readBencodeBytes(data, dCur)
			if !ok {
				return 0, pos, false
			}
			if string(kBytes) == "length" {
				if ln, vEnd, ok := readBencodeInt(data, kEnd); ok {
					total += ln
					dCur = vEnd
					continue
				}
			}
			vEnd, ok := skipBencodeValue(data, kEnd)
			if !ok {
				return 0, pos, false
			}
			dCur = vEnd
		}
		if dCur >= len(data) || data[dCur] != 'e' {
			return 0, pos, false
		}
		cur = dCur + 1
	}
	if cur >= len(data) || data[cur] != 'e' {
		return 0, pos, false
	}
	return total, cur + 1, true
}

// ============================================================================
// Redirect-Safe .torrent / .nzb Fetcher (Intercepts Prowlarr/Jackett magnet: 302)
// ============================================================================

var errMagnetRedirect = errors.New("redirected to magnet URI")

type resolvedReleasePayload struct {
	MagnetURL    string
	DownloadURL  string
	InfoHash     string
	TorrentBytes []byte
	NZBBytes     []byte
	MetaName     string
	MetaSizeGB   float64
}

func resolveReleasePayload(ctx context.Context, rel model.ReleaseCandidate) (resolvedReleasePayload, error) {
	proto := normalizeReleaseProtocol(rel.Protocol)
	infoHash := NormalizeInfoHash(rel.InfoHash)
	magnet := strings.TrimSpace(rel.MagnetURL)
	dlURL := strings.TrimSpace(rel.DownloadURL)

	if strings.HasPrefix(strings.ToLower(dlURL), "magnet:") {
		if magnet == "" {
			magnet = dlURL
		}
		dlURL = ""
	}
	if infoHash == "" && magnet != "" {
		infoHash = NormalizeInfoHash(magnet)
	}
	if proto == "Torrent" && magnet == "" && len(infoHash) == 40 {
		magnet = indexer.BuildMagnetURI(infoHash, rel.Title)
	}

	out := resolvedReleasePayload{
		MagnetURL:   magnet,
		DownloadURL: dlURL,
		InfoHash:    infoHash,
	}

	if proto == "Usenet" {
		if dlURL == "" {
			return out, fmt.Errorf("%w: 该 Usenet 资源缺少有效的 NZB 下载地址", ErrValidation)
		}
		if body, redirectedMagnet, err := fetchRemoteReleaseFile(ctx, dlURL); err == nil && redirectedMagnet == "" && len(body) > 0 {
			trimmed := bytes.TrimSpace(body)
			if bytes.Contains(trimmed, []byte("<nzb")) || bytes.HasPrefix(trimmed, []byte("<?xml")) {
				out.NZBBytes = body
			}
		}
		return out, nil
	}

	// Torrent protocol: require at least one of MagnetURL, DownloadURL, or InfoHash
	if out.MagnetURL == "" && out.DownloadURL == "" && out.InfoHash == "" {
		return out, fmt.Errorf("%w: 所选资源缺少有效的磁力链接 (Magnet) 或种子下载地址 (.torrent)，无法推送至下载器", ErrValidation)
	}

	// If we have an HTTP(S) DownloadURL, try fetching the .torrent file so private PT passkeys / Prowlarr magnet redirects resolve locally
	if out.DownloadURL != "" && (strings.HasPrefix(strings.ToLower(out.DownloadURL), "http://") || strings.HasPrefix(strings.ToLower(out.DownloadURL), "https://")) {
		body, redirectedMagnet, fetchErr := fetchRemoteReleaseFile(ctx, out.DownloadURL)
		if redirectedMagnet != "" {
			out.MagnetURL = redirectedMagnet
			if h := NormalizeInfoHash(redirectedMagnet); h != "" {
				out.InfoHash = h
			}
			out.DownloadURL = ""
		} else if fetchErr == nil && len(body) > 0 {
			if meta, ok := ParseTorrentBytesInfo(body); ok {
				out.TorrentBytes = body
				out.InfoHash = meta.InfoHash
				out.MetaName = meta.Name
				if meta.TotalSize > 0 {
					out.MetaSizeGB = indexer.BytesToGB(meta.TotalSize)
				}
				if out.MagnetURL == "" && out.InfoHash != "" {
					title := rel.Title
					if title == "" {
						title = meta.Name
					}
					out.MagnetURL = indexer.BuildMagnetURI(out.InfoHash, title)
				}
			} else if trimmed := strings.TrimSpace(string(body)); strings.HasPrefix(strings.ToLower(trimmed), "magnet:") {
				out.MagnetURL = trimmed
				if h := NormalizeInfoHash(trimmed); h != "" {
					out.InfoHash = h
				}
				out.DownloadURL = ""
			}
		} else if fetchErr != nil && out.MagnetURL == "" {
			return out, fmt.Errorf("%w: 拉取种子文件失败 (%v)", ErrValidation, fetchErr)
		}
	}

	if out.MagnetURL == "" && out.DownloadURL == "" && len(out.TorrentBytes) == 0 {
		return out, fmt.Errorf("%w: 无法解析有效的磁力链接或种子数据", ErrValidation)
	}
	return out, nil
}

func fetchRemoteReleaseFile(ctx context.Context, targetURL string) (data []byte, magnetRedirect string, err error) {
	var capturedMagnet string
	tr := http.DefaultTransport
	if CustomDownloadTransport != nil {
		tr = CustomDownloadTransport
	} else if indexer.CustomTransport != nil {
		tr = indexer.CustomTransport
	} else {
		tr = &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout: 5 * time.Second,
			}).DialContext,
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true, //nolint:gosec // supports self-signed local Prowlarr/Jackett endpoints
			},
		}
	}

	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if strings.HasPrefix(strings.ToLower(req.URL.String()), "magnet:") {
				capturedMagnet = req.URL.String()
				return errMagnetRedirect
			}
			if len(via) >= 6 {
				return errors.New("重定向次数过多")
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Jumai/2.5 (Torrent/NZB Grabber)")
	resp, err := client.Do(req)
	if err != nil {
		if capturedMagnet != "" || errors.Is(err, errMagnetRedirect) {
			return nil, capturedMagnet, nil
		}
		// Also check if Location header redirect failed inside url.Parse for magnet:?xt=...
		if strings.Contains(strings.ToLower(err.Error()), "magnet:") {
			if idx := strings.Index(strings.ToLower(err.Error()), "magnet:"); idx >= 0 {
				mag := strings.Trim(err.Error()[idx:], `"' `)
				return nil, mag, nil
			}
		}
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if loc := strings.TrimSpace(resp.Header.Get("Location")); strings.HasPrefix(strings.ToLower(loc), "magnet:") {
		return nil, loc, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
	if err != nil {
		return nil, "", err
	}
	return raw, "", nil
}

// ============================================================================
// Unified Download Client RPC Dispatcher (Submit / Query / Pause / Remove)
// ============================================================================

func effectiveClientCategory(dc model.DownloadClient, seriesType model.SeriesType) string {
	if seriesType == model.SeriesAnime && strings.TrimSpace(dc.AnimeCategory) != "" {
		return strings.TrimSpace(dc.AnimeCategory)
	}
	return strings.TrimSpace(dc.Category)
}

func downloadClientOriginAndAddr(dc model.DownloadClient) (origin string, addr string) {
	scheme := "http"
	if dc.UseSSL {
		scheme = "https"
	}
	addr = net.JoinHostPort(dc.Host, fmt.Sprintf("%d", dc.Port))
	origin = fmt.Sprintf("%s://%s", scheme, addr)
	return origin, addr
}

// DownloadSubmitOptions carries optional per-indexer seeding overrides and series/indexer tags when submitting a task.
type DownloadSubmitOptions struct {
	Indexer    *model.Indexer
	SeriesTags []string
	SeasonPack bool
}

var (
	reSeasonPackMarker  = regexp.MustCompile(`(?i)(?:\bseason\s*\d+\b|\bs\d{1,2}(?:\s*[-~]\s*s?\d{1,2})?\b|\bcomplete\b|全\s*\d+\s*[集話话]|全集|合集|\b\d{1,3}\s*[-~]\s*\d{1,3}\s*(?:end|fin|集|話|话)?\b)`)
	reSingleEpisodeCode = regexp.MustCompile(`(?i)\bs\d{1,2}e\d{1,3}\b`)
	reMultiEpisodeRange = regexp.MustCompile(`(?i)\bs\d{1,2}e\d{1,3}\s*[-~]\s*e?\d{1,3}\b`)
)

func isSeasonPackReleaseTitle(title string) bool {
	t := strings.TrimSpace(title)
	if t == "" {
		return false
	}
	if reMultiEpisodeRange.MatchString(t) {
		return true
	}
	if reSingleEpisodeCode.MatchString(t) {
		return false
	}
	return reSeasonPackMarker.MatchString(t)
}

func applyDownloadSubmitOptions(dc model.DownloadClient, rel model.ReleaseCandidate, opts []DownloadSubmitOptions) model.DownloadClient {
	if len(opts) == 0 {
		return dc
	}
	opt := opts[0]
	mergedTags := append([]string(nil), dc.Tags...)
	if opt.Indexer != nil {
		mergedTags = append(mergedTags, opt.Indexer.Tags...)
		if opt.Indexer.SeedRatio > 0 {
			dc.SeedRatioLimit = opt.Indexer.SeedRatio
		}
		seasonPack := opt.SeasonPack || isSeasonPackReleaseTitle(rel.Title)
		if seasonPack && opt.Indexer.SeasonPackSeedTimeMinutes > 0 {
			dc.SeedTimeLimitMinutes = opt.Indexer.SeasonPackSeedTimeMinutes
		} else if opt.Indexer.SeedTimeMinutes > 0 {
			dc.SeedTimeLimitMinutes = opt.Indexer.SeedTimeMinutes
		}
	}
	if len(opt.SeriesTags) > 0 {
		mergedTags = append(mergedTags, opt.SeriesTags...)
	}
	if len(mergedTags) > 0 {
		dc.Tags = cleanStringList(mergedTags)
	}
	return dc
}

// SubmitDownloadTask sends a real torrent/magnet/NZB download job to the configured client over its native RPC API.
func SubmitDownloadTask(
	ctx context.Context,
	rawDC model.DownloadClient,
	rel model.ReleaseCandidate,
	seriesType model.SeriesType,
	opts ...DownloadSubmitOptions,
) (SubmittedDownloadTask, error) {
	dc := applyDownloadSubmitOptions(NormalizeDownloadClient(rawDC), rel, opts)
	payload, err := resolveReleasePayload(ctx, rel)
	if err != nil {
		return SubmittedDownloadTask{}, err
	}

	origin, addr := downloadClientOriginAndAddr(dc)
	client := newDownloadClientHTTP(dc, 12*time.Second)
	category := effectiveClientCategory(dc, seriesType)

	var submitted SubmittedDownloadTask
	switch dc.Implementation {
	case "qBittorrent":
		submitted, err = submitQBittorrent(ctx, client, dc, origin, addr, rel, payload, category)
	case "Transmission":
		submitted, err = submitTransmission(ctx, client, dc, origin, addr, rel, payload)
	case "Aria2":
		submitted, err = submitAria2(ctx, client, dc, origin, addr, rel, payload)
	case "Deluge":
		submitted, err = submitDeluge(ctx, client, dc, origin, addr, rel, payload)
	case "rTorrent":
		submitted, err = submitRTorrent(ctx, client, dc, origin, addr, rel, payload, category)
	case "SABnzbd":
		submitted, err = submitSABnzbd(ctx, client, dc, origin, addr, rel, payload, category)
	case "NZBGet":
		submitted, err = submitNZBGet(ctx, client, dc, origin, addr, rel, payload, category)
	default:
		return SubmittedDownloadTask{}, fmt.Errorf("%w: 不支持的下载客户端类型 %s", ErrValidation, dc.Implementation)
	}
	if err != nil {
		return SubmittedDownloadTask{}, err
	}

	if submitted.InfoHash == "" && payload.InfoHash != "" {
		submitted.InfoHash = payload.InfoHash
	}
	if submitted.ExternalID == "" && submitted.InfoHash != "" {
		submitted.ExternalID = submitted.InfoHash
	}
	if submitted.SizeGB <= 0 {
		if payload.MetaSizeGB > 0 {
			submitted.SizeGB = payload.MetaSizeGB
		} else {
			submitted.SizeGB = rel.SizeGB
		}
	}
	if submitted.Status == "" {
		if dc.InitialState == "paused" {
			submitted.Status = "paused"
		} else {
			submitted.Status = "downloading"
		}
	}
	if submitted.SavePath == "" && dc.SavePath != "" {
		submitted.SavePath = dc.SavePath
	}
	return submitted, nil
}

// QueryDownloadClientTasks polls a download client for real-time progress, speed, ETA, state, and content paths.
func QueryDownloadClientTasks(
	ctx context.Context,
	rawDC model.DownloadClient,
	tracked []model.QueueItem,
) ([]LiveDownloadTask, error) {
	dc := NormalizeDownloadClient(rawDC)
	origin, addr := downloadClientOriginAndAddr(dc)
	client := newDownloadClientHTTP(dc, 8*time.Second)

	switch dc.Implementation {
	case "qBittorrent":
		return queryQBittorrent(ctx, client, dc, origin, addr, tracked)
	case "Transmission":
		return queryTransmission(ctx, client, dc, origin, addr)
	case "Aria2":
		return queryAria2(ctx, client, dc, origin, addr, tracked)
	case "Deluge":
		return queryDeluge(ctx, client, dc, origin, addr)
	case "rTorrent":
		return queryRTorrent(ctx, client, dc, origin, addr)
	case "SABnzbd":
		return querySABnzbd(ctx, client, dc, origin, addr)
	case "NZBGet":
		return queryNZBGet(ctx, client, dc, origin, addr)
	default:
		return nil, fmt.Errorf("不支持的下载客户端类型 %s", dc.Implementation)
	}
}

// SetDownloadTaskPaused pauses or resumes a specific download task on the remote download client.
func SetDownloadTaskPaused(
	ctx context.Context,
	rawDC model.DownloadClient,
	externalID string,
	infoHash string,
	paused bool,
) error {
	dc := NormalizeDownloadClient(rawDC)
	id := strings.TrimSpace(externalID)
	if id == "" {
		id = NormalizeInfoHash(infoHash)
	}
	if id == "" {
		return fmt.Errorf("%w: 该队列任务缺少下载客户端远端标识，无法远程切换状态", ErrValidation)
	}
	origin, addr := downloadClientOriginAndAddr(dc)
	client := newDownloadClientHTTP(dc, 8*time.Second)

	switch dc.Implementation {
	case "qBittorrent":
		return setPausedQBittorrent(ctx, client, dc, origin, addr, id, paused)
	case "Transmission":
		return setPausedTransmission(ctx, client, dc, origin, addr, id, paused)
	case "Aria2":
		return setPausedAria2(ctx, client, dc, origin, addr, id, paused)
	case "Deluge":
		return setPausedDeluge(ctx, client, dc, origin, addr, id, paused)
	case "rTorrent":
		return setPausedRTorrent(ctx, client, dc, origin, addr, id, paused)
	case "SABnzbd":
		return setPausedSABnzbd(ctx, client, dc, origin, addr, id, paused)
	case "NZBGet":
		return setPausedNZBGet(ctx, client, dc, origin, addr, id, paused)
	default:
		return fmt.Errorf("%w: 不支持的下载客户端类型 %s", ErrValidation, dc.Implementation)
	}
}

// RemoveDownloadTask deletes a download task from the remote download client (optionally deleting downloaded files).
func RemoveDownloadTask(
	ctx context.Context,
	rawDC model.DownloadClient,
	externalID string,
	infoHash string,
	deleteFiles bool,
) error {
	dc := NormalizeDownloadClient(rawDC)
	id := strings.TrimSpace(externalID)
	if id == "" {
		id = NormalizeInfoHash(infoHash)
	}
	if id == "" {
		return nil
	}
	origin, addr := downloadClientOriginAndAddr(dc)
	client := newDownloadClientHTTP(dc, 8*time.Second)

	switch dc.Implementation {
	case "qBittorrent":
		return removeQBittorrent(ctx, client, dc, origin, addr, id, deleteFiles)
	case "Transmission":
		return removeTransmission(ctx, client, dc, origin, addr, id, deleteFiles)
	case "Aria2":
		return removeAria2(ctx, client, dc, origin, addr, id)
	case "Deluge":
		return removeDeluge(ctx, client, dc, origin, addr, id, deleteFiles)
	case "rTorrent":
		return removeRTorrent(ctx, client, dc, origin, addr, id)
	case "SABnzbd":
		return removeSABnzbd(ctx, client, dc, origin, addr, id, deleteFiles)
	case "NZBGet":
		return removeNZBGet(ctx, client, dc, origin, addr, id)
	default:
		return nil
	}
}

func bytesPerSecToMBps(bps int64) float64 {
	if bps <= 0 {
		return 0
	}
	return math.Round((float64(bps)/(1024*1024))*100) / 100
}

func secondsToEtaMinutes(sec int64, progress float64) int {
	if progress >= 100 || sec <= 0 || sec >= 8640000 {
		return 0
	}
	mins := int(math.Ceil(float64(sec) / 60.0))
	if mins < 1 {
		mins = 1
	}
	return mins
}

// ============================================================================
// 1. qBittorrent WebAPI v2 (v4.x & v5.x Compatible)
// ============================================================================

func qbBaseURL(dc model.DownloadClient, origin string) string {
	basePath := strings.TrimSuffix(strings.TrimRight(dc.URLBase, "/"), "/api/v2")
	return origin + basePath
}

func qbAuthenticate(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string) (string, error) {
	baseURL := qbBaseURL(dc, origin)
	if dc.Username == "" && dc.Password == "" {
		return baseURL, nil
	}
	form := url.Values{}
	form.Set("username", dc.Username)
	form.Set("password", dc.Password)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v2/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", baseURL+"/")
	req.Header.Set("User-Agent", "Jumai/2.5 (qBittorrent RPC)")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
	}
	body := readBoundedString(resp.Body, 8*1024)
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || strings.EqualFold(body, "Fails.") {
		return "", fmt.Errorf("%w: qBittorrent 登录认证失败 (%s)", ErrValidation, dc.Name)
	}
	return baseURL, nil
}

func mapQBState(rawState string, progressFrac float64) string {
	st := strings.TrimSpace(rawState)
	lower := strings.ToLower(st)
	if progressFrac >= 0.9999 {
		switch lower {
		case "error", "missingfiles":
			return "failed"
		case "checkingdl", "allocating":
		default:
			return "completed"
		}
	}
	switch lower {
	case "uploading", "pausedup", "stoppedup", "stalledup", "queuedup", "forcedup", "checkingup":
		return "completed"
	case "error", "missingfiles":
		return "failed"
	case "pauseddl", "stoppeddl":
		return "paused"
	case "queueddl", "checkingdl", "checkingresumedata", "allocating":
		return "queued"
	default:
		return "downloading"
	}
}

type qbTorrentInfoRow struct {
	Hash        string  `json:"hash"`
	InfohashV1  string  `json:"infohash_v1"`
	InfohashV2  string  `json:"infohash_v2"`
	Name        string  `json:"name"`
	Size        int64   `json:"size"`
	TotalSize   int64   `json:"total_size"`
	Progress    float64 `json:"progress"`
	Dlspeed     int64   `json:"dlspeed"`
	Eta         int64   `json:"eta"`
	State       string  `json:"state"`
	Category    string  `json:"category"`
	SavePath    string  `json:"save_path"`
	ContentPath string  `json:"content_path"`
	RootPath    string  `json:"root_path"`
	AddedOn     int64   `json:"added_on"`
}

func submitQBittorrent(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin, addr string,
	rel model.ReleaseCandidate,
	payload resolvedReleasePayload,
	category string,
) (SubmittedDownloadTask, error) {
	baseURL, err := qbAuthenticate(ctx, client, dc, origin, addr)
	if err != nil {
		return SubmittedDownloadTask{}, err
	}

	var bodyBuf bytes.Buffer
	mw := multipart.NewWriter(&bodyBuf)

	if len(payload.TorrentBytes) > 0 {
		hdr := make(textproto.MIMEHeader)
		safeFile := sanitizeSinglePathSegment(rel.Title, true)
		if safeFile == "" {
			safeFile = "release"
		}
		hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="torrents"; filename="%s.torrent"`, safeFile))
		hdr.Set("Content-Type", "application/x-bittorrent")
		part, pErr := mw.CreatePart(hdr)
		if pErr != nil {
			return SubmittedDownloadTask{}, pErr
		}
		if _, wErr := part.Write(payload.TorrentBytes); wErr != nil {
			return SubmittedDownloadTask{}, wErr
		}
	} else {
		targetURI := payload.MagnetURL
		if targetURI == "" {
			targetURI = payload.DownloadURL
		}
		_ = mw.WriteField("urls", targetURI)
	}

	if category != "" {
		_ = mw.WriteField("category", category)
	}
	if len(dc.Tags) > 0 {
		_ = mw.WriteField("tags", strings.Join(dc.Tags, ","))
	}
	if dc.SavePath != "" {
		_ = mw.WriteField("savepath", dc.SavePath)
	}
	if dc.InitialState == "paused" {
		_ = mw.WriteField("paused", "true")
		_ = mw.WriteField("stopped", "true")
	}
	switch dc.ContentLayout {
	case "subfolder":
		_ = mw.WriteField("contentLayout", "Subfolder")
		_ = mw.WriteField("root_folder", "true")
	case "noSubfolder":
		_ = mw.WriteField("contentLayout", "NoSubfolder")
		_ = mw.WriteField("root_folder", "false")
	}
	if dc.SequentialOrder {
		_ = mw.WriteField("sequentialDownload", "true")
	}
	if dc.FirstAndLastPiece {
		_ = mw.WriteField("firstLastPiecePrio", "true")
	}
	if dc.SeedRatioLimit > 0 {
		_ = mw.WriteField("ratioLimit", fmt.Sprintf("%.2f", dc.SeedRatioLimit))
	}
	if dc.SeedTimeLimitMinutes > 0 {
		_ = mw.WriteField("seedingTimeLimit", strconv.Itoa(dc.SeedTimeLimitMinutes))
	}
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v2/torrents/add", &bodyBuf)
	if err != nil {
		return SubmittedDownloadTask{}, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", baseURL+"/")
	req.Header.Set("User-Agent", "Jumai/2.5 (qBittorrent RPC)")

	resp, err := client.Do(req)
	if err != nil {
		return SubmittedDownloadTask{}, fmt.Errorf("%w: 推送任务至 qBittorrent 失败：%s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
	}
	respBody := readBoundedString(resp.Body, 16*1024)
	_ = resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		return SubmittedDownloadTask{}, fmt.Errorf("%w: qBittorrent 拒绝添加种子 (HTTP %d)：请检查用户名密码权限", ErrValidation, resp.StatusCode)
	}
	if resp.StatusCode == http.StatusUnsupportedMediaType || strings.EqualFold(respBody, "Fails.") {
		return SubmittedDownloadTask{}, fmt.Errorf("%w: qBittorrent 拒绝了该种子或磁力链接 (%s)", ErrValidation, respBody)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SubmittedDownloadTask{}, fmt.Errorf("%w: qBittorrent 添加任务返回异常状态 HTTP %d (%s)", ErrValidation, resp.StatusCode, respBody)
	}

	hash := NormalizeInfoHash(payload.InfoHash)
	out := SubmittedDownloadTask{
		ExternalID: hash,
		InfoHash:   hash,
		Name:       rel.Title,
		SavePath:   dc.SavePath,
	}

	// Query torrents/info right away to backfill hash (including hybrid v1/v2 torrents) or read initial live state/content_path
	rows, qErr := fetchQBTorrentRows(ctx, client, baseURL, origin, hash)
	if (qErr != nil || len(rows) == 0) && hash != "" {
		rows, qErr = fetchQBTorrentRows(ctx, client, baseURL, origin, "")
	}
	if qErr == nil && len(rows) > 0 {
		var matched *qbTorrentInfoRow
		if hash != "" {
			for i := range rows {
				h := strings.ToLower(strings.TrimSpace(rows[i].Hash))
				h1 := strings.ToLower(strings.TrimSpace(rows[i].InfohashV1))
				h2 := strings.ToLower(strings.TrimSpace(rows[i].InfohashV2))
				if h == hash || h1 == hash || (h2 != "" && strings.HasPrefix(h2, hash)) {
					matched = &rows[i]
					break
				}
			}
		}
		if matched == nil {
			// Match most recently added torrent matching category or title
			sort.Slice(rows, func(i, j int) bool {
				return rows[i].AddedOn > rows[j].AddedOn
			})
			wantTitle := strings.ToLower(strings.TrimSpace(rel.Title))
			wantMeta := strings.ToLower(strings.TrimSpace(payload.MetaName))
			for i := range rows {
				rn := strings.ToLower(strings.TrimSpace(rows[i].Name))
				if (wantTitle != "" && (rn == wantTitle || strings.Contains(wantTitle, rn) || strings.Contains(rn, wantTitle))) ||
					(wantMeta != "" && rn == wantMeta) {
					matched = &rows[i]
					break
				}
			}
		}
		if matched != nil {
			h := strings.ToLower(strings.TrimSpace(matched.Hash))
			if h != "" {
				out.ExternalID = h
				if out.InfoHash == "" {
					if h1 := strings.ToLower(strings.TrimSpace(matched.InfohashV1)); h1 != "" {
						out.InfoHash = h1
					} else {
						out.InfoHash = h
					}
				}
			}
			out.Name = matched.Name
			out.ClientState = matched.State
			out.Status = mapQBState(matched.State, matched.Progress)
			out.Progress = math.Min(100, math.Max(0, math.Round(matched.Progress*1000)/10))
			out.SpeedMBps = bytesPerSecToMBps(matched.Dlspeed)
			out.EtaMinutes = secondsToEtaMinutes(matched.Eta, out.Progress)
			sz := matched.TotalSize
			if sz <= 0 {
				sz = matched.Size
			}
			if sz > 0 {
				out.SizeGB = indexer.BytesToGB(sz)
			}
			if matched.SavePath != "" {
				out.SavePath = matched.SavePath
			}
			if matched.ContentPath != "" {
				out.ContentPath = matched.ContentPath
			} else if matched.RootPath != "" {
				out.ContentPath = matched.RootPath
			}
			if out.Status == "completed" && out.ExternalID != "" {
				out.Files, _ = fetchQBTorrentFilesAndContentPath(ctx, client, baseURL, origin, out.ExternalID, out.SavePath)
			}
		}
	}

	if dc.InitialState == "forceStart" && out.ExternalID != "" {
		fsForm := url.Values{}
		fsForm.Set("hashes", out.ExternalID)
		fsForm.Set("value", "true")
		if fsReq, rErr := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v2/torrents/setForceStart", strings.NewReader(fsForm.Encode())); rErr == nil {
			fsReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			fsReq.Header.Set("Origin", origin)
			fsReq.Header.Set("Referer", baseURL+"/")
			if fsResp, dErr := client.Do(fsReq); dErr == nil {
				_ = fsResp.Body.Close()
			}
		}
	}
	if dc.RecentPriority == "first" && out.ExternalID != "" {
		pForm := url.Values{}
		pForm.Set("hashes", out.ExternalID)
		if pReq, rErr := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v2/torrents/topPrio", strings.NewReader(pForm.Encode())); rErr == nil {
			pReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			pReq.Header.Set("Origin", origin)
			pReq.Header.Set("Referer", baseURL+"/")
			if pResp, dErr := client.Do(pReq); dErr == nil {
				_ = pResp.Body.Close()
			}
		}
	}

	return out, nil
}

func fetchQBTorrentRows(ctx context.Context, client *http.Client, baseURL, origin, optionalHash string) ([]qbTorrentInfoRow, error) {
	endpoint := baseURL + "/api/v2/torrents/info"
	if optionalHash != "" {
		endpoint += "?hashes=" + url.QueryEscape(optionalHash)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", baseURL+"/")
	req.Header.Set("User-Agent", "Jumai/2.5 (qBittorrent RPC)")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	body := readBoundedString(resp.Body, 4<<20)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent torrents/info HTTP %d", resp.StatusCode)
	}
	var rows []qbTorrentInfoRow
	if err := json.Unmarshal([]byte(body), &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func deriveContentPathFromRelativeFiles(savePath string, relFiles []string) string {
	if savePath == "" || len(relFiles) == 0 {
		return ""
	}
	if len(relFiles) == 1 {
		return filepath.Join(savePath, relFiles[0])
	}
	commonTop := ""
	allUnderCommon := true
	var videoRels []string
	for _, rf := range relFiles {
		norm := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(rf), "\\", "/"), "/")
		if norm == "" {
			continue
		}
		if IsMediaVideoFile(norm) && !reSkipSampleFile.MatchString(strings.TrimSuffix(filepath.Base(norm), filepath.Ext(norm))) {
			videoRels = append(videoRels, norm)
		}
		parts := strings.Split(norm, "/")
		if len(parts) < 2 || parts[0] == "" {
			allUnderCommon = false
			continue
		}
		if commonTop == "" {
			commonTop = parts[0]
		} else if commonTop != parts[0] {
			allUnderCommon = false
		}
	}
	if allUnderCommon && commonTop != "" {
		return filepath.Join(savePath, commonTop)
	}
	if len(videoRels) == 1 {
		return filepath.Join(savePath, videoRels[0])
	}
	return ""
}

func fetchQBTorrentFilesAndContentPath(ctx context.Context, client *http.Client, baseURL, origin, hash, savePath string) ([]string, string) {
	if hash == "" {
		return nil, ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v2/torrents/files?hash="+url.QueryEscape(hash), nil)
	if err != nil {
		return nil, ""
	}
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", baseURL+"/")
	resp, err := client.Do(req)
	if err != nil {
		return nil, ""
	}
	body := readBoundedString(resp.Body, 512*1024)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ""
	}
	var files []struct {
		Name     string  `json:"name"`
		Size     int64   `json:"size"`
		Priority int     `json:"priority"`
		Progress float64 `json:"progress"`
	}
	if json.Unmarshal([]byte(body), &files) != nil || len(files) == 0 {
		return nil, ""
	}
	relNames := make([]string, 0, len(files))
	for _, f := range files {
		if f.Priority == 0 && len(files) > 1 && f.Progress < 0.999 {
			// Skip unselected files in multi-file torrents (priority 0 = Do not download)
			continue
		}
		cleanName := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(f.Name), "\\", "/"), "/")
		if cleanName != "" {
			relNames = append(relNames, cleanName)
		}
	}
	if len(relNames) == 0 {
		for _, f := range files {
			if cleanName := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(f.Name), "\\", "/"), "/"); cleanName != "" {
				relNames = append(relNames, cleanName)
			}
		}
	}
	return relNames, deriveContentPathFromRelativeFiles(savePath, relNames)
}

func isRowTrackedByQueue(tracked []model.QueueItem, hash, infoHashV1, infoHashV2, name string) bool {
	if len(tracked) == 0 {
		return false
	}
	lName := strings.ToLower(strings.TrimSpace(name))
	for _, q := range tracked {
		wantExt := strings.ToLower(strings.TrimSpace(q.ExternalID))
		wantHash := NormalizeInfoHash(q.InfoHash)
		if wantHash == "" && q.MagnetURL != "" {
			wantHash = NormalizeInfoHash(q.MagnetURL)
		}
		if wantExt != "" && (wantExt == hash || wantExt == infoHashV1 || (infoHashV2 != "" && strings.HasPrefix(infoHashV2, wantExt))) {
			return true
		}
		if wantHash != "" && (wantHash == hash || wantHash == infoHashV1 || (infoHashV2 != "" && strings.HasPrefix(infoHashV2, wantHash))) {
			return true
		}
		if lName != "" {
			qt := strings.ToLower(strings.TrimSpace(q.ReleaseTitle))
			ct := strings.ToLower(strings.TrimSpace(q.ClientTaskName))
			if lName == qt || lName == ct || strings.TrimSuffix(lName, filepath.Ext(lName)) == strings.TrimSuffix(qt, filepath.Ext(qt)) {
				return true
			}
		}
	}
	return false
}

func queryQBittorrent(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string, tracked []model.QueueItem) ([]LiveDownloadTask, error) {
	baseURL, err := qbAuthenticate(ctx, client, dc, origin, addr)
	if err != nil {
		return nil, err
	}
	rows, err := fetchQBTorrentRows(ctx, client, baseURL, origin, "")
	if err != nil {
		return nil, err
	}

	out := make([]LiveDownloadTask, 0, len(rows))
	for _, r := range rows {
		hash := strings.ToLower(strings.TrimSpace(r.Hash))
		infoHash := strings.ToLower(strings.TrimSpace(r.InfohashV1))
		infoHashV2 := strings.ToLower(strings.TrimSpace(r.InfohashV2))
		if infoHash == "" {
			infoHash = hash
		}
		prog := math.Min(100, math.Max(0, math.Round(r.Progress*1000)/10))
		status := mapQBState(r.State, r.Progress)
		sz := r.TotalSize
		if sz <= 0 {
			sz = r.Size
		}
		contentPath := strings.TrimSpace(r.ContentPath)
		if contentPath == "" && strings.TrimSpace(r.RootPath) != "" {
			contentPath = strings.TrimSpace(r.RootPath)
		}
		var relFiles []string
		needFiles := (status == "completed" || contentPath == "" || sameCleanSlashPath(contentPath, r.SavePath)) &&
			isRowTrackedByQueue(tracked, hash, infoHash, infoHashV2, r.Name)
		if needFiles {
			fetchedFiles, derivedCP := fetchQBTorrentFilesAndContentPath(ctx, client, baseURL, origin, hash, r.SavePath)
			relFiles = fetchedFiles
			if (contentPath == "" || sameCleanSlashPath(contentPath, r.SavePath)) && derivedCP != "" {
				contentPath = derivedCP
			}
		}
		if (contentPath == "" || sameCleanSlashPath(contentPath, r.SavePath)) && r.SavePath != "" && r.Name != "" {
			contentPath = filepath.Join(r.SavePath, r.Name)
		}
		var errMsg string
		if status == "failed" {
			if strings.EqualFold(r.State, "missingFiles") {
				errMsg = "qBittorrent 报告本地数据文件丢失 (missingFiles)"
			} else {
				errMsg = fmt.Sprintf("qBittorrent 任务异常 (%s)", r.State)
			}
		}
		out = append(out, LiveDownloadTask{
			ExternalID:   hash,
			InfoHash:     infoHash,
			InfoHashV2:   infoHashV2,
			Name:         r.Name,
			Status:       status,
			ClientState:  r.State,
			Progress:     prog,
			SpeedMBps:    bytesPerSecToMBps(r.Dlspeed),
			EtaMinutes:   secondsToEtaMinutes(r.Eta, prog),
			TotalBytes:   sz,
			SavePath:     r.SavePath,
			ContentPath:  contentPath,
			Files:        relFiles,
			ErrorMessage: errMsg,
		})
	}
	return out, nil
}

func setPausedQBittorrent(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, hash string, paused bool) error {
	baseURL, err := qbAuthenticate(ctx, client, dc, origin, addr)
	if err != nil {
		return err
	}
	primaryAction := "resume"
	fallbackV5Action := "start"
	if paused {
		primaryAction = "pause"
		fallbackV5Action = "stop"
	}

	postAction := func(act string) (int, error) {
		form := url.Values{}
		form.Set("hashes", strings.ToLower(hash))
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v2/torrents/"+act, strings.NewReader(form.Encode()))
		if reqErr != nil {
			return 0, reqErr
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
		req.Header.Set("Referer", baseURL+"/")
		resp, doErr := client.Do(req)
		if doErr != nil {
			return 0, doErr
		}
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	}

	code, err := postAction(primaryAction)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
	}
	if code == http.StatusNotFound {
		code, err = postAction(fallbackV5Action)
		if err != nil {
			return fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
		}
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("%w: qBittorrent 切换任务状态失败 (HTTP %d)", ErrValidation, code)
	}
	return nil
}

func removeQBittorrent(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, hash string, deleteFiles bool) error {
	baseURL, err := qbAuthenticate(ctx, client, dc, origin, addr)
	if err != nil {
		return err
	}
	form := url.Values{}
	form.Set("hashes", strings.ToLower(hash))
	if deleteFiles {
		form.Set("deleteFiles", "true")
	} else {
		form.Set("deleteFiles", "false")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v2/torrents/delete", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", baseURL+"/")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%w: qBittorrent 移除任务返回 HTTP %d", ErrValidation, resp.StatusCode)
	}
	return nil
}

// ============================================================================
// 2. Transmission JSON-RPC
// ============================================================================

func transmissionRPC(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, method string, args map[string]any) ([]byte, error) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/transmission/rpc"
	}
	endpoint := origin + rpcPath
	reqBody, _ := json.Marshal(map[string]any{
		"method":    method,
		"arguments": args,
	})

	doPost := func(sid string) (*http.Response, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Jumai/2.5 (Transmission RPC)")
		if sid != "" {
			req.Header.Set("X-Transmission-Session-Id", sid)
		}
		if dc.Username != "" || dc.Password != "" {
			req.SetBasicAuth(dc.Username, dc.Password)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, nil, err
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		return resp, b, nil
	}

	resp, raw, err := doPost("")
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
	}
	if resp.StatusCode == http.StatusConflict {
		sid := strings.TrimSpace(resp.Header.Get("X-Transmission-Session-Id"))
		if sid == "" {
			return nil, fmt.Errorf("%w: Transmission RPC 缺少 X-Transmission-Session-Id", ErrValidation)
		}
		resp, raw, err = doPost(sid)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
		}
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("%w: Transmission RPC 认证失败 (HTTP %d)", ErrValidation, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: Transmission RPC 返回 HTTP %d", ErrValidation, resp.StatusCode)
	}
	return raw, nil
}

func submitTransmission(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin, addr string,
	rel model.ReleaseCandidate,
	payload resolvedReleasePayload,
) (SubmittedDownloadTask, error) {
	args := map[string]any{
		"paused": dc.InitialState == "paused",
	}
	if len(payload.TorrentBytes) > 0 {
		args["metainfo"] = base64.StdEncoding.EncodeToString(payload.TorrentBytes)
	} else if payload.MagnetURL != "" {
		args["filename"] = payload.MagnetURL
	} else {
		args["filename"] = payload.DownloadURL
	}
	if dc.SavePath != "" {
		args["download-dir"] = dc.SavePath
	}
	if len(dc.Tags) > 0 {
		args["labels"] = dc.Tags
	}
	if dc.RecentPriority == "first" {
		args["bandwidthPriority"] = 1
	}

	raw, err := transmissionRPC(ctx, client, dc, origin, addr, "torrent-add", args)
	if err != nil {
		return SubmittedDownloadTask{}, err
	}

	var parsed struct {
		Result    string `json:"result"`
		Arguments struct {
			TorrentAdded *struct {
				ID         int    `json:"id"`
				HashString string `json:"hashString"`
				Name       string `json:"name"`
			} `json:"torrent-added"`
			TorrentDuplicate *struct {
				ID         int    `json:"id"`
				HashString string `json:"hashString"`
				Name       string `json:"name"`
			} `json:"torrent-duplicate"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return SubmittedDownloadTask{}, fmt.Errorf("%w: 解析 Transmission 响应失败: %v", ErrValidation, err)
	}
	if parsed.Result != "success" {
		return SubmittedDownloadTask{}, fmt.Errorf("%w: Transmission 拒绝添加种子：%s", ErrValidation, parsed.Result)
	}

	hash := NormalizeInfoHash(payload.InfoHash)
	name := rel.Title
	if parsed.Arguments.TorrentAdded != nil {
		hash = strings.ToLower(strings.TrimSpace(parsed.Arguments.TorrentAdded.HashString))
		if parsed.Arguments.TorrentAdded.Name != "" {
			name = parsed.Arguments.TorrentAdded.Name
		}
	} else if parsed.Arguments.TorrentDuplicate != nil {
		hash = strings.ToLower(strings.TrimSpace(parsed.Arguments.TorrentDuplicate.HashString))
		if parsed.Arguments.TorrentDuplicate.Name != "" {
			name = parsed.Arguments.TorrentDuplicate.Name
		}
	}

	if hash != "" {
		if dc.SeedRatioLimit > 0 {
			_, _ = transmissionRPC(ctx, client, dc, origin, addr, "torrent-set", map[string]any{
				"ids":            []string{hash},
				"seedRatioLimit": dc.SeedRatioLimit,
				"seedRatioMode":  1,
			})
		}
		if dc.RecentPriority == "first" {
			_, _ = transmissionRPC(ctx, client, dc, origin, addr, "queue-move-top", map[string]any{
				"ids": []string{hash},
			})
		}
	}

	return SubmittedDownloadTask{
		ExternalID: hash,
		InfoHash:   hash,
		Name:       name,
		SavePath:   dc.SavePath,
	}, nil
}

func queryTransmission(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string) ([]LiveDownloadTask, error) {
	raw, err := transmissionRPC(ctx, client, dc, origin, addr, "torrent-get", map[string]any{
		"fields": []string{
			"id", "hashString", "name", "status", "percentDone",
			"rateDownload", "eta", "totalSize", "downloadDir",
			"error", "errorString", "files", "isFinished",
		},
	})
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Result    string `json:"result"`
		Arguments struct {
			Torrents []struct {
				ID           int     `json:"id"`
				HashString   string  `json:"hashString"`
				Name         string  `json:"name"`
				Status       int     `json:"status"`
				PercentDone  float64 `json:"percentDone"`
				RateDownload int64   `json:"rateDownload"`
				Eta          int64   `json:"eta"`
				TotalSize    int64   `json:"totalSize"`
				DownloadDir  string  `json:"downloadDir"`
				Error        int     `json:"error"`
				ErrorString  string  `json:"errorString"`
				IsFinished   bool    `json:"isFinished"`
				Files        []struct {
					Name   string `json:"name"`
					Length int64  `json:"length"`
				} `json:"files"`
			} `json:"torrents"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Result != "success" {
		return nil, fmt.Errorf("Transmission torrent-get 响应异常")
	}

	out := make([]LiveDownloadTask, 0, len(parsed.Arguments.Torrents))
	for _, t := range parsed.Arguments.Torrents {
		hash := strings.ToLower(strings.TrimSpace(t.HashString))
		prog := math.Min(100, math.Max(0, math.Round(t.PercentDone*1000)/10))
		status := "downloading"
		stateLabel := fmt.Sprintf("tr-%d", t.Status)
		switch {
		case t.Error >= 2 && strings.TrimSpace(t.ErrorString) != "":
			status = "failed"
		case t.PercentDone >= 0.9999 || t.Status == 5 || t.Status == 6 || t.IsFinished:
			status = "completed"
			prog = 100
		case t.Status == 0:
			status = "paused"
		case t.Status == 1 || t.Status == 2 || t.Status == 3:
			status = "queued"
		default:
			status = "downloading"
		}

		relFiles := make([]string, 0, len(t.Files))
		for _, f := range t.Files {
			if cleanF := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(f.Name), "\\", "/"), "/"); cleanF != "" {
				relFiles = append(relFiles, cleanF)
			}
		}
		contentPath := deriveContentPathFromRelativeFiles(t.DownloadDir, relFiles)
		if contentPath == "" && t.DownloadDir != "" && t.Name != "" {
			contentPath = filepath.Join(t.DownloadDir, t.Name)
		}

		out = append(out, LiveDownloadTask{
			ExternalID:   hash,
			InfoHash:     hash,
			Name:         t.Name,
			Status:       status,
			ClientState:  stateLabel,
			Progress:     prog,
			SpeedMBps:    bytesPerSecToMBps(t.RateDownload),
			EtaMinutes:   secondsToEtaMinutes(t.Eta, prog),
			TotalBytes:   t.TotalSize,
			SavePath:     t.DownloadDir,
			ContentPath:  contentPath,
			Files:        relFiles,
			ErrorMessage: strings.TrimSpace(t.ErrorString),
		})
	}
	return out, nil
}

func setPausedTransmission(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, hash string, paused bool) error {
	method := "torrent-start"
	if paused {
		method = "torrent-stop"
	}
	raw, err := transmissionRPC(ctx, client, dc, origin, addr, method, map[string]any{
		"ids": []string{strings.ToLower(hash)},
	})
	if err != nil {
		return err
	}
	var parsed struct {
		Result string `json:"result"`
	}
	if json.Unmarshal(raw, &parsed) == nil && parsed.Result != "" && parsed.Result != "success" {
		return fmt.Errorf("%w: Transmission %s 失败: %s", ErrValidation, method, parsed.Result)
	}
	return nil
}

func removeTransmission(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, hash string, deleteFiles bool) error {
	_, err := transmissionRPC(ctx, client, dc, origin, addr, "torrent-remove", map[string]any{
		"ids":               []string{strings.ToLower(hash)},
		"delete-local-data": deleteFiles,
	})
	return err
}

// ============================================================================
// 3. Aria2 JSON-RPC 2.0
// ============================================================================

func aria2RPC(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, method string, userParams []any) (json.RawMessage, error) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/jsonrpc"
	}
	endpoint := origin + rpcPath

	params := make([]any, 0, len(userParams)+1)
	if dc.APIKey != "" {
		sec := strings.TrimPrefix(dc.APIKey, "token:")
		params = append(params, "token:"+sec)
	}
	params = append(params, userParams...)

	reqBytes, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      "jumai-rpc",
		"method":  method,
		"params":  params,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if dc.Username != "" || dc.Password != "" {
		req.SetBasicAuth(dc.Username, dc.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()

	var rpcResp struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &rpcResp); err != nil {
		return nil, fmt.Errorf("%w: Aria2 JSON-RPC 响应无效 (HTTP %d)", ErrValidation, resp.StatusCode)
	}
	if rpcResp.Error != nil {
		return nil, fmt.Errorf("%w: Aria2 错误: %s (code %d)", ErrValidation, rpcResp.Error.Message, rpcResp.Error.Code)
	}
	return rpcResp.Result, nil
}

func submitAria2(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin, addr string,
	rel model.ReleaseCandidate,
	payload resolvedReleasePayload,
) (SubmittedDownloadTask, error) {
	opts := map[string]any{}
	if dc.SavePath != "" {
		opts["dir"] = dc.SavePath
	}
	if dc.InitialState == "paused" {
		opts["pause"] = "true"
	}
	if dc.SeedRatioLimit > 0 {
		opts["seed-ratio"] = fmt.Sprintf("%.2f", dc.SeedRatioLimit)
	}
	if dc.SeedTimeLimitMinutes > 0 {
		opts["seed-time"] = strconv.Itoa(dc.SeedTimeLimitMinutes)
	}
	if dc.DontSaveTorrent {
		opts["bt-save-metadata"] = "false"
		opts["rpc-save-upload-metadata"] = "false"
	}

	var (
		res json.RawMessage
		err error
	)
	if len(payload.TorrentBytes) > 0 {
		b64 := base64.StdEncoding.EncodeToString(payload.TorrentBytes)
		res, err = aria2RPC(ctx, client, dc, origin, addr, "aria2.addTorrent", []any{b64, []string{}, opts})
	} else {
		uri := payload.MagnetURL
		if uri == "" {
			uri = payload.DownloadURL
		}
		if dc.DontSaveTorrent && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(uri)), "magnet:") {
			opts["follow-torrent"] = "mem"
		}
		res, err = aria2RPC(ctx, client, dc, origin, addr, "aria2.addUri", []any{[]string{uri}, opts})
	}
	if err != nil {
		return SubmittedDownloadTask{}, err
	}

	var gid string
	if err := json.Unmarshal(res, &gid); err != nil || strings.TrimSpace(gid) == "" {
		return SubmittedDownloadTask{}, fmt.Errorf("%w: Aria2 未返回有效的任务 GID", ErrValidation)
	}
	cleanGID := strings.TrimSpace(gid)
	if dc.RecentPriority == "first" && cleanGID != "" {
		_, _ = aria2RPC(ctx, client, dc, origin, addr, "aria2.changePosition", []any{cleanGID, 0, "POS_SET"})
	}

	return SubmittedDownloadTask{
		ExternalID: cleanGID,
		InfoHash:   payload.InfoHash,
		Name:       rel.Title,
		SavePath:   dc.SavePath,
	}, nil
}

type aria2StatusObj struct {
	GID             string   `json:"gid"`
	Status          string   `json:"status"` // active, waiting, paused, error, complete, removed
	TotalLength     string   `json:"totalLength"`
	CompletedLength string   `json:"completedLength"`
	DownloadSpeed   string   `json:"downloadSpeed"`
	InfoHash        string   `json:"infoHash"`
	Dir             string   `json:"dir"`
	ErrorCode       string   `json:"errorCode"`
	ErrorMessage    string   `json:"errorMessage"`
	FollowedBy      []string `json:"followedBy"`
	Bittorrent      *struct {
		Info *struct {
			Name string `json:"name"`
		} `json:"info"`
	} `json:"bittorrent"`
	Files []struct {
		Path   string `json:"path"`
		Length string `json:"length"`
	} `json:"files"`
}

func convertAria2Row(r aria2StatusObj) LiveDownloadTask {
	total, _ := strconv.ParseInt(r.TotalLength, 10, 64)
	done, _ := strconv.ParseInt(r.CompletedLength, 10, 64)
	spd, _ := strconv.ParseInt(r.DownloadSpeed, 10, 64)

	var prog float64
	if total > 0 {
		prog = math.Min(100, math.Max(0, math.Round((float64(done)/float64(total))*1000)/10))
	} else if r.Status == "complete" {
		prog = 100
	}

	var etaSec int64
	if spd > 0 && total > done {
		etaSec = (total - done) / spd
	}

	status := "downloading"
	switch r.Status {
	case "complete":
		status = "completed"
		prog = 100
	case "active":
		// Aria2 keeps BitTorrent tasks in "active" while seeding after 100% download completion
		if total > 0 && done >= total && r.Bittorrent != nil && r.Bittorrent.Info != nil {
			status = "completed"
			prog = 100
		} else {
			status = "downloading"
		}
	case "waiting":
		status = "queued"
	case "paused":
		status = "paused"
	case "error", "removed":
		status = "failed"
	}

	name := ""
	if r.Bittorrent != nil && r.Bittorrent.Info != nil {
		name = r.Bittorrent.Info.Name
	}
	taskFiles := make([]string, 0, len(r.Files))
	for _, f := range r.Files {
		if fp := strings.TrimSpace(f.Path); fp != "" {
			taskFiles = append(taskFiles, fp)
		}
	}
	contentPath := ""
	if len(taskFiles) == 1 {
		contentPath = taskFiles[0]
		if name == "" {
			name = filepath.Base(contentPath)
		}
	} else if len(taskFiles) > 1 && r.Dir != "" {
		if name != "" {
			contentPath = filepath.Join(r.Dir, name)
		}
	} else if r.Dir != "" && name != "" {
		contentPath = filepath.Join(r.Dir, name)
	}

	return LiveDownloadTask{
		ExternalID:   r.GID,
		InfoHash:     strings.ToLower(strings.TrimSpace(r.InfoHash)),
		Name:         name,
		Status:       status,
		ClientState:  r.Status,
		Progress:     prog,
		SpeedMBps:    bytesPerSecToMBps(spd),
		EtaMinutes:   secondsToEtaMinutes(etaSec, prog),
		TotalBytes:   total,
		SavePath:     r.Dir,
		ContentPath:  contentPath,
		Files:        taskFiles,
		ErrorMessage: strings.TrimSpace(r.ErrorMessage),
	}
}

func queryAria2(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string, tracked []model.QueueItem) ([]LiveDownloadTask, error) {
	seenGID := make(map[string]bool)
	out := make([]LiveDownloadTask, 0, len(tracked)+8)

	fetchGID := func(gid string) (aria2StatusObj, bool) {
		res, err := aria2RPC(ctx, client, dc, origin, addr, "aria2.tellStatus", []any{gid})
		if err != nil {
			return aria2StatusObj{}, false
		}
		var obj aria2StatusObj
		if json.Unmarshal(res, &obj) != nil || obj.GID == "" {
			return aria2StatusObj{}, false
		}
		return obj, true
	}

	for _, q := range tracked {
		gid := strings.TrimSpace(q.ExternalID)
		if gid == "" || seenGID[gid] {
			continue
		}
		obj, ok := fetchGID(gid)
		if !ok {
			continue
		}
		// Follow magnet metadata download -> actual torrent download GID
		if len(obj.FollowedBy) > 0 && obj.FollowedBy[0] != "" {
			if child, childOK := fetchGID(obj.FollowedBy[0]); childOK {
				live := convertAria2Row(child)
				live.PreviousExternalID = gid
				out = append(out, live)
				seenGID[child.GID] = true
				seenGID[gid] = true
				continue
			}
		}
		seenGID[obj.GID] = true
		out = append(out, convertAria2Row(obj))
	}

	for _, listMethod := range []struct {
		name string
		args []any
	}{
		{"aria2.tellActive", []any{}},
		{"aria2.tellWaiting", []any{0, 50}},
		{"aria2.tellStopped", []any{0, 50}},
	} {
		if res, err := aria2RPC(ctx, client, dc, origin, addr, listMethod.name, listMethod.args); err == nil {
			var rows []aria2StatusObj
			if json.Unmarshal(res, &rows) == nil {
				for _, r := range rows {
					if r.GID != "" && !seenGID[r.GID] {
						seenGID[r.GID] = true
						out = append(out, convertAria2Row(r))
					}
				}
			}
		}
	}

	return out, nil
}

func setPausedAria2(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, gid string, paused bool) error {
	method := "aria2.unpause"
	if paused {
		method = "aria2.pause"
	}
	_, err := aria2RPC(ctx, client, dc, origin, addr, method, []any{gid})
	return err
}

func removeAria2(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, gid string) error {
	_, _ = aria2RPC(ctx, client, dc, origin, addr, "aria2.forceRemove", []any{gid})
	_, _ = aria2RPC(ctx, client, dc, origin, addr, "aria2.removeDownloadResult", []any{gid})
	return nil
}

// ============================================================================
// 4. Deluge WebUI JSON-RPC
// ============================================================================

func delugeCall(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, method string, params any) (json.RawMessage, error) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/json"
	}
	endpoint := origin + rpcPath
	reqBytes, _ := json.Marshal(map[string]any{
		"method": method,
		"params": params,
		"id":     1,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()

	var parsed struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("%w: Deluge JSON-RPC 响应无效", ErrValidation)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return nil, fmt.Errorf("%w: Deluge RPC 错误: %s", ErrValidation, parsed.Error.Message)
	}
	return parsed.Result, nil
}

func delugeLogin(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string) error {
	res, err := delugeCall(ctx, client, dc, origin, addr, "auth.login", []any{dc.Password})
	if err != nil {
		return err
	}
	var ok bool
	if json.Unmarshal(res, &ok) != nil || !ok {
		return fmt.Errorf("%w: Deluge 登录密码校验失败", ErrValidation)
	}
	return nil
}

func submitDeluge(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin, addr string,
	rel model.ReleaseCandidate,
	payload resolvedReleasePayload,
) (SubmittedDownloadTask, error) {
	if err := delugeLogin(ctx, client, dc, origin, addr); err != nil {
		return SubmittedDownloadTask{}, err
	}
	opts := map[string]any{
		"add_paused": dc.InitialState == "paused",
	}
	if dc.SavePath != "" {
		opts["download_location"] = dc.SavePath
	}
	if dc.SeedRatioLimit > 0 {
		opts["stop_at_ratio"] = true
		opts["stop_ratio"] = dc.SeedRatioLimit
	}

	var (
		res json.RawMessage
		err error
	)
	if len(payload.TorrentBytes) > 0 {
		b64 := base64.StdEncoding.EncodeToString(payload.TorrentBytes)
		res, err = delugeCall(ctx, client, dc, origin, addr, "core.add_torrent_file", []any{rel.Title + ".torrent", b64, opts})
	} else if payload.MagnetURL != "" {
		res, err = delugeCall(ctx, client, dc, origin, addr, "core.add_torrent_magnet", []any{payload.MagnetURL, opts})
	} else {
		res, err = delugeCall(ctx, client, dc, origin, addr, "core.add_torrent_url", []any{payload.DownloadURL, opts})
	}
	if err != nil {
		return SubmittedDownloadTask{}, err
	}
	var hash string
	_ = json.Unmarshal(res, &hash)
	hash = NormalizeInfoHash(hash)
	if hash == "" {
		hash = payload.InfoHash
	}
	if dc.RecentPriority == "first" && hash != "" {
		_, _ = delugeCall(ctx, client, dc, origin, addr, "core.queue_top", []any{[]string{hash}})
	}
	return SubmittedDownloadTask{
		ExternalID: hash,
		InfoHash:   hash,
		Name:       rel.Title,
		SavePath:   dc.SavePath,
	}, nil
}

func queryDeluge(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string) ([]LiveDownloadTask, error) {
	if err := delugeLogin(ctx, client, dc, origin, addr); err != nil {
		return nil, err
	}
	res, err := delugeCall(ctx, client, dc, origin, addr, "core.get_torrents_status", []any{
		map[string]any{},
		[]string{"name", "state", "progress", "download_payload_rate", "eta", "total_size", "save_path", "is_finished", "message", "files"},
	})
	if err != nil {
		return nil, err
	}

	var rows map[string]struct {
		Name       string  `json:"name"`
		State      string  `json:"state"`
		Progress   float64 `json:"progress"`
		DlRate     int64   `json:"download_payload_rate"`
		Eta        int64   `json:"eta"`
		TotalSize  int64   `json:"total_size"`
		SavePath   string  `json:"save_path"`
		IsFinished bool    `json:"is_finished"`
		Message    string  `json:"message"`
		Files      []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := json.Unmarshal(res, &rows); err != nil {
		return nil, err
	}

	out := make([]LiveDownloadTask, 0, len(rows))
	for rawHash, r := range rows {
		hash := strings.ToLower(strings.TrimSpace(rawHash))
		prog := math.Min(100, math.Max(0, math.Round(r.Progress*10)/10))
		status := "downloading"
		switch strings.ToLower(r.State) {
		case "seeding":
			status = "completed"
			prog = 100
		case "paused":
			if r.IsFinished || prog >= 100 {
				status = "completed"
			} else {
				status = "paused"
			}
		case "queued", "checking", "allocating":
			status = "queued"
		case "error":
			status = "failed"
		default:
			if r.IsFinished || prog >= 100 {
				status = "completed"
			}
		}
		relFiles := make([]string, 0, len(r.Files))
		for _, f := range r.Files {
			if cleanF := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(f.Path), "\\", "/"), "/"); cleanF != "" {
				relFiles = append(relFiles, cleanF)
			}
		}
		contentPath := deriveContentPathFromRelativeFiles(r.SavePath, relFiles)
		if contentPath == "" && r.SavePath != "" && r.Name != "" {
			contentPath = filepath.Join(r.SavePath, r.Name)
		}
		var errMsg string
		if status == "failed" {
			errMsg = r.Message
		}
		out = append(out, LiveDownloadTask{
			ExternalID:   hash,
			InfoHash:     hash,
			Name:         r.Name,
			Status:       status,
			ClientState:  r.State,
			Progress:     prog,
			SpeedMBps:    bytesPerSecToMBps(r.DlRate),
			EtaMinutes:   secondsToEtaMinutes(r.Eta, prog),
			TotalBytes:   r.TotalSize,
			SavePath:     r.SavePath,
			ContentPath:  contentPath,
			Files:        relFiles,
			ErrorMessage: errMsg,
		})
	}
	return out, nil
}

func setPausedDeluge(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, hash string, paused bool) error {
	if err := delugeLogin(ctx, client, dc, origin, addr); err != nil {
		return err
	}
	v2Method := "core.resume_torrents"
	v1Method := "core.resume_torrent"
	if paused {
		v2Method = "core.pause_torrents"
		v1Method = "core.pause_torrent"
	}
	if _, err := delugeCall(ctx, client, dc, origin, addr, v2Method, []any{[]string{strings.ToLower(hash)}}); err != nil {
		_, err = delugeCall(ctx, client, dc, origin, addr, v1Method, []any{[]string{strings.ToLower(hash)}})
		return err
	}
	return nil
}

func removeDeluge(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, hash string, deleteFiles bool) error {
	if err := delugeLogin(ctx, client, dc, origin, addr); err != nil {
		return err
	}
	_, err := delugeCall(ctx, client, dc, origin, addr, "core.remove_torrent", []any{strings.ToLower(hash), deleteFiles})
	return err
}

// ============================================================================
// 5. rTorrent XML-RPC
// ============================================================================

func xmlEscapeText(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func rtorrentXMLRPC(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, xmlPayload string) (string, error) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/RPC2"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+rpcPath, strings.NewReader(xmlPayload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "text/xml")
	if dc.Username != "" || dc.Password != "" {
		req.SetBasicAuth(dc.Username, dc.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
	}
	body := readBoundedString(resp.Body, 4<<20)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.Contains(body, "<fault>") {
		return "", fmt.Errorf("%w: rTorrent XML-RPC 请求失败 (HTTP %d)", ErrValidation, resp.StatusCode)
	}
	return body, nil
}

func submitRTorrent(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin, addr string,
	rel model.ReleaseCandidate,
	payload resolvedReleasePayload,
	category string,
) (SubmittedDownloadTask, error) {
	var extraCmds strings.Builder
	if dc.SavePath != "" {
		extraCmds.WriteString(fmt.Sprintf("<param><value><string>d.directory.set=%s</string></value></param>", xmlEscapeText(dc.SavePath)))
	}
	if category != "" {
		extraCmds.WriteString(fmt.Sprintf("<param><value><string>d.custom1.set=%s</string></value></param>", xmlEscapeText(category)))
	}

	var xmlCall string
	if len(payload.TorrentBytes) > 0 {
		method := "load.raw_start"
		if dc.InitialState == "paused" {
			method = "load.raw"
		}
		b64 := base64.StdEncoding.EncodeToString(payload.TorrentBytes)
		xmlCall = fmt.Sprintf(`<?xml version="1.0"?><methodCall><methodName>%s</methodName><params><param><value><string></string></value></param><param><value><base64>%s</base64></value></param>%s</params></methodCall>`, method, b64, extraCmds.String())
	} else {
		method := "load.start"
		if dc.InitialState == "paused" {
			method = "load.normal"
		}
		uri := payload.MagnetURL
		if uri == "" {
			uri = payload.DownloadURL
		}
		xmlCall = fmt.Sprintf(`<?xml version="1.0"?><methodCall><methodName>%s</methodName><params><param><value><string></string></value></param><param><value><string>%s</string></value></param>%s</params></methodCall>`, method, xmlEscapeText(uri), extraCmds.String())
	}

	if _, err := rtorrentXMLRPC(ctx, client, dc, origin, addr, xmlCall); err != nil {
		return SubmittedDownloadTask{}, err
	}
	hash := strings.ToLower(payload.InfoHash)
	return SubmittedDownloadTask{
		ExternalID: hash,
		InfoHash:   hash,
		Name:       rel.Title,
		SavePath:   dc.SavePath,
	}, nil
}

func queryRTorrent(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string) ([]LiveDownloadTask, error) {
	xmlCall := `<?xml version="1.0"?><methodCall><methodName>d.multicall2</methodName><params>` +
		`<param><value><string></string></value></param>` +
		`<param><value><string>main</string></value></param>` +
		`<param><value><string>d.hash=</string></value></param>` +
		`<param><value><string>d.name=</string></value></param>` +
		`<param><value><string>d.size_bytes=</string></value></param>` +
		`<param><value><string>d.completed_bytes=</string></value></param>` +
		`<param><value><string>d.down.rate=</string></value></param>` +
		`<param><value><string>d.state=</string></value></param>` +
		`<param><value><string>d.complete=</string></value></param>` +
		`<param><value><string>d.base_path=</string></value></param>` +
		`<param><value><string>d.message=</string></value></param>` +
		`</params></methodCall>`

	body, err := rtorrentXMLRPC(ctx, client, dc, origin, addr, xmlCall)
	if err != nil {
		return nil, err
	}

	type xmlVal struct {
		Str string `xml:"string"`
		I8  string `xml:"i8"`
		I4  string `xml:"i4"`
		Int string `xml:"int"`
	}
	valText := func(v xmlVal) string {
		for _, s := range []string{v.Str, v.I8, v.I4, v.Int} {
			if s != "" {
				return strings.TrimSpace(s)
			}
		}
		return ""
	}
	var resp struct {
		Rows []struct {
			Values []xmlVal `xml:"array>data>value"`
		} `xml:"params>param>value>array>data>value"`
	}
	if err := xml.Unmarshal([]byte(body), &resp); err != nil {
		return nil, err
	}

	out := make([]LiveDownloadTask, 0, len(resp.Rows))
	for _, row := range resp.Rows {
		if len(row.Values) < 8 {
			continue
		}
		hash := strings.ToLower(valText(row.Values[0]))
		name := valText(row.Values[1])
		total, _ := strconv.ParseInt(valText(row.Values[2]), 10, 64)
		done, _ := strconv.ParseInt(valText(row.Values[3]), 10, 64)
		rate, _ := strconv.ParseInt(valText(row.Values[4]), 10, 64)
		stateFlag := valText(row.Values[5])
		completeFlag := valText(row.Values[6])
		basePath := valText(row.Values[7])
		msg := ""
		if len(row.Values) >= 9 {
			msg = valText(row.Values[8])
		}

		var prog float64
		if total > 0 {
			prog = math.Min(100, math.Round((float64(done)/float64(total))*1000)/10)
		}
		var etaSec int64
		if rate > 0 && total > done {
			etaSec = (total - done) / rate
		}
		status := "downloading"
		if completeFlag == "1" || (total > 0 && done >= total) {
			status = "completed"
			prog = 100
		} else if stateFlag == "0" {
			status = "paused"
		}
		out = append(out, LiveDownloadTask{
			ExternalID:   hash,
			InfoHash:     hash,
			Name:         name,
			Status:       status,
			ClientState:  "rtorrent",
			Progress:     prog,
			SpeedMBps:    bytesPerSecToMBps(rate),
			EtaMinutes:   secondsToEtaMinutes(etaSec, prog),
			TotalBytes:   total,
			ContentPath:  basePath,
			ErrorMessage: msg,
		})
	}
	return out, nil
}

func setPausedRTorrent(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, hash string, paused bool) error {
	method := "d.resume"
	if paused {
		method = "d.pause"
	}
	xmlCall := fmt.Sprintf(`<?xml version="1.0"?><methodCall><methodName>%s</methodName><params><param><value><string>%s</string></value></param></params></methodCall>`, method, strings.ToUpper(hash))
	_, err := rtorrentXMLRPC(ctx, client, dc, origin, addr, xmlCall)
	return err
}

func removeRTorrent(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, hash string) error {
	xmlCall := fmt.Sprintf(`<?xml version="1.0"?><methodCall><methodName>d.erase</methodName><params><param><value><string>%s</string></value></param></params></methodCall>`, strings.ToUpper(hash))
	_, err := rtorrentXMLRPC(ctx, client, dc, origin, addr, xmlCall)
	return err
}

// ============================================================================
// 6. SABnzbd JSON API
// ============================================================================

func sabBaseAPI(dc model.DownloadClient, origin string) string {
	basePath := strings.TrimSuffix(strings.TrimRight(dc.URLBase, "/"), "/api")
	return origin + basePath + "/api"
}

func submitSABnzbd(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin, addr string,
	rel model.ReleaseCandidate,
	payload resolvedReleasePayload,
	category string,
) (SubmittedDownloadTask, error) {
	endpoint := sabBaseAPI(dc, origin)
	q := url.Values{}
	q.Set("output", "json")
	q.Set("apikey", dc.APIKey)
	if category != "" {
		q.Set("cat", category)
	}
	if dc.InitialState == "paused" {
		q.Set("priority", "-2")
	} else if dc.RecentPriority == "first" {
		q.Set("priority", "1")
	}

	var req *http.Request
	var err error
	if len(payload.NZBBytes) > 0 {
		q.Set("mode", "addfile")
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, pErr := mw.CreateFormFile("name", rel.Title+".nzb")
		if pErr != nil {
			return SubmittedDownloadTask{}, pErr
		}
		_, _ = part.Write(payload.NZBBytes)
		_ = mw.Close()
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"?"+q.Encode(), &buf)
		if err == nil {
			req.Header.Set("Content-Type", mw.FormDataContentType())
		}
	} else {
		q.Set("mode", "addurl")
		q.Set("name", payload.DownloadURL)
		q.Set("nzbname", rel.Title)
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+q.Encode(), nil)
	}
	if err != nil {
		return SubmittedDownloadTask{}, err
	}
	if dc.Username != "" || dc.Password != "" {
		req.SetBasicAuth(dc.Username, dc.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return SubmittedDownloadTask{}, fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
	}
	body := readBoundedString(resp.Body, 32*1024)
	_ = resp.Body.Close()

	var parsed struct {
		Status bool     `json:"status"`
		Error  string   `json:"error"`
		NzoIDs []string `json:"nzo_ids"`
	}
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		return SubmittedDownloadTask{}, fmt.Errorf("%w: SABnzbd 返回了非预期响应", ErrValidation)
	}
	if !parsed.Status || len(parsed.NzoIDs) == 0 {
		msg := parsed.Error
		if msg == "" {
			msg = "未返回 nzo_id"
		}
		return SubmittedDownloadTask{}, fmt.Errorf("%w: SABnzbd 添加任务失败: %s", ErrValidation, msg)
	}
	return SubmittedDownloadTask{
		ExternalID: parsed.NzoIDs[0],
		Name:       rel.Title,
	}, nil
}

func parseSABTimeleftMinutes(raw string) int {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 3 {
		return 0
	}
	h, _ := strconv.Atoi(parts[0])
	m, _ := strconv.Atoi(parts[1])
	s, _ := strconv.Atoi(parts[2])
	totalSec := h*3600 + m*60 + s
	if totalSec <= 0 {
		return 0
	}
	return int(math.Ceil(float64(totalSec) / 60.0))
}

func querySABnzbd(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string) ([]LiveDownloadTask, error) {
	endpoint := sabBaseAPI(dc, origin)
	callMode := func(mode string) ([]byte, error) {
		q := url.Values{}
		q.Set("mode", mode)
		q.Set("limit", "60")
		q.Set("output", "json")
		q.Set("apikey", dc.APIKey)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		if dc.Username != "" || dc.Password != "" {
			req.SetBasicAuth(dc.Username, dc.Password)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		_ = resp.Body.Close()
		return b, nil
	}

	out := make([]LiveDownloadTask, 0, 16)
	if qRaw, err := callMode("queue"); err == nil {
		var qParsed struct {
			Queue struct {
				Kbpersec string `json:"kbpersec"`
				Slots    []struct {
					NzoID      string `json:"nzo_id"`
					Filename   string `json:"filename"`
					Status     string `json:"status"`
					Percentage string `json:"percentage"`
					MB         string `json:"mb"`
					Timeleft   string `json:"timeleft"`
				} `json:"slots"`
			} `json:"queue"`
		}
		if json.Unmarshal(qRaw, &qParsed) == nil {
			kbps, _ := strconv.ParseFloat(qParsed.Queue.Kbpersec, 64)
			speedMB := math.Round((kbps/1024.0)*100) / 100
			for _, s := range qParsed.Queue.Slots {
				pct, _ := strconv.ParseFloat(s.Percentage, 64)
				mb, _ := strconv.ParseFloat(s.MB, 64)
				st := "downloading"
				switch strings.ToLower(s.Status) {
				case "paused":
					st = "paused"
				case "queued", "fetching", "grabbing":
					st = "queued"
				}
				slotSpeed := speedMB
				if st != "downloading" {
					slotSpeed = 0
				}
				out = append(out, LiveDownloadTask{
					ExternalID:  s.NzoID,
					Name:        s.Filename,
					Status:      st,
					ClientState: s.Status,
					Progress:    math.Min(100, math.Max(0, pct)),
					SpeedMBps:   slotSpeed,
					EtaMinutes:  parseSABTimeleftMinutes(s.Timeleft),
					TotalBytes:  int64(mb * 1024 * 1024),
				})
			}
		}
	}

	if hRaw, err := callMode("history"); err == nil {
		var hParsed struct {
			History struct {
				Slots []struct {
					NzoID       string `json:"nzo_id"`
					Name        string `json:"name"`
					Status      string `json:"status"`
					Bytes       int64  `json:"bytes"`
					Storage     string `json:"storage"`
					FailMessage string `json:"fail_message"`
				} `json:"slots"`
			} `json:"history"`
		}
		if json.Unmarshal(hRaw, &hParsed) == nil {
			for _, s := range hParsed.History.Slots {
				lower := strings.ToLower(s.Status)
				st := "downloading"
				prog := 99.0
				switch lower {
				case "completed":
					st = "completed"
					prog = 100
				case "failed":
					st = "failed"
				default:
					// Extracting / Repairing / Verifying
					st = "downloading"
				}
				out = append(out, LiveDownloadTask{
					ExternalID:   s.NzoID,
					Name:         s.Name,
					Status:       st,
					ClientState:  s.Status,
					Progress:     prog,
					TotalBytes:   s.Bytes,
					ContentPath:  strings.TrimSpace(s.Storage),
					ErrorMessage: strings.TrimSpace(s.FailMessage),
				})
			}
		}
	}
	return out, nil
}

func setPausedSABnzbd(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, nzoID string, paused bool) error {
	q := url.Values{}
	q.Set("mode", "queue")
	if paused {
		q.Set("name", "pause")
	} else {
		q.Set("name", "resume")
	}
	q.Set("value", nzoID)
	q.Set("output", "json")
	q.Set("apikey", dc.APIKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sabBaseAPI(dc, origin)+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	if dc.Username != "" || dc.Password != "" {
		req.SetBasicAuth(dc.Username, dc.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
	}
	_ = resp.Body.Close()
	return nil
}

func removeSABnzbd(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, nzoID string, deleteFiles bool) error {
	for _, mode := range []string{"queue", "history"} {
		q := url.Values{}
		q.Set("mode", mode)
		q.Set("name", "delete")
		q.Set("value", nzoID)
		if deleteFiles {
			q.Set("del_files", "1")
		}
		q.Set("output", "json")
		q.Set("apikey", dc.APIKey)
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, sabBaseAPI(dc, origin)+"?"+q.Encode(), nil); err == nil {
			if dc.Username != "" || dc.Password != "" {
				req.SetBasicAuth(dc.Username, dc.Password)
			}
			if resp, dErr := client.Do(req); dErr == nil {
				_ = resp.Body.Close()
			}
		}
	}
	return nil
}

// ============================================================================
// 7. NZBGet JSON-RPC
// ============================================================================

func nzbgetRPC(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, method string, params []any) (json.RawMessage, error) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/jsonrpc"
	}
	reqBytes, _ := json.Marshal(map[string]any{
		"version": "1.1",
		"method":  method,
		"params":  params,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+rpcPath, bytes.NewReader(reqBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if dc.Username != "" || dc.Password != "" {
		req.SetBasicAuth(dc.Username, dc.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrValidation, humanizeDownloadClientNetError(dc, addr, err))
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	_ = resp.Body.Close()

	var parsed struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("%w: NZBGet JSON-RPC 响应无效", ErrValidation)
	}
	if parsed.Error != nil {
		return nil, fmt.Errorf("%w: NZBGet 错误: %s", ErrValidation, parsed.Error.Message)
	}
	return parsed.Result, nil
}

func submitNZBGet(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin, addr string,
	rel model.ReleaseCandidate,
	payload resolvedReleasePayload,
	category string,
) (SubmittedDownloadTask, error) {
	content := payload.DownloadURL
	if len(payload.NZBBytes) > 0 {
		content = base64.StdEncoding.EncodeToString(payload.NZBBytes)
	}
	addPaused := dc.InitialState == "paused"
	prio := 0
	if dc.RecentPriority == "first" {
		prio = 50
	}
	res, err := nzbgetRPC(ctx, client, dc, origin, addr, "append", []any{
		rel.Title + ".nzb",
		content,
		category,
		prio,
		false,
		addPaused,
		"",
		0,
		"SCORE",
		[]any{},
	})
	if err != nil {
		return SubmittedDownloadTask{}, err
	}
	var nzbID int
	if err := json.Unmarshal(res, &nzbID); err != nil || nzbID <= 0 {
		return SubmittedDownloadTask{}, fmt.Errorf("%w: NZBGet 添加任务失败", ErrValidation)
	}
	return SubmittedDownloadTask{
		ExternalID: strconv.Itoa(nzbID),
		Name:       rel.Title,
	}, nil
}

func queryNZBGet(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string) ([]LiveDownloadTask, error) {
	var downloadRate int64
	if stRaw, err := nzbgetRPC(ctx, client, dc, origin, addr, "status", []any{}); err == nil {
		var st struct {
			DownloadRate int64 `json:"DownloadRate"`
		}
		if json.Unmarshal(stRaw, &st) == nil {
			downloadRate = st.DownloadRate
		}
	}

	out := make([]LiveDownloadTask, 0, 16)
	if grpRaw, err := nzbgetRPC(ctx, client, dc, origin, addr, "listgroups", []any{0}); err == nil {
		var groups []struct {
			NZBID          int    `json:"NZBID"`
			NZBName        string `json:"NZBName"`
			Status         string `json:"Status"`
			FileSizeMB     int64  `json:"FileSizeMB"`
			RemainingSizeMB int64 `json:"RemainingSizeMB"`
			DestDir        string `json:"DestDir"`
		}
		if json.Unmarshal(grpRaw, &groups) == nil {
			for _, g := range groups {
				var prog float64
				if g.FileSizeMB > 0 {
					doneMB := g.FileSizeMB - g.RemainingSizeMB
					if doneMB < 0 {
						doneMB = 0
					}
					prog = math.Min(100, math.Round((float64(doneMB)/float64(g.FileSizeMB))*1000)/10)
				}
				st := "downloading"
				if strings.Contains(strings.ToUpper(g.Status), "PAUSED") {
					st = "paused"
				} else if strings.Contains(strings.ToUpper(g.Status), "QUEUED") {
					st = "queued"
				}
				spd := bytesPerSecToMBps(downloadRate)
				if st != "downloading" {
					spd = 0
				}
				out = append(out, LiveDownloadTask{
					ExternalID:  strconv.Itoa(g.NZBID),
					Name:        g.NZBName,
					Status:      st,
					ClientState: g.Status,
					Progress:    prog,
					SpeedMBps:   spd,
					TotalBytes:  g.FileSizeMB * 1024 * 1024,
					ContentPath: g.DestDir,
				})
			}
		}
	}

	if histRaw, err := nzbgetRPC(ctx, client, dc, origin, addr, "history", []any{false}); err == nil {
		var hist []struct {
			NZBID      int    `json:"NZBID"`
			Name       string `json:"Name"`
			Status     string `json:"Status"`
			FileSizeMB int64  `json:"FileSizeMB"`
			FinalDir   string `json:"FinalDir"`
			DestDir    string `json:"DestDir"`
		}
		if json.Unmarshal(histRaw, &hist) == nil {
			for _, h := range hist {
				upper := strings.ToUpper(h.Status)
				st := "failed"
				var errMsg string
				if strings.HasPrefix(upper, "SUCCESS") {
					st = "completed"
				} else {
					errMsg = "NZBGet 状态: " + h.Status
				}
				dir := strings.TrimSpace(h.FinalDir)
				if dir == "" {
					dir = strings.TrimSpace(h.DestDir)
				}
				out = append(out, LiveDownloadTask{
					ExternalID:   strconv.Itoa(h.NZBID),
					Name:         h.Name,
					Status:       st,
					ClientState:  h.Status,
					Progress:     100,
					TotalBytes:   h.FileSizeMB * 1024 * 1024,
					ContentPath:  dir,
					ErrorMessage: errMsg,
				})
			}
		}
	}
	return out, nil
}

func setPausedNZBGet(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, rawID string, paused bool) error {
	id, err := strconv.Atoi(rawID)
	if err != nil {
		return fmt.Errorf("%w: 无效的 NZBGet 任务 ID", ErrValidation)
	}
	cmd := "GroupResume"
	if paused {
		cmd = "GroupPause"
	}
	_, err = nzbgetRPC(ctx, client, dc, origin, addr, "editqueue", []any{cmd, "", []int{id}})
	return err
}

func removeNZBGet(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr, rawID string) error {
	id, err := strconv.Atoi(rawID)
	if err != nil {
		return nil
	}
	_, _ = nzbgetRPC(ctx, client, dc, origin, addr, "editqueue", []any{"GroupDelete", "", []int{id}})
	_, _ = nzbgetRPC(ctx, client, dc, origin, addr, "editqueue", []any{"HistoryDelete", "", []int{id}})
	return nil
}

// ============================================================================
// Remote-to-Local Path Mapping & Real Completed Video File Hardlink / Move Import
// ============================================================================

// MapDownloadClientPath translates a path reported by a remote/containerized download client into Jumai's local filesystem path.
func MapDownloadClientPath(dc model.DownloadClient, rawPath string) string {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return ""
	}
	normSlashes := strings.ReplaceAll(trimmed, "\\", "/")
	remotePrefix := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(dc.RemotePath), "\\", "/"), "/")
	localPrefix := strings.TrimRight(strings.TrimSpace(dc.LocalPath), "/")

	if remotePrefix != "" && localPrefix != "" {
		if normSlashes == remotePrefix || strings.EqualFold(normSlashes, remotePrefix) {
			return filepath.Clean(localPrefix)
		}
		if len(normSlashes) > len(remotePrefix) &&
			strings.EqualFold(normSlashes[:len(remotePrefix)], remotePrefix) &&
			normSlashes[len(remotePrefix)] == '/' {
			rel := normSlashes[len(remotePrefix):]
			return filepath.Clean(localPrefix + rel)
		}
	}
	return filepath.Clean(normSlashes)
}

func sameCleanSlashPath(a, b string) bool {
	ca := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(a), "\\", "/"), "/")
	cb := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(b), "\\", "/"), "/")
	if ca == "" || cb == "" {
		return false
	}
	return filepath.Clean(ca) == filepath.Clean(cb) || strings.EqualFold(filepath.Clean(ca), filepath.Clean(cb))
}

// DownloadResolveContext carries library isolation boundaries so download resolution can never
// scan library root folders or link an unrelated / already-bound media library episode file.
type DownloadResolveContext struct {
	LibraryRoots            []string
	ProtectedSeriesDirs     []string
	BoundEpisodeFiles       map[string]string
	AllowSharedSaveFallback bool
}

func isPathEqualOrInsideDir(targetPath, dirPath string) bool {
	if targetPath == "" || dirPath == "" || dirPath == "." {
		return false
	}
	ct := filepath.Clean(targetPath)
	cd := filepath.Clean(dirPath)
	if cd == "/" {
		return true
	}
	return ct == cd || strings.HasPrefix(ct, cd+string(os.PathSeparator))
}

func isDirLibraryRootOrAncestor(dirPath string, libraryRoots []string) bool {
	cleanDir := filepath.Clean(strings.TrimSpace(dirPath))
	if cleanDir == "" || cleanDir == "." || cleanDir == "/" {
		return true
	}
	for _, rawRoot := range libraryRoots {
		if strings.TrimSpace(rawRoot) == "" {
			continue
		}
		lr := filepath.Clean(strings.TrimSpace(rawRoot))
		if lr == "" || lr == "." {
			continue
		}
		// Block if cleanDir IS a library root OR is an ancestor of a library root
		if cleanDir == lr || strings.HasPrefix(lr, cleanDir+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func isPathInsideAnyDirList(targetPath string, dirs []string) bool {
	for _, d := range dirs {
		if isPathEqualOrInsideDir(targetPath, d) {
			return true
		}
	}
	return false
}

// expandMappedDownloadPaths generates ordered local candidate paths for a specific file or torrent folder
// reported by a download client, preserving the exact relative filename/subpath from the client's SavePath
// (e.g. handling Docker setups where RemotePath=/downloads -> LocalPath=/media while files reside at /media/downloads/<rel>).
func expandMappedDownloadPaths(
	dc model.DownloadClient,
	rawTargetPath string,
	rawSaveRoot string,
	libraryRoots []string,
) []string {
	trimmed := strings.TrimSpace(rawTargetPath)
	if trimmed == "" {
		return nil
	}
	seen := make(map[string]bool)
	out := make([]string, 0, 6)
	addPath := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if clean == "" || clean == "." || clean == "/" || seen[clean] {
			return
		}
		seen[clean] = true
		out = append(out, clean)
	}

	// 1. Direct RemotePath -> LocalPath mapping
	addPath(MapDownloadClientPath(dc, trimmed))

	// 2. Exact relative-path preservation against SavePath / LocalPath / Docker media root
	normTarget := strings.TrimRight(strings.ReplaceAll(trimmed, "\\", "/"), "/")
	for _, rawBase := range []string{rawSaveRoot, dc.SavePath, dc.RemotePath} {
		normBase := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(rawBase), "\\", "/"), "/")
		if normBase == "" || normBase == "/" {
			continue
		}
		if len(normTarget) <= len(normBase) ||
			!strings.EqualFold(normTarget[:len(normBase)], normBase) ||
			normTarget[len(normBase)] != '/' {
			continue
		}
		relSlash := strings.TrimLeft(normTarget[len(normBase):], "/")
		if relSlash == "" || relSlash == "." {
			continue
		}
		relOS := filepath.FromSlash(relSlash)
		baseFolderName := filepath.Base(filepath.Clean(normBase))
		validBaseFolder := baseFolderName != "" && baseFolderName != "." && baseFolderName != "/"

		if localP := strings.TrimSpace(dc.LocalPath); localP != "" {
			addPath(filepath.Join(localP, relOS))
			if validBaseFolder {
				addPath(filepath.Join(localP, baseFolderName, relOS))
			}
		}
		if dcSave := strings.TrimSpace(dc.SavePath); dcSave != "" {
			mappedSave := MapDownloadClientPath(dc, dcSave)
			if mappedSave != "" {
				addPath(filepath.Join(mappedSave, relOS))
				if validBaseFolder {
					addPath(filepath.Join(mappedSave, baseFolderName, relOS))
				}
			}
		}
		if validBaseFolder {
			for _, lr := range libraryRoots {
				cleanLR := strings.TrimSpace(lr)
				if cleanLR != "" {
					addPath(filepath.Join(cleanLR, baseFolderName, relOS))
				}
			}
		}
	}

	return out
}

func defaultDownloadResolveContext(ser model.Series) DownloadResolveContext {
	var roots []string
	var protected []string
	bound := make(map[string]string)
	if rf := strings.TrimSpace(ser.RootFolder); rf != "" {
		roots = append(roots, filepath.Clean(rf))
	}
	for _, sea := range ser.Seasons {
		for _, otherEp := range sea.Episodes {
			if otherEp.Status == model.EpisodeDownloaded && strings.TrimSpace(otherEp.FilePath) != "" {
				cleanFP := filepath.Clean(strings.TrimSpace(otherEp.FilePath))
				bound[cleanFP] = otherEp.ID
				if len(roots) > 0 && isPathInsideAnyDirList(cleanFP, roots) {
					protected = append(protected, filepath.Dir(cleanFP))
				}
			}
		}
	}
	return DownloadResolveContext{
		LibraryRoots:            roots,
		ProtectedSeriesDirs:     protected,
		BoundEpisodeFiles:       bound,
		AllowSharedSaveFallback: true,
	}
}

// ResolveCompletedVideoFile finds the actual downloaded video file on disk for a completed QueueItem.
func ResolveCompletedVideoFile(
	dc model.DownloadClient,
	item model.QueueItem,
	ser model.Series,
	ep model.Episode,
) (string, error) {
	return ResolveCompletedVideoFileWithContext(dc, item, ser, ep, defaultDownloadResolveContext(ser))
}

// ResolveCompletedVideoFileWithContext locates the physical downloaded video file belonging strictly to item,
// enforcing library-folder isolation and series-title checks so unrelated shows in /media or shared download folders
// can never be mistakenly hardlinked.
func ResolveCompletedVideoFileWithContext(
	dc model.DownloadClient,
	item model.QueueItem,
	ser model.Series,
	ep model.Episode,
	rctx DownloadResolveContext,
) (string, error) {
	isValidDownloadVideoFile := func(cleanPath string) bool {
		info, err := os.Stat(cleanPath)
		if err != nil || info.IsDir() {
			return false
		}
		name := filepath.Base(cleanPath)
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "._") || !IsMediaVideoFile(name) {
			return false
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		if reSkipSampleFile.MatchString(stem) {
			return false
		}
		// Guard against incomplete Aria2 downloads still holding a .aria2 control file
		if _, ariaErr := os.Stat(cleanPath + ".aria2"); ariaErr == nil {
			return false
		}
		// Never steal a physical file already bound to another library episode
		if rctx.BoundEpisodeFiles != nil {
			if ownerID, bound := rctx.BoundEpisodeFiles[cleanPath]; bound && ownerID != "" {
				if ownerID != ep.ID {
					return false
				}
				// Even for the same episode (e.g. quality upgrade), don't re-pick its old archived library file
				if isPathInsideAnyDirList(cleanPath, rctx.ProtectedSeriesDirs) {
					return false
				}
			}
		}
		// Never pick files sitting inside protected media library series/season folders
		if isPathInsideAnyDirList(cleanPath, rctx.ProtectedSeriesDirs) {
			return false
		}
		return true
	}

	matchEpisodeFromTaskVideos := func(videos []string, requireSeriesTitle bool, containerRoot string) (string, bool) {
		if len(videos) == 0 {
			return "", false
		}
		var epMatched []string
		for _, vf := range videos {
			if requireSeriesTitle {
				titleOK := filenameMatchesSeriesTitle(filepath.Base(vf), ser)
				if !titleOK && containerRoot != "" {
					parentDir := filepath.Dir(vf)
					if filepath.Clean(parentDir) != filepath.Clean(containerRoot) {
						titleOK = filenameMatchesSeriesTitle(filepath.Base(parentDir), ser)
					}
				}
				if !titleOK {
					continue
				}
			}
			if sn, en, ok := ParseVideoFilenameEpisode(vf, ser, !requireSeriesTitle); ok && sn == ep.SeasonNumber && en == ep.EpisodeNumber {
				epMatched = append(epMatched, vf)
				continue
			}
			if sn, en, conf := ParseSeasonEpisodeFromPath(vf, ep.SeasonNumber); conf != "unmatched" && sn == ep.SeasonNumber && en == ep.EpisodeNumber {
				epMatched = append(epMatched, vf)
			}
		}
		if len(epMatched) > 0 {
			return pickLargestFile(epMatched), true
		}
		return "", false
	}

	isSingleVideoSafeForEpisode := func(vf string) bool {
		if strings.EqualFold(strings.TrimSpace(ser.MediaType), "movie") {
			return true
		}
		// Reject if the single video explicitly parses to a DIFFERENT season/episode
		if sn, en, conf := ParseSeasonEpisodeFromPath(vf, ep.SeasonNumber); conf == "parsed" {
			if sn != ep.SeasonNumber || en != ep.EpisodeNumber {
				return false
			}
		}
		return true
	}

	baseSaveRaw := strings.TrimSpace(item.SavePath)
	if baseSaveRaw == "" {
		baseSaveRaw = strings.TrimSpace(dc.SavePath)
	}

	var checkedPaths []string
	recordChecked := func(p string) {
		for _, existing := range checkedPaths {
			if existing == p {
				return
			}
		}
		checkedPaths = append(checkedPaths, p)
	}

	// 1. Authoritative Torrent/Task File List from Download Client RPC (qBittorrent / Transmission / Aria2 / Deluge)
	if len(item.TaskFiles) > 0 {
		var validTaskVideos []string
		seenTaskVid := make(map[string]bool)
		for _, rawTF := range item.TaskFiles {
			cleanTF := strings.TrimSpace(rawTF)
			if cleanTF == "" {
				continue
			}
			fullRaw := cleanTF
			if !strings.HasPrefix(cleanTF, "/") && !strings.Contains(cleanTF, ":\\") && baseSaveRaw != "" {
				fullRaw = strings.TrimRight(strings.ReplaceAll(baseSaveRaw, "\\", "/"), "/") + "/" + strings.TrimLeft(strings.ReplaceAll(cleanTF, "\\", "/"), "/")
			}
			for _, cand := range expandMappedDownloadPaths(dc, fullRaw, baseSaveRaw, rctx.LibraryRoots) {
				recordChecked(cand)
				if !seenTaskVid[cand] && isValidDownloadVideoFile(cand) {
					seenTaskVid[cand] = true
					validTaskVideos = append(validTaskVideos, cand)
					break
				}
			}
		}
		if len(validTaskVideos) > 0 {
			if chosen, ok := matchEpisodeFromTaskVideos(validTaskVideos, false, ""); ok {
				return chosen, nil
			}
			if len(validTaskVideos) == 1 && isSingleVideoSafeForEpisode(validTaskVideos[0]) {
				return validTaskVideos[0], nil
			}
		}
	}

	// 2. Explicit ContentPath reported by Download Client RPC (distinct from shared global SavePath)
	rawContent := strings.TrimSpace(item.ContentPath)
	hasSpecificContentPath := rawContent != "" &&
		!sameCleanSlashPath(rawContent, item.SavePath) &&
		!sameCleanSlashPath(rawContent, dc.SavePath)

	sharedSaveRoots := make(map[string]bool)
	for _, sp := range []string{item.SavePath, dc.SavePath} {
		if mapped := MapDownloadClientPath(dc, sp); mapped != "" {
			sharedSaveRoots[filepath.Clean(mapped)] = true
		}
	}
	if lp := strings.TrimSpace(dc.LocalPath); lp != "" {
		sharedSaveRoots[filepath.Clean(lp)] = true
	}

	if hasSpecificContentPath {
		for _, candPath := range expandMappedDownloadPaths(dc, rawContent, baseSaveRaw, rctx.LibraryRoots) {
			recordChecked(candPath)
			info, err := os.Stat(candPath)
			if err != nil {
				// If ContentPath lacked a file extension (e.g. NZB / task title), check exact stem + video ext in same directory
				if filepath.Ext(candPath) == "" || !IsMediaVideoExt(filepath.Ext(candPath)) {
					parentDir := filepath.Dir(candPath)
					wantStem := filepath.Base(candPath)
					if entries, rErr := os.ReadDir(parentDir); rErr == nil {
						for _, de := range entries {
							if de.IsDir() || !IsMediaVideoFile(de.Name()) {
								continue
							}
							stem := strings.TrimSuffix(de.Name(), filepath.Ext(de.Name()))
							if strings.EqualFold(stem, wantStem) {
								exactFile := filepath.Join(parentDir, de.Name())
								if isValidDownloadVideoFile(exactFile) {
									return exactFile, nil
								}
							}
						}
					}
				}
				continue
			}

			if !info.IsDir() {
				if isValidDownloadVideoFile(candPath) {
					return candPath, nil
				}
				continue
			}

			// Dedicated torrent directory: never walk if it is a library root, protected series dir, or shared global SavePath
			if isDirLibraryRootOrAncestor(candPath, rctx.LibraryRoots) ||
				isPathInsideAnyDirList(candPath, rctx.ProtectedSeriesDirs) ||
				sharedSaveRoots[candPath] {
				continue
			}

			videoFiles, err := collectVideoCandidatesForImport(candPath, rctx, isValidDownloadVideoFile)
			if err != nil || len(videoFiles) == 0 {
				continue
			}
			if chosen, ok := matchEpisodeFromTaskVideos(videoFiles, false, candPath); ok {
				return chosen, nil
			}
			if len(videoFiles) == 1 && isSingleVideoSafeForEpisode(videoFiles[0]) {
				return videoFiles[0], nil
			}
		}

		// CRITICAL: The download client reported a specific ContentPath, and none of its mapped paths exist or contain a valid video.
		// Never fall back to scanning shared SavePath or /media, which could hardlink another show's file!
		primaryMapped := MapDownloadClientPath(dc, rawContent)
		hint := "请确认下载目录已挂载至剧脉同一存储卷下，并在「下载客户端 → 高级设置」核对远程路径映射 (RemotePath → LocalPath)"
		if primaryMapped != "" && primaryMapped != filepath.Clean(strings.ReplaceAll(rawContent, "\\", "/")) {
			return "", fmt.Errorf("%w: 本地无法访问下载器上报的文件路径「%s」（映射后路径「%s」不存在）；%s", ErrValidation, rawContent, primaryMapped, hint)
		}
		return "", fmt.Errorf("%w: 本地无法找到下载器上报的落盘文件「%s」；%s", ErrValidation, rawContent, hint)
	}

	if len(item.TaskFiles) > 0 {
		primary := ""
		if len(checkedPaths) > 0 {
			primary = checkedPaths[0]
		}
		hint := "请确认下载目录已挂载至剧脉同一存储卷下，并在「下载客户端 → 高级设置」核对远程路径映射 (RemotePath → LocalPath)"
		return "", fmt.Errorf("%w: 本地无法找到种子文件列表对应的视频文件 (%s)；%s", ErrValidation, primary, hint)
	}

	// 3. Fallback when client did not report a specific ContentPath: check exact task/release stem first,
	// then (if allowed) scan non-library shared SavePath with STRICT series-title + episode matching.
	var saveDirs []string
	addSaveDir := func(raw string) {
		mapped := MapDownloadClientPath(dc, raw)
		if mapped == "" {
			return
		}
		for _, existing := range saveDirs {
			if existing == mapped {
				return
			}
		}
		saveDirs = append(saveDirs, mapped)
	}
	addSaveDir(item.SavePath)
	addSaveDir(dc.SavePath)

	if len(saveDirs) == 0 {
		return "", fmt.Errorf("%w: 下载客户端尚未返回落盘文件路径，请检查客户端保存目录配置", ErrValidation)
	}

	// 3a. Exact stem/subfolder match for ClientTaskName / ReleaseTitle inside SavePath
	taskTitles := make([]string, 0, 2)
	for _, t := range []string{item.ClientTaskName, item.ReleaseTitle} {
		cleanT := strings.TrimSpace(t)
		if cleanT != "" && !strings.ContainsAny(cleanT, "/\\") {
			taskTitles = append(taskTitles, cleanT)
		}
	}
	for _, sDir := range saveDirs {
		recordChecked(sDir)
		for _, title := range taskTitles {
			exactCand := filepath.Join(sDir, title)
			if st, err := os.Stat(exactCand); err == nil {
				if !st.IsDir() && isValidDownloadVideoFile(exactCand) {
					return exactCand, nil
				}
				if st.IsDir() && !isDirLibraryRootOrAncestor(exactCand, rctx.LibraryRoots) && !isPathInsideAnyDirList(exactCand, rctx.ProtectedSeriesDirs) {
					if vids, vErr := collectVideoCandidatesForImport(exactCand, rctx, isValidDownloadVideoFile); vErr == nil && len(vids) > 0 {
						if chosen, ok := matchEpisodeFromTaskVideos(vids, false, exactCand); ok {
							return chosen, nil
						}
						if len(vids) == 1 && isSingleVideoSafeForEpisode(vids[0]) {
							return vids[0], nil
						}
					}
				}
			}
			if entries, rErr := os.ReadDir(sDir); rErr == nil {
				wantStem := strings.TrimSuffix(title, filepath.Ext(title))
				for _, de := range entries {
					if de.IsDir() || !IsMediaVideoFile(de.Name()) {
						continue
					}
					stem := strings.TrimSuffix(de.Name(), filepath.Ext(de.Name()))
					if strings.EqualFold(stem, title) || (wantStem != "" && strings.EqualFold(stem, wantStem)) {
						candFile := filepath.Join(sDir, de.Name())
						if isValidDownloadVideoFile(candFile) {
							return candFile, nil
						}
					}
				}
			}
		}
	}

	// 3b. Shared SavePath scan (STRICTLY blocked on library roots/ancestors, and STRICTLY requires series title + episode match)
	if rctx.AllowSharedSaveFallback {
		for _, sDir := range saveDirs {
			if isDirLibraryRootOrAncestor(sDir, rctx.LibraryRoots) || isPathInsideAnyDirList(sDir, rctx.ProtectedSeriesDirs) {
				continue
			}
			info, err := os.Stat(sDir)
			if err != nil || !info.IsDir() {
				continue
			}
			videoFiles, err := collectVideoCandidatesForImport(sDir, rctx, isValidDownloadVideoFile)
			if err != nil || len(videoFiles) == 0 {
				continue
			}
			if chosen, ok := matchEpisodeFromTaskVideos(videoFiles, true, sDir); ok {
				return chosen, nil
			}
		}
	}

	primaryPath := saveDirs[0]
	if len(checkedPaths) > 0 {
		primaryPath = checkedPaths[0]
	}
	hint := "请确认下载已完成，若下载器运行在 Docker 或远程 NAS，请在「下载客户端 → 高级设置」配置远程路径映射 (RemotePath → LocalPath)"
	return "", fmt.Errorf("%w: 本地无法找到与《%s》%s 匹配的下载完成视频文件 (%s)；%s",
		ErrValidation, ser.Title, FormatEpisodeCode(ep.SeasonNumber, ep.EpisodeNumber), primaryPath, hint)
}

func collectVideoCandidatesForImport(
	rootDir string,
	rctx DownloadResolveContext,
	isValidFile func(string) bool,
) ([]string, error) {
	var videos []string
	cleanRoot := filepath.Clean(rootDir)
	baseDepth := strings.Count(cleanRoot, string(os.PathSeparator))
	err := filepath.WalkDir(cleanRoot, func(p string, d os.DirEntry, wErr error) error {
		if wErr != nil {
			return nil
		}
		cleanP := filepath.Clean(p)
		if d.IsDir() {
			if cleanP != cleanRoot {
				if strings.HasPrefix(d.Name(), ".") || isExtraOrSampleDir(d.Name()) {
					return filepath.SkipDir
				}
				// Never descend into media library root folders or protected series/season folders
				if isDirLibraryRootOrAncestor(cleanP, rctx.LibraryRoots) || isPathInsideAnyDirList(cleanP, rctx.ProtectedSeriesDirs) {
					return filepath.SkipDir
				}
				if strings.Count(cleanP, string(os.PathSeparator))-baseDepth > 2 {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if isValidFile != nil {
			if isValidFile(cleanP) {
				videos = append(videos, cleanP)
			}
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "._") || !IsMediaVideoFile(name) {
			return nil
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		if reSkipSampleFile.MatchString(stem) {
			return nil
		}
		videos = append(videos, cleanP)
		return nil
	})
	return videos, err
}

func pickLargestFile(paths []string) string {
	best := paths[0]
	var bestSize int64 = -1
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && st.Size() > bestSize {
			bestSize = st.Size()
			best = p
		}
	}
	return best
}

// ImportCompletedVideoAndSidecars physically links, copies, or moves a downloaded video and its matching sidecar subtitles into the library.
func ImportCompletedVideoAndSidecars(
	srcVideoPath string,
	dstVideoPath string,
	moveSource bool,
	renameSidecars bool,
	stopCleanupDir string,
) (methodUsed string, sidecarsCount int, fileSizeBytes int64, err error) {
	cleanSrc := filepath.Clean(srcVideoPath)
	cleanDst := filepath.Clean(dstVideoPath)

	srcInfo, err := os.Stat(cleanSrc)
	if err != nil || srcInfo.IsDir() {
		return "", 0, 0, fmt.Errorf("%w: 下载源文件不存在或不可读 (%s)", ErrValidation, cleanSrc)
	}
	fileSizeBytes = srcInfo.Size()

	type sidecarPair struct {
		src string
		dst string
	}
	var sidecars []sidecarPair
	if renameSidecars {
		srcDir := filepath.Dir(cleanSrc)
		dstDir := filepath.Dir(cleanDst)
		dstStem := strings.TrimSuffix(filepath.Base(cleanDst), filepath.Ext(cleanDst))
		if entries, rErr := os.ReadDir(srcDir); rErr == nil {
			for _, de := range entries {
				if de.IsDir() {
					continue
				}
				if suffix, ok := isSidecarCandidate(cleanSrc, de.Name()); ok {
					sidecars = append(sidecars, sidecarPair{
						src: filepath.Join(srcDir, de.Name()),
						dst: filepath.Join(dstDir, dstStem+suffix),
					})
				}
			}
		}
	}

	if cleanSrc == cleanDst {
		return "原位归档", 0, fileSizeBytes, nil
	}

	if err := os.MkdirAll(filepath.Dir(cleanDst), 0o755); err != nil {
		return "", 0, 0, fmt.Errorf("%w: 无法创建媒体库目录 %s (%v)", ErrValidation, filepath.Dir(cleanDst), err)
	}

	transferOne := func(src, dst string) (string, error) {
		sInfo, sErr := os.Stat(src)
		if sErr != nil {
			return "", sErr
		}
		if dInfo, dErr := os.Stat(dst); dErr == nil {
			if os.SameFile(sInfo, dInfo) {
				if moveSource && src != dst {
					_ = os.Remove(src)
				}
				return "硬链接", nil
			}
			if rmErr := os.Remove(dst); rmErr != nil {
				return "", rmErr
			}
		}

		if moveSource {
			if mErr := moveSingleFileSafe(src, dst); mErr != nil {
				return "", mErr
			}
			return "移动", nil
		}

		// Default for seeding preservation: Hardlink first, fallback to atomic copy across filesystems (EXDEV)
		if lErr := os.Link(src, dst); lErr == nil {
			return "硬链接", nil
		} else if errors.Is(lErr, syscall.EXDEV) {
			if cErr := copyFileAtomic(src, dst, sInfo.Mode().Perm()); cErr != nil {
				return "", cErr
			}
			return "跨分区复制", nil
		} else {
			// Fallback to copy on filesystems disallowing hardlinks (e.g. SMB/exFAT mounts)
			if cErr := copyFileAtomic(src, dst, sInfo.Mode().Perm()); cErr != nil {
				return "", fmt.Errorf("硬链接失败 (%v) 且复制回退失败 (%v)", lErr, cErr)
			}
			return "复制", nil
		}
	}

	methodUsed, err = transferOne(cleanSrc, cleanDst)
	if err != nil {
		return "", 0, 0, fmt.Errorf("%w: 导入视频至媒体库失败: %v", ErrValidation, err)
	}

	for _, sc := range sidecars {
		if _, scErr := transferOne(sc.src, sc.dst); scErr == nil {
			sidecarsCount++
		}
	}

	if moveSource && strings.TrimSpace(stopCleanupDir) != "" && filepath.Dir(cleanSrc) != filepath.Clean(stopCleanupDir) {
		cleanupEmptyParentDirs(filepath.Dir(cleanSrc), stopCleanupDir)
	}

	return methodUsed, sidecarsCount, fileSizeBytes, nil
}
