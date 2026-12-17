package api

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"jumai/internal/engine"
	"jumai/internal/security"
)

const maxPosterBytes = 10 << 20 // 10 MB

func detectPosterExt(data []byte, filename, contentType string) (string, error) {
	if len(data) < 12 {
		return "", fmt.Errorf("%w: 海报图片文件过小或已损坏", engine.ErrValidation)
	}
	sniffed := strings.ToLower(http.DetectContentType(data))
	ct := strings.ToLower(strings.TrimSpace(contentType))
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))

	switch {
	case strings.HasPrefix(sniffed, "image/jpeg"):
		return ".jpg", nil
	case strings.HasPrefix(sniffed, "image/png"):
		return ".png", nil
	case strings.HasPrefix(sniffed, "image/webp"):
		return ".webp", nil
	case strings.HasPrefix(sniffed, "image/gif"):
		return ".gif", nil
	case isAVIFMagic(data) || strings.Contains(ct, "image/avif") || ext == ".avif":
		return ".avif", nil
	default:
		return "", fmt.Errorf("%w: 仅支持 JPG、PNG、WebP、AVIF 或 GIF 格式的海报图片（当前识别为 %s）", engine.ErrValidation, sniffed)
	}
}

func isAVIFMagic(data []byte) bool {
	if len(data) < 12 {
		return false
	}
	if string(data[4:8]) != "ftyp" {
		return false
	}
	brand := string(data[8:12])
	return brand == "avif" || brand == "avis" || brand == "mif1"
}

func (s *Server) ensurePostersDir() (string, error) {
	dir := strings.TrimSpace(s.postersDir)
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "jumai-posters")
		s.postersDir = dir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建海报存储目录失败: %w", err)
	}
	return dir, nil
}

func (s *Server) savePosterBytes(data []byte, ext string) (string, error) {
	dir, err := s.ensurePostersDir()
	if err != nil {
		return "", err
	}
	fileName := fmt.Sprintf("%s%s", security.GenerateID("poster"), ext)
	dstPath := filepath.Join(dir, fileName)
	tmpPath := dstPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return "", fmt.Errorf("写入海报图片失败: %w", err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("保存海报图片失败: %w", err)
	}
	return "/posters/" + fileName, nil
}

func (s *Server) handlePosterUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPosterBytes+(1<<20))
	if err := r.ParseMultipartForm(maxPosterBytes); err != nil {
		writeError(w, fmt.Errorf("%w: 解析上传海报失败（单张海报大小上限为 10 MB）", engine.ErrValidation))
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, fmt.Errorf("%w: 请选择要上传的海报图片文件", engine.ErrValidation))
		return
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, maxPosterBytes+1))
	if err != nil {
		writeError(w, fmt.Errorf("%w: 读取上传海报文件失败", engine.ErrValidation))
		return
	}
	if len(data) > maxPosterBytes {
		writeError(w, fmt.Errorf("%w: 海报图片不能超过 10 MB", engine.ErrValidation))
		return
	}

	ext, err := detectPosterExt(data, header.Filename, header.Header.Get("Content-Type"))
	if err != nil {
		writeError(w, err)
		return
	}

	posterURL, err := s.savePosterBytes(data, ext)
	if err != nil {
		writeError(w, err)
		return
	}

	seriesID := strings.TrimSpace(r.FormValue("seriesId"))
	if seriesID != "" {
		updated, err := s.svc.UpdateSeries(seriesID, engine.UpdateSeriesInput{
			PosterURL: &posterURL,
		})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"posterUrl": posterURL,
			"series":    updated,
			"bootstrap": s.bootstrapForRequest(r),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"posterUrl": posterURL,
	})
}

var posterHTTPTransport http.RoundTripper

func (s *Server) handlePosterFetchURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL      string `json:"url"`
		SeriesID string `json:"seriesId,omitempty"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}

	cleanURL, validErr := engine.ValidateSafeExternalURL(req.URL)
	if validErr != nil || cleanURL == "" {
		if validErr != nil {
			writeError(w, validErr)
		} else {
			writeError(w, fmt.Errorf("%w: 请输入有效的 http:// 或 https:// 海报图片地址", engine.ErrValidation))
		}
		return
	}
	parsed, _ := url.Parse(cleanURL)

	client := engine.NewSafeExternalHTTPClient(15*time.Second, posterHTTPTransport)
	outReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, cleanURL, nil)
	if err != nil {
		writeError(w, fmt.Errorf("%w: 构造远程海报请求失败", engine.ErrValidation))
		return
	}
	outReq.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	outReq.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
	lowerHost := strings.ToLower(parsed.Hostname())
	if strings.Contains(lowerHost, "doubanio.com") || strings.Contains(lowerHost, "douban.com") {
		outReq.Header.Set("Referer", "https://movie.douban.com/")
	}

	resp, err := client.Do(outReq)
	if err != nil {
		writeError(w, fmt.Errorf("%w: 远程拉取海报失败: %v", engine.ErrValidation, err))
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeError(w, fmt.Errorf("%w: 远程海报源响应异常 (HTTP %d)", engine.ErrValidation, resp.StatusCode))
		return
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPosterBytes+1))
	if err != nil {
		writeError(w, fmt.Errorf("%w: 读取远程海报数据失败", engine.ErrValidation))
		return
	}
	if len(data) > maxPosterBytes {
		writeError(w, fmt.Errorf("%w: 远程海报图片超过 10 MB 限制", engine.ErrValidation))
		return
	}

	ext, err := detectPosterExt(data, parsed.Path, resp.Header.Get("Content-Type"))
	if err != nil {
		writeError(w, err)
		return
	}

	posterURL, err := s.savePosterBytes(data, ext)
	if err != nil {
		writeError(w, err)
		return
	}

	seriesID := strings.TrimSpace(req.SeriesID)
	if seriesID != "" {
		updated, err := s.svc.UpdateSeries(seriesID, engine.UpdateSeriesInput{
			PosterURL: &posterURL,
		})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"posterUrl": posterURL,
			"series":    updated,
			"bootstrap": s.bootstrapForRequest(r),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"posterUrl": posterURL,
	})
}
