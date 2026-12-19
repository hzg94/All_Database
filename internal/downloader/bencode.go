package downloader

import (
	"bytes"
	"crypto/sha1"
	"encoding/base32"
	"encoding/hex"
	"strconv"
	"strings"

	"jumai/internal/indexer"
)

// NormalizeInfoHash normalizes a 40-char hex or 32-char Base32 BTIH into lowercase 40-char hex.
func NormalizeInfoHash(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(clean), "magnet:") {
		clean = indexer.ExtractInfoHashFromMagnet(clean)
	}
	if len(clean) == 40 {
		if _, err := hex.DecodeString(clean); err == nil {
			return strings.ToLower(clean)
		}
	}
	if len(clean) == 32 {
		dec, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(clean))
		if err == nil && len(dec) == 20 {
			return hex.EncodeToString(dec)
		}
	}
	return strings.ToLower(clean)
}

// ============================================================================
// Minimal Pure-Go Bencode Scanner for .torrent InfoHash & Metadata Extraction
// ============================================================================

type TorrentMetainfo struct {
	InfoHash  string
	Name      string
	TotalSize int64
}

// ParseTorrentBytesInfo parses a raw .torrent bencoded byte slice and extracts its exact SHA-1 info_hash, name, and byte size.
func ParseTorrentBytesInfo(data []byte) (TorrentMetainfo, bool) {
	if len(data) < 12 || data[0] != 'd' {
		return TorrentMetainfo{}, false
	}
	pos := 1
	var meta TorrentMetainfo
	foundInfo := false

	for pos < len(data) && data[pos] != 'e' {
		key, nextPos, ok := readBencodeBytes(data, pos)
		if !ok {
			return TorrentMetainfo{}, false
		}
		pos = nextPos
		if string(key) == "info" {
			valStart := pos
			infoMeta, valEnd, ok := parseBencodeInfoDict(data, pos)
			if !ok {
				return TorrentMetainfo{}, false
			}
			sum := sha1.Sum(data[valStart:valEnd])
			meta.InfoHash = hex.EncodeToString(sum[:])
			meta.Name = infoMeta.Name
			meta.TotalSize = infoMeta.TotalSize
			foundInfo = true
			pos = valEnd
		} else {
			nextVal, ok := skipBencodeValue(data, pos)
			if !ok {
				return TorrentMetainfo{}, false
			}
			pos = nextVal
		}
	}
	if !foundInfo || meta.InfoHash == "" {
		return TorrentMetainfo{}, false
	}
	return meta, true
}

func readBencodeBytes(data []byte, pos int) ([]byte, int, bool) {
	if pos >= len(data) || data[pos] < '0' || data[pos] > '9' {
		return nil, pos, false
	}
	colon := bytes.IndexByte(data[pos:], ':')
	if colon <= 0 {
		return nil, pos, false
	}
	length, err := strconv.Atoi(string(data[pos : pos+colon]))
	if err != nil || length < 0 {
		return nil, pos, false
	}
	start := pos + colon + 1
	end := start + length
	if end > len(data) {
		return nil, pos, false
	}
	return data[start:end], end, true
}

func readBencodeInt(data []byte, pos int) (int64, int, bool) {
	if pos >= len(data) || data[pos] != 'i' {
		return 0, pos, false
	}
	endIdx := bytes.IndexByte(data[pos+1:], 'e')
	if endIdx <= 0 {
		return 0, pos, false
	}
	val, err := strconv.ParseInt(string(data[pos+1:pos+1+endIdx]), 10, 64)
	if err != nil {
		return 0, pos, false
	}
	return val, pos + 1 + endIdx + 1, true
}

