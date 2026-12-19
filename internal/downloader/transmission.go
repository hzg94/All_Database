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

func probeTransmission(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/transmission/rpc"
	}
	endpoint := origin + rpcPath
	payload := []byte(`{"method":"session-get"}`)

	sendReq := func(sessionID string) (*http.Response, string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Jumai/2.5 (Transmission RPC Probe)")
		if sessionID != "" {
			req.Header.Set("X-Transmission-Session-Id", sessionID)
		}
		if dc.Username != "" || dc.Password != "" {
			req.SetBasicAuth(dc.Username, dc.Password)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, "", err
		}
		body := readBoundedString(resp.Body, 64*1024)
		_ = resp.Body.Close()
		return resp, body, nil
	}

	resp, body, err := sendReq("")
	if err != nil {
		return false, elapsedMs(), "", humanizeNetError(dc, addr, err)
	}
	if tlsMismatch, _ := looksLikeHTMLOrPlainHttpOnHttpsMismatch(resp.StatusCode, body); tlsMismatch {
		return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return false, elapsedMs(), "", "Transmission RPC 认证失败 (HTTP 401/403)：请核对用户名与密码"
	}
	if resp.StatusCode == http.StatusConflict {
		sid := strings.TrimSpace(resp.Header.Get("X-Transmission-Session-Id"))
		if sid == "" {
			return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回 HTTP 409 但缺少 X-Transmission-Session-Id，非有效 Transmission RPC 服务", addr)
		}
		resp, body, err = sendReq(sid)
		if err != nil {
			return false, elapsedMs(), "", humanizeNetError(dc, addr, err)
		}
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return false, elapsedMs(), "", "Transmission RPC 认证失败 (HTTP 401/403)：请核对用户名与密码"
	}
	if resp.StatusCode != http.StatusOK {
		return false, elapsedMs(), "", fmt.Sprintf("Transmission RPC 返回 HTTP %d（请确认 RPC 路径是否为 %s）", resp.StatusCode, rpcPath)
	}

	var parsed struct {
		Result    string `json:"result"`
		Arguments struct {
			Version     string `json:"version"`
			RPCVersion  int    `json:"rpc-version"`
			DownloadDir string `json:"download-dir"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal([]byte(body), &parsed); err != nil || parsed.Result != "success" || parsed.Arguments.Version == "" {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回的数据不是有效的 Transmission RPC 响应", addr)
	}

	ms := elapsedMs()
	verLabel := "Transmission " + parsed.Arguments.Version
	detail := fmt.Sprintf("%s (RPC v%d) 真实会话认证成功", verLabel, parsed.Arguments.RPCVersion)
	if parsed.Arguments.DownloadDir != "" {
		detail += fmt.Sprintf(" [下载目录: %s · %d ms]", parsed.Arguments.DownloadDir, ms)
	} else {
		detail += fmt.Sprintf(" [%d ms]", ms)
	}
	return true, ms, verLabel, detail
}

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
		return nil, fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
	}
	if resp.StatusCode == http.StatusConflict {
		sid := strings.TrimSpace(resp.Header.Get("X-Transmission-Session-Id"))
		if sid == "" {
			return nil, fmt.Errorf("%w: Transmission RPC 缺少 X-Transmission-Session-Id", ErrValidation)
		}
		resp, raw, err = doPost(sid)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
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
) (SubmittedTask, error) {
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
		return SubmittedTask{}, err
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
		return SubmittedTask{}, fmt.Errorf("%w: 解析 Transmission 响应失败: %v", ErrValidation, err)
	}
	if parsed.Result != "success" {
		return SubmittedTask{}, fmt.Errorf("%w: Transmission 拒绝添加种子：%s", ErrValidation, parsed.Result)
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

	return SubmittedTask{
		ExternalID: hash,
		InfoHash:   hash,
		Name:       name,
		SavePath:   dc.SavePath,
	}, nil
}

func queryTransmission(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string) ([]LiveTask, error) {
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

	out := make([]LiveTask, 0, len(parsed.Arguments.Torrents))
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

		out = append(out, LiveTask{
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
