package downloader

import (
	"crypto/sha1"
	"encoding/hex"
	"testing"

	"jumai/internal/model"
)

func TestNormalizeInfoHash(t *testing.T) {
	const hex40 = "0123456789abcdef0123456789abcdef01234567"
	if got := NormalizeInfoHash("  " + hex40 + "  "); got != hex40 {
		t.Fatalf("expected %q, got %q", hex40, got)
	}
	magnet := "magnet:?xt=urn:btih:" + hex40 + "&dn=Test"
	if got := NormalizeInfoHash(magnet); got != hex40 {
		t.Fatalf("magnet hex failed: got %q", got)
	}
	if got := NormalizeInfoHash("   "); got != "" {
		t.Fatalf("expected empty for blank input, got %q", got)
	}
	if got := NormalizeInfoHash("ABC-123"); got != "abc-123" {
		t.Fatalf("expected lowercased fallback, got %q", got)
	}
}

func TestParseTorrentBytesInfo(t *testing.T) {
	infoDict := "d6:lengthi1024e4:name8:test.mkv12:piece lengthi16384e6:pieces0:e"
	torrent := []byte("d4:info" + infoDict + "e")
	wantSum := sha1.Sum([]byte(infoDict))
	wantHash := hex.EncodeToString(wantSum[:])

	meta, ok := ParseTorrentBytesInfo(torrent)
	if !ok {
		t.Fatalf("expected valid torrent parse")
	}
	if meta.InfoHash != wantHash {
		t.Fatalf("InfoHash = %q, want %q", meta.InfoHash, wantHash)
	}
	if meta.Name != "test.mkv" || meta.TotalSize != 1024 {
		t.Fatalf("unexpected meta: %+v", meta)
	}
}

func TestNormalizeClientAndMapPath(t *testing.T) {
	dc := NormalizeClient(model.DownloadClient{
		Name:           "QB",
		Implementation: "qBittorrent",
		Host:           "https://192.168.1.10:8443/qb",
		RemotePath:     "/downloads",
		LocalPath:      "/mnt/nas/downloads",
		Tags:           []string{" tv ", "TV", "anime"},
	})
	if !dc.UseSSL || dc.Host != "192.168.1.10" || dc.Port != 8443 {
		t.Fatalf("unexpected normalized client: %+v", dc)
	}
	if len(dc.Tags) != 2 {
		t.Fatalf("expected deduplicated tags, got %v", dc.Tags)
	}
	rpcURL := BuildRPCURL(dc)
	if rpcURL == "" {
		t.Fatalf("expected non-empty RPC URL")
	}
	if got := MapPath(dc, "/downloads/Show/S01E01.mkv"); got != "/mnt/nas/downloads/Show/S01E01.mkv" {
		t.Fatalf("MapPath = %q, want %q", got, "/mnt/nas/downloads/Show/S01E01.mkv")
	}
	if got := MapPath(dc, "/other/file.mkv"); got != "/other/file.mkv" {
		t.Fatalf("unmatched MapPath = %q", got)
	}
}
