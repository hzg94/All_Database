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
	"strconv"
	"strings"

	"jumai/internal/model"
)

func probeAria2(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/jsonrpc"
	}
	endpoint := origin + rpcPath

	params := []any{}
	if dc.APIKey != "" {
		sec := strings.TrimPrefix(dc.APIKey, "token:")
		params = append(params, "token:"+sec)
	}
	reqObj := map[string]any{
		"jsonrpc": "2.0",
		"id":      "jumai-probe",
		"method":  "aria2.getVersion",
		"params":  params,
	}
	rawBytes, _ := json.Marshal(reqObj)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBytes))
	if err != nil {
		return false, 0, "", fmt.Sprintf("构建 Aria2 JSON-RPC 请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if dc.Username != "" || dc.Password != "" {
		req.SetBasicAuth(dc.Username, dc.Password)
	}

	resp, err := client.Do(req)
	if err != nil {
		return false, elapsedMs(), "", humanizeNetError(dc, addr, err)
	}
	body := readBoundedString(resp.Body, 32*1024)
	_ = resp.Body.Close()

	if tlsMismatch, _ := looksLikeHTMLOrPlainHttpOnHttpsMismatch(resp.StatusCode, body); tlsMismatch {
		return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
	}

	var rpcRes struct {
		Result *struct {
			Version         string   `json:"version"`
			EnabledFeatures []string `json:"enabledFeatures"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &rpcRes); err != nil {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return false, elapsedMs(), "", "Aria2 HTTP 访问被拒绝 (HTTP 401/403)"
		}
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回内容不是有效的 Aria2 JSON-RPC 响应 (HTTP %d)", addr, resp.StatusCode)
	}
	if rpcRes.Error != nil {
		if strings.Contains(strings.ToLower(rpcRes.Error.Message), "unauthorized") {
			return false, elapsedMs(), "", "Aria2 RPC 密钥鉴权失败 (Unauthorized)：请核对 rpc-secret 令牌"
		}
		return false, elapsedMs(), "", fmt.Sprintf("Aria2 RPC 返回错误：%s (code %d)", rpcRes.Error.Message, rpcRes.Error.Code)
	}
	if rpcRes.Result == nil || rpcRes.Result.Version == "" {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 未返回有效的 Aria2 版本信息", addr)
	}

	hasBT := false
	for _, f := range rpcRes.Result.EnabledFeatures {
		if strings.EqualFold(f, "BitTorrent") {
			hasBT = true
			break
		}
	}
	ms := elapsedMs()
	verLabel := "Aria2 v" + rpcRes.Result.Version
	btNote := "BitTorrent 模块已启用"
	if !hasBT && len(rpcRes.Result.EnabledFeatures) > 0 {
		btNote = "警告: 当前 Aria2 未编译 BitTorrent 模块"
	}
	return true, ms, verLabel, fmt.Sprintf("%s JSON-RPC 真实鉴权通过 [%s · %d ms]", verLabel, btNote, ms)
}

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
		return nil, fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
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
) (SubmittedTask, error) {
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
		return SubmittedTask{}, err
	}

	var gid string
	if err := json.Unmarshal(res, &gid); err != nil || strings.TrimSpace(gid) == "" {
		return SubmittedTask{}, fmt.Errorf("%w: Aria2 未返回有效的任务 GID", ErrValidation)
	}
	cleanGID := strings.TrimSpace(gid)
	if dc.RecentPriority == "first" && cleanGID != "" {
		_, _ = aria2RPC(ctx, client, dc, origin, addr, "aria2.changePosition", []any{cleanGID, 0, "POS_SET"})
	}

	return SubmittedTask{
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

func convertAria2Row(r aria2StatusObj) LiveTask {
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

	return LiveTask{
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

func queryAria2(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string, tracked []model.QueueItem) ([]LiveTask, error) {
	seenGID := make(map[string]bool)
	out := make([]LiveTask, 0, len(tracked)+8)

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
