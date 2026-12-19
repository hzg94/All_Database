package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"jumai/internal/downloader"
	"jumai/internal/model"
)

// CustomDownloadTransport allows tests in engine and api packages to intercept downloader HTTP traffic.
var CustomDownloadTransport http.RoundTripper

func init() {
	downloader.ResolveCustomTransport = func() http.RoundTripper {
		return CustomDownloadTransport
	}
}

type SubmittedDownloadTask = downloader.SubmittedTask
type LiveDownloadTask = downloader.LiveTask
type DownloadSubmitOptions = downloader.SubmitOptions
type TorrentMetainfo = downloader.TorrentMetainfo
type qbTorrentInfoRow = downloader.QBTorrentInfoRow

func wrapDownloaderErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, downloader.ErrValidation) {
		msg := strings.TrimPrefix(err.Error(), downloader.ErrValidation.Error()+": ")
		return fmt.Errorf("%w: %s", ErrValidation, msg)
	}
	return err
}

func NormalizeDownloadClient(dc model.DownloadClient) model.DownloadClient {
	return downloader.NormalizeClient(dc)
}

func BuildDownloadClientRPCURL(dc model.DownloadClient) string {
	return downloader.BuildRPCURL(dc)
}

func MapDownloadClientPath(dc model.DownloadClient, rawPath string) string {
	return downloader.MapPath(dc, rawPath)
}

func ProbeDownloadClientLive(ctx context.Context, raw model.DownloadClient) (ok bool, latencyMs int, serverVersion string, detail string) {
	return downloader.ProbeLive(ctx, raw)
}

func TestDownloadClientConnectivity(raw model.DownloadClient) (ok bool, latencyMs int, detail string) {
	return downloader.TestConnectivity(raw)
}

func NormalizeInfoHash(raw string) string {
	return downloader.NormalizeInfoHash(raw)
}

func ParseTorrentBytesInfo(data []byte) (TorrentMetainfo, bool) {
	return downloader.ParseTorrentBytesInfo(data)
}

func SubmitDownloadTask(
	ctx context.Context,
	rawDC model.DownloadClient,
	rel model.ReleaseCandidate,
	seriesType model.SeriesType,
	opts ...DownloadSubmitOptions,
) (SubmittedDownloadTask, error) {
	task, err := downloader.Submit(ctx, rawDC, rel, seriesType, opts...)
	return task, wrapDownloaderErr(err)
}

func QueryDownloadClientTasks(
	ctx context.Context,
	rawDC model.DownloadClient,
	tracked []model.QueueItem,
) ([]LiveDownloadTask, error) {
	tasks, err := downloader.QueryTasks(ctx, rawDC, tracked)
	return tasks, wrapDownloaderErr(err)
}

func SetDownloadTaskPaused(
	ctx context.Context,
	rawDC model.DownloadClient,
	externalID string,
	infoHash string,
	paused bool,
) error {
	return wrapDownloaderErr(downloader.SetPaused(ctx, rawDC, externalID, infoHash, paused))
}

func RemoveDownloadTask(
	ctx context.Context,
	rawDC model.DownloadClient,
	externalID string,
	infoHash string,
	deleteFiles bool,
) error {
	return wrapDownloaderErr(downloader.Remove(ctx, rawDC, externalID, infoHash, deleteFiles))
}

// TestDownloadClientConfig probes a draft download client configuration without persisting it.
// If editing an existing client and password/apiKey were left blank, stored secrets are reused.
func (s *Service) TestDownloadClientConfig(dc model.DownloadClient) (bool, int, string, string, error) {
	dc.Host = strings.TrimSpace(dc.Host)
	if dc.Host == "" {
		return false, 0, "", "", fmt.Errorf("%w: 请先填写下载客户端主机地址", ErrValidation)
	}
	if dc.ID != "" {
		s.mu.RLock()
		for _, prev := range s.state.Workspace.DownloadClients {
			if prev.ID == dc.ID {
				if dc.Password == "" && prev.Password != "" {
					dc.Password = prev.Password
				}
				if dc.APIKey == "" && prev.APIKey != "" {
					dc.APIKey = prev.APIKey
				}
				break
			}
		}
		s.mu.RUnlock()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	ok, ms, ver, detail := ProbeDownloadClientLive(ctx, dc)
	return ok, ms, ver, detail, nil
}
