package downloader

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"jumai/internal/indexer"
	"jumai/internal/model"
)

// SubmittedTask describes a task accepted by a real remote download client.
type SubmittedTask struct {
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

// LiveTask represents real-time status fetched from a remote download client's queue/history.
type LiveTask struct {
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
	if rt := effectiveCustomTransport(); rt != nil {
		tr = rt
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

// SubmitOptions carries optional per-indexer seeding overrides and series/indexer tags when submitting a task.
type SubmitOptions struct {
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

func applySubmitOptions(dc model.DownloadClient, rel model.ReleaseCandidate, opts []SubmitOptions) model.DownloadClient {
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

// Submit sends a real torrent/magnet/NZB download job to the configured client over its native RPC API.
func Submit(
	ctx context.Context,
	rawDC model.DownloadClient,
	rel model.ReleaseCandidate,
	seriesType model.SeriesType,
	opts ...SubmitOptions,
) (SubmittedTask, error) {
	dc := applySubmitOptions(NormalizeClient(rawDC), rel, opts)
	payload, err := resolveReleasePayload(ctx, rel)
	if err != nil {
		return SubmittedTask{}, err
	}

	origin, addr := downloadClientOriginAndAddr(dc)
	client := newClientHTTP(dc, 12*time.Second)
	category := effectiveClientCategory(dc, seriesType)

	var submitted SubmittedTask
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
		return SubmittedTask{}, fmt.Errorf("%w: 不支持的下载客户端类型 %s", ErrValidation, dc.Implementation)
	}
	if err != nil {
		return SubmittedTask{}, err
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

// QueryTasks polls a download client for real-time progress, speed, ETA, state, and content paths.
func QueryTasks(
	ctx context.Context,
	rawDC model.DownloadClient,
	tracked []model.QueueItem,
) ([]LiveTask, error) {
	dc := NormalizeClient(rawDC)
	origin, addr := downloadClientOriginAndAddr(dc)
	client := newClientHTTP(dc, 8*time.Second)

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

// SetPaused pauses or resumes a specific download task on the remote download client.
func SetPaused(
	ctx context.Context,
	rawDC model.DownloadClient,
	externalID string,
	infoHash string,
	paused bool,
) error {
	dc := NormalizeClient(rawDC)
	id := strings.TrimSpace(externalID)
	if id == "" {
		id = NormalizeInfoHash(infoHash)
	}
	if id == "" {
		return fmt.Errorf("%w: 该队列任务缺少下载客户端远端标识，无法远程切换状态", ErrValidation)
	}
	origin, addr := downloadClientOriginAndAddr(dc)
	client := newClientHTTP(dc, 8*time.Second)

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

// Remove deletes a download task from the remote download client (optionally deleting downloaded files).
func Remove(
	ctx context.Context,
	rawDC model.DownloadClient,
	externalID string,
	infoHash string,
	deleteFiles bool,
) error {
	dc := NormalizeClient(rawDC)
	id := strings.TrimSpace(externalID)
	if id == "" {
		id = NormalizeInfoHash(infoHash)
	}
	if id == "" {
		return nil
	}
	origin, addr := downloadClientOriginAndAddr(dc)
	client := newClientHTTP(dc, 8*time.Second)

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
