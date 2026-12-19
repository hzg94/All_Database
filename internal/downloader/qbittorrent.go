package downloader

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"jumai/internal/indexer"
	"jumai/internal/model"
)

func probeQBittorrent(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	basePath := strings.TrimSuffix(strings.TrimRight(dc.URLBase, "/"), "/api/v2")
	baseURL := origin + basePath

	// Step 1: Perform /api/v2/auth/login if credentials are supplied
	if dc.Username != "" || dc.Password != "" {
		form := url.Values{}
		form.Set("username", dc.Username)
		form.Set("password", dc.Password)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v2/auth/login", strings.NewReader(form.Encode()))
		if err != nil {
			return false, 0, "", fmt.Sprintf("构建 qBittorrent 登录请求失败: %v", err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
		req.Header.Set("Referer", baseURL+"/")
		req.Header.Set("User-Agent", "Jumai/2.5 (qBittorrent RPC Probe)")

		resp, err := client.Do(req)
		if err != nil {
			return false, elapsedMs(), "", humanizeNetError(dc, addr, err)
		}
		loginBody := readBoundedString(resp.Body, 16*1024)
		_ = resp.Body.Close()

		if tlsMismatch, _ := looksLikeHTMLOrPlainHttpOnHttpsMismatch(resp.StatusCode, loginBody); tlsMismatch {
			return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
		}
		if resp.StatusCode == http.StatusForbidden {
			return false, elapsedMs(), "", fmt.Sprintf("qBittorrent 拒绝登录 (HTTP 403)：IP 可能因多次密码错误被临时封禁，或启用了 Host Header 校验 (%s)", loginBody)
		}
		if strings.EqualFold(loginBody, "Fails.") {
			return false, elapsedMs(), "", "qBittorrent 登录认证失败：WebUI 用户名或密码错误"
		}
	}

	// Step 2: Query authenticated /api/v2/app/version to verify genuine qBittorrent daemon & session
	verReq, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v2/app/version", nil)
	if err != nil {
		return false, 0, "", fmt.Sprintf("构建 qBittorrent 版本探测失败: %v", err)
	}
	verReq.Header.Set("Origin", origin)
	verReq.Header.Set("Referer", baseURL+"/")
	verReq.Header.Set("User-Agent", "Jumai/2.5 (qBittorrent RPC Probe)")

	verResp, err := client.Do(verReq)
	if err != nil {
		return false, elapsedMs(), "", humanizeNetError(dc, addr, err)
	}
	appVer := readBoundedString(verResp.Body, 16*1024)
	_ = verResp.Body.Close()

	if tlsMismatch, isHTML := looksLikeHTMLOrPlainHttpOnHttpsMismatch(verResp.StatusCode, appVer); tlsMismatch {
		return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
	} else if isHTML {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回了 HTML 网页而非 qBittorrent API（请确认端口或 URL Base 是否正确）", addr)
	}

	if verResp.StatusCode == http.StatusUnauthorized || verResp.StatusCode == http.StatusForbidden {
		if dc.Username == "" && dc.Password == "" {
			return false, elapsedMs(), "", "qBittorrent 需要身份验证 (HTTP 403)：请填写 WebUI 用户名与密码"
		}
		return false, elapsedMs(), "", "qBittorrent 会话未授权 (HTTP 403)：用户名或密码无效"
	}
	if verResp.StatusCode != http.StatusOK {
		return false, elapsedMs(), "", fmt.Sprintf("qBittorrent API 返回异常状态 HTTP %d（请确认端口与 URL Base 路径）", verResp.StatusCode)
	}
	if appVer == "" || len(appVer) > 40 || strings.ContainsAny(appVer, "<>{}\n") {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 响应不是有效的 qBittorrent WebUI 实例", addr)
	}

	// Step 3: Fetch WebAPI version & default save path on the same keep-alive session
	apiVer := ""
	if apiReq, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v2/app/webapiVersion", nil); reqErr == nil {
		apiReq.Header.Set("Origin", origin)
		apiReq.Header.Set("Referer", baseURL+"/")
		if apiResp, doErr := client.Do(apiReq); doErr == nil {
			v := readBoundedString(apiResp.Body, 256)
			_ = apiResp.Body.Close()
			if apiResp.StatusCode == http.StatusOK && len(v) <= 24 && !strings.ContainsAny(v, "<>{}") {
				apiVer = v
			}
		}
	}

	defaultDir := ""
	if dirReq, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v2/app/defaultSavePath", nil); reqErr == nil {
		dirReq.Header.Set("Origin", origin)
		dirReq.Header.Set("Referer", baseURL+"/")
		if dirResp, doErr := client.Do(dirReq); doErr == nil {
			d := readBoundedString(dirResp.Body, 1024)
			_ = dirResp.Body.Close()
			if dirResp.StatusCode == http.StatusOK && len(d) > 0 && len(d) <= 260 && !strings.ContainsAny(d, "<>{}") {
				defaultDir = d
			}
		}
	}

	ms := elapsedMs()
	verLabel := fmt.Sprintf("qBittorrent %s", appVer)
	extra := []string{}
	if apiVer != "" {
		extra = append(extra, "WebAPI "+apiVer)
	}
	if defaultDir != "" {
		extra = append(extra, "默认目录 "+defaultDir)
	}
	extra = append(extra, fmt.Sprintf("%d ms", ms))
	return true, ms, verLabel, fmt.Sprintf("%s 真实登录与握手成功 [%s]", verLabel, strings.Join(extra, " · "))
}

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
		return "", fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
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