func skipBencodeValue(data []byte, pos int) (int, bool) {
	if pos >= len(data) {
		return pos, false
	}
	switch {
	case data[pos] == 'i':
		_, next, ok := readBencodeInt(data, pos)
		return next, ok
	case data[pos] == 'l':
		cur := pos + 1
		for cur < len(data) && data[cur] != 'e' {
			next, ok := skipBencodeValue(data, cur)
			if !ok {
				return pos, false
			}
			cur = next
		}
		if cur >= len(data) || data[cur] != 'e' {
			return pos, false
		}
		return cur + 1, true
	case data[pos] == 'd':
		cur := pos + 1
		for cur < len(data) && data[cur] != 'e' {
			_, kEnd, ok := readBencodeBytes(data, cur)
			if !ok {
				return pos, false
			}
			vEnd, ok := skipBencodeValue(data, kEnd)
			if !ok {
				return pos, false
			}
			cur = vEnd
		}
		if cur >= len(data) || data[cur] != 'e' {
			return pos, false
		}
		return cur + 1, true
	case data[pos] >= '0' && data[pos] <= '9':
		_, next, ok := readBencodeBytes(data, pos)
		return next, ok
	default:
		return pos, false
	}
}

func parseBencodeInfoDict(data []byte, pos int) (TorrentMetainfo, int, bool) {
	if pos >= len(data) || data[pos] != 'd' {
		return TorrentMetainfo{}, pos, false
	}
	cur := pos + 1
	var out TorrentMetainfo
	for cur < len(data) && data[cur] != 'e' {
		keyBytes, kEnd, ok := readBencodeBytes(data, cur)
		if !ok {
			return TorrentMetainfo{}, pos, false
		}
		key := string(keyBytes)
		switch key {
		case "name.utf-8", "name":
			if valBytes, vEnd, ok := readBencodeBytes(data, kEnd); ok {
				if key == "name.utf-8" || out.Name == "" {
					out.Name = strings.TrimSpace(string(valBytes))
				}
				cur = vEnd
				continue
			}
		case "length":
			if length, vEnd, ok := readBencodeInt(data, kEnd); ok {
				out.TotalSize += length
				cur = vEnd
				continue
			}
		case "files":
			if curFilesSize, vEnd, ok := parseBencodeFilesList(data, kEnd); ok {
				out.TotalSize += curFilesSize
				cur = vEnd
				continue
			}
		}
		vEnd, ok := skipBencodeValue(data, kEnd)
		if !ok {
			return TorrentMetainfo{}, pos, false
		}
		cur = vEnd
	}
	if cur >= len(data) || data[cur] != 'e' {
		return TorrentMetainfo{}, pos, false
	}
	return out, cur + 1, true
}

func parseBencodeFilesList(data []byte, pos int) (int64, int, bool) {
	if pos >= len(data) || data[pos] != 'l' {
		return 0, pos, false
	}
	cur := pos + 1
	var total int64
	for cur < len(data) && data[cur] != 'e' {
		if data[cur] != 'd' {
			next, ok := skipBencodeValue(data, cur)
			if !ok {
				return 0, pos, false
			}
			cur = next
			continue
		}
		dCur := cur + 1
		for dCur < len(data) && data[dCur] != 'e' {
			kBytes, kEnd, ok := readBencodeBytes(data, dCur)
			if !ok {
				return 0, pos, false
			}
			if string(kBytes) == "length" {
				if ln, vEnd, ok := readBencodeInt(data, kEnd); ok {
					total += ln
					dCur = vEnd
					continue
				}
			}
			vEnd, ok := skipBencodeValue(data, kEnd)
			if !ok {
				return 0, pos, false
			}
			dCur = vEnd
		}
		if dCur >= len(data) || data[dCur] != 'e' {
			return 0, pos, false
		}
		cur = dCur + 1
	}
	if cur >= len(data) || data[cur] != 'e' {
		return 0, pos, false
	}
	return total, cur + 1, true
}

// ============================================================================
// Redirect-Safe .torrent / .nzb Fetcher (Intercepts Prowlarr/Jackett magnet: 302)
// ============================================================================
