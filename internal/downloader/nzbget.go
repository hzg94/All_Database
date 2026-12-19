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
	"strconv"
	"strings"

	"jumai/internal/model"
)

func probeNZBGet(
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
	payload := []byte(`{"version":"1.1","method":"version","params":[]}`)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return false, 0, "", fmt.Sprintf("构建 NZBGet JSON-RPC 请求失败: %v", err)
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
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return false, elapsedMs(), "", "NZBGet 认证失败 (HTTP 401/403)：请核对 ControlUsername 与密码"
	}
	if resp.StatusCode != http.StatusOK {
		return false, elapsedMs(), "", fmt.Sprintf("NZBGet JSON-RPC 返回 HTTP %d", resp.StatusCode)
	}

	var nzbRes struct {
		Result string `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &nzbRes); err != nil {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回内容不是有效的 NZBGet JSON-RPC 响应", addr)
	}
	if nzbRes.Error != nil {
		return false, elapsedMs(), "", fmt.Sprintf("NZBGet RPC 错误：%s", nzbRes.Error.Message)
	}
	if nzbRes.Result == "" {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 未返回有效的 NZBGet 版本号", addr)
	}

	ms := elapsedMs()
	verLabel := "NZBGet v" + nzbRes.Result
	return true, ms, verLabel, fmt.Sprintf("%s JSON-RPC 真实认证通过 [%d ms]", verLabel, ms)
}

// TestConnectivity validates parameters and executes a real protocol-level RPC handshake.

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
		return nil, fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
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
) (SubmittedTask, error) {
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
		return SubmittedTask{}, err
	}
	var nzbID int
	if err := json.Unmarshal(res, &nzbID); err != nil || nzbID <= 0 {
		return SubmittedTask{}, fmt.Errorf("%w: NZBGet 添加任务失败", ErrValidation)
	}
	return SubmittedTask{
		ExternalID: strconv.Itoa(nzbID),
		Name:       rel.Title,
	}, nil
}

func queryNZBGet(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string) ([]LiveTask, error) {
	var downloadRate int64
	if stRaw, err := nzbgetRPC(ctx, client, dc, origin, addr, "status", []any{}); err == nil {
		var st struct {
			DownloadRate int64 `json:"DownloadRate"`
		}
		if json.Unmarshal(stRaw, &st) == nil {
			downloadRate = st.DownloadRate
		}
	}

	out := make([]LiveTask, 0, 16)
	if grpRaw, err := nzbgetRPC(ctx, client, dc, origin, addr, "listgroups", []any{0}); err == nil {
		var groups []struct {
			NZBID           int    `json:"NZBID"`
			NZBName         string `json:"NZBName"`
			Status          string `json:"Status"`
			FileSizeMB      int64  `json:"FileSizeMB"`
			RemainingSizeMB int64  `json:"RemainingSizeMB"`
			DestDir         string `json:"DestDir"`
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
				out = append(out, LiveTask{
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
				out = append(out, LiveTask{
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