// QBTorrentInfoRow mirrors qBittorrent's /api/v2/torrents/info payload (exported for tests).
type QBTorrentInfoRow = qbTorrentInfoRow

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
) (SubmittedTask, error) {
	baseURL, err := qbAuthenticate(ctx, client, dc, origin, addr)
	if err != nil {
		return SubmittedTask{}, err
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
			return SubmittedTask{}, pErr
		}
		if _, wErr := part.Write(payload.TorrentBytes); wErr != nil {
			return SubmittedTask{}, wErr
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
		return SubmittedTask{}, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", baseURL+"/")
	req.Header.Set("User-Agent", "Jumai/2.5 (qBittorrent RPC)")

	resp, err := client.Do(req)
	if err != nil {
		return SubmittedTask{}, fmt.Errorf("%w: 推送任务至 qBittorrent 失败：%s", ErrValidation, humanizeNetError(dc, addr, err))
	}
	respBody := readBoundedString(resp.Body, 16*1024)
	_ = resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		return SubmittedTask{}, fmt.Errorf("%w: qBittorrent 拒绝添加种子 (HTTP %d)：请检查用户名密码权限", ErrValidation, resp.StatusCode)
	}
	if resp.StatusCode == http.StatusUnsupportedMediaType || strings.EqualFold(respBody, "Fails.") {
		return SubmittedTask{}, fmt.Errorf("%w: qBittorrent 拒绝了该种子或磁力链接 (%s)", ErrValidation, respBody)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SubmittedTask{}, fmt.Errorf("%w: qBittorrent 添加任务返回异常状态 HTTP %d (%s)", ErrValidation, resp.StatusCode, respBody)
	}

	hash := NormalizeInfoHash(payload.InfoHash)
	out := SubmittedTask{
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

func queryQBittorrent(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string, tracked []model.QueueItem) ([]LiveTask, error) {
	baseURL, err := qbAuthenticate(ctx, client, dc, origin, addr)
	if err != nil {
		return nil, err
	}
	rows, err := fetchQBTorrentRows(ctx, client, baseURL, origin, "")
	if err != nil {
		return nil, err
	}

	out := make([]LiveTask, 0, len(rows))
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
		out = append(out, LiveTask{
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
		return fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
	}
	if code == http.StatusNotFound {
		code, err = postAction(fallbackV5Action)
		if err != nil {
			return fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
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
		return fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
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
