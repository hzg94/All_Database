package downloader

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"strings"

	"jumai/internal/model"
)

func probeDeluge(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/json"
	}
	endpoint := origin + rpcPath

	callDeluge := func(method string, params any, id int) (*http.Response, string, error) {
		reqObj := map[string]any{
			"method": method,
			"params": params,
			"id":     id,
		}
		rawBytes, _ := json.Marshal(reqObj)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBytes))
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, "", err
		}
		body := readBoundedString(resp.Body, 64*1024)
		_ = resp.Body.Close()
		return resp, body, nil
	}

	resp, body, err := callDeluge("auth.login", []string{dc.Password}, 1)
	if err != nil {
		return false, elapsedMs(), "", humanizeNetError(dc, addr, err)
	}
	if tlsMismatch, _ := looksLikeHTMLOrPlainHttpOnHttpsMismatch(resp.StatusCode, body); tlsMismatch {
		return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
	}
	if resp.StatusCode != http.StatusOK {
		return false, elapsedMs(), "", fmt.Sprintf("Deluge WebUI JSON-RPC 返回 HTTP %d（默认端口 8112，路径 /json）", resp.StatusCode)
	}

	var authRes struct {
		Result bool `json:"result"`
		Error  *struct {
			Message string `json:"message"`
			Code    int    `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &authRes); err != nil {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 响应不是有效的 Deluge JSON-RPC 服务", addr)
	}
	if authRes.Error != nil {
		return false, elapsedMs(), "", fmt.Sprintf("Deluge RPC 错误：%s", authRes.Error.Message)
	}
	if !authRes.Result {
		return false, elapsedMs(), "", "Deluge WebUI 登录认证失败：访问密码不正确"
	}

	verLabel := "Deluge WebUI"
	if _, infoBody, infoErr := callDeluge("daemon.info", []any{}, 2); infoErr == nil {
		var infoRes struct {
			Result string `json:"result"`
		}
		if json.Unmarshal([]byte(infoBody), &infoRes) == nil && infoRes.Result != "" {
			verLabel = "Deluge " + infoRes.Result
		}
	}

	ms := elapsedMs()
	return true, ms, verLabel, fmt.Sprintf("%s JSON-RPC 真实登录握手成功 [%d ms]", verLabel, ms)
}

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
		return nil, fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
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
) (SubmittedTask, error) {
	if err := delugeLogin(ctx, client, dc, origin, addr); err != nil {
		return SubmittedTask{}, err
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
		return SubmittedTask{}, err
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
	return SubmittedTask{
		ExternalID: hash,
		InfoHash:   hash,
		Name:       rel.Title,
		SavePath:   dc.SavePath,
	}, nil
}

func queryDeluge(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string) ([]LiveTask, error) {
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

	out := make([]LiveTask, 0, len(rows))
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
		out = append(out, LiveTask{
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
