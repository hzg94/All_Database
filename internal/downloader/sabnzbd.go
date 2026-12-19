package downloader

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"jumai/internal/model"
)

func probeSABnzbd(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	if dc.APIKey == "" {
		return false, 0, "", "SABnzbd 必须填写 API Key 才能验证队列访问权限"
	}
	basePath := strings.TrimSuffix(strings.TrimRight(dc.URLBase, "/"), "/api")
	q := url.Values{}
	q.Set("mode", "queue")
	q.Set("limit", "1")
	q.Set("output", "json")
	q.Set("apikey", dc.APIKey)
	endpoint := fmt.Sprintf("%s%s/api?%s", origin, basePath, q.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, 0, "", fmt.Sprintf("构建 SABnzbd 请求失败: %v", err)
	}
	if dc.Username != "" || dc.Password != "" {
		req.SetBasicAuth(dc.Username, dc.Password)
	}

	resp, err := client.Do(req)
	if err != nil {
		return false, elapsedMs(), "", humanizeNetError(dc, addr, err)
	}
	body := readBoundedString(resp.Body, 64*1024)
	_ = resp.Body.Close()

	if tlsMismatch, _ := looksLikeHTMLOrPlainHttpOnHttpsMismatch(resp.StatusCode, body); tlsMismatch {
		return false, elapsedMs(), "", fmt.Sprintf("协议不匹配 (%s)：目标端口启用了 HTTPS，请开启「启用 HTTPS / SSL」", addr)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return false, elapsedMs(), "", "SABnzbd HTTP 认证失败 (HTTP 401/403)"
	}

	var sabRes struct {
		Error string `json:"error"`
		Queue *struct {
			Version    string `json:"version"`
			Diskspace1 string `json:"diskspace1"`
		} `json:"queue"`
	}
	if err := json.Unmarshal([]byte(body), &sabRes); err != nil {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回内容不是有效的 SABnzbd JSON API 响应 (HTTP %d)", addr, resp.StatusCode)
	}
	if sabRes.Error != "" {
		return false, elapsedMs(), "", fmt.Sprintf("SABnzbd API Key 鉴权失败：%s", sabRes.Error)
	}
	if sabRes.Queue == nil || sabRes.Queue.Version == "" {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 未返回有效的 SABnzbd 队列数据", addr)
	}

	ms := elapsedMs()
	verLabel := "SABnzbd " + sabRes.Queue.Version
	extra := fmt.Sprintf("%d ms", ms)
	if sabRes.Queue.Diskspace1 != "" {
		extra = fmt.Sprintf("可用空间 %s GB · %d ms", sabRes.Queue.Diskspace1, ms)
	}
	return true, ms, verLabel, fmt.Sprintf("%s API 真实鉴权通过 [%s]", verLabel, extra)
}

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
) (SubmittedTask, error) {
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
			return SubmittedTask{}, pErr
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
		return SubmittedTask{}, err
	}
	if dc.Username != "" || dc.Password != "" {
		req.SetBasicAuth(dc.Username, dc.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return SubmittedTask{}, fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
	}
	body := readBoundedString(resp.Body, 32*1024)
	_ = resp.Body.Close()

	var parsed struct {
		Status bool     `json:"status"`
		Error  string   `json:"error"`
		NzoIDs []string `json:"nzo_ids"`
	}
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		return SubmittedTask{}, fmt.Errorf("%w: SABnzbd 返回了非预期响应", ErrValidation)
	}
	if !parsed.Status || len(parsed.NzoIDs) == 0 {
		msg := parsed.Error
		if msg == "" {
			msg = "未返回 nzo_id"
		}
		return SubmittedTask{}, fmt.Errorf("%w: SABnzbd 添加任务失败: %s", ErrValidation, msg)
	}
	return SubmittedTask{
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

func querySABnzbd(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string) ([]LiveTask, error) {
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
			return nil, fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		_ = resp.Body.Close()
		return b, nil
	}

	out := make([]LiveTask, 0, 16)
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
				out = append(out, LiveTask{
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
				out = append(out, LiveTask{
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
		return fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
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
