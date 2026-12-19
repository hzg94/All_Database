package downloader

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"jumai/internal/model"
)

func probeRTorrent(
	ctx context.Context,
	client *http.Client,
	dc model.DownloadClient,
	origin string,
	addr string,
	elapsedMs func() int,
) (bool, int, string, string) {
	rpcPath := dc.URLBase
	if rpcPath == "" {
		rpcPath = "/RPC2"
	}
	endpoint := origin + rpcPath
	xmlPayload := `<?xml version="1.0"?><methodCall><methodName>system.client_version</methodName><params></params></methodCall>`

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(xmlPayload))
	if err != nil {
		return false, 0, "", fmt.Sprintf("构建 rTorrent XML-RPC 请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "text/xml")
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
		return false, elapsedMs(), "", "rTorrent XML-RPC 认证失败 (HTTP 401/403)：请核对 HTTP Basic 用户名与密码"
	}
	if resp.StatusCode != http.StatusOK {
		return false, elapsedMs(), "", fmt.Sprintf("rTorrent XML-RPC 返回 HTTP %d（请确认 RPC 路径如 /RPC2）", resp.StatusCode)
	}
	if !strings.Contains(body, "<methodResponse>") || strings.Contains(body, "<fault>") {
		return false, elapsedMs(), "", fmt.Sprintf("端口 %s 返回内容不是有效的 rTorrent XML-RPC 响应", addr)
	}

	ver := ""
	if m := xmlStringValueRegex.FindStringSubmatch(body); len(m) > 1 {
		ver = strings.TrimSpace(m[1])
	}
	ms := elapsedMs()
	verLabel := "rTorrent"
	if ver != "" {
		verLabel = "rTorrent " + ver
	}
	return true, ms, verLabel, fmt.Sprintf("%s XML-RPC 真实握手成功 [%d ms]", verLabel, ms)
}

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
		return "", fmt.Errorf("%w: %s", ErrValidation, humanizeNetError(dc, addr, err))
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
) (SubmittedTask, error) {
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
		return SubmittedTask{}, err
	}
	hash := strings.ToLower(payload.InfoHash)
	return SubmittedTask{
		ExternalID: hash,
		InfoHash:   hash,
		Name:       rel.Title,
		SavePath:   dc.SavePath,
	}, nil
}

func queryRTorrent(ctx context.Context, client *http.Client, dc model.DownloadClient, origin, addr string) ([]LiveTask, error) {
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

	out := make([]LiveTask, 0, len(resp.Rows))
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
		out = append(out, LiveTask{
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
