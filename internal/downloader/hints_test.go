package downloader

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"testing"

	"github.com/feimao999/nastool-remake/internal/db"
)

func TestExtractMagnetAndTorrentInfoHash(t *testing.T) {
	hexHash := "0123456789abcdef0123456789abcdef01234567"
	magHex := "magnet:?xt=urn:btih:" + hexHash + "&dn=test"
	if got := ExtractMagnetInfoHash(magHex); got != hexHash {
		t.Fatalf("hex magnet hash mismatch: got %q want %q", got, hexHash)
	}

	// 32-char Base32 encoding of 20 zero bytes -> 40 hex zeros
	magB32 := "magnet:?xt=urn:btih:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&dn=zero"
	if got := ExtractMagnetInfoHash(magB32); got != "0000000000000000000000000000000000000000" {
		t.Fatalf("base32 magnet hash mismatch: got %q", got)
	}

	// Minimal bencoded .torrent file: d8:announce4:http4:infod4:name4:test6:lengthi123eee
	infoDict := []byte("d4:name4:test6:lengthi123ee")
	torrentBytes := append([]byte("d8:announce4:http4:info"), infoDict...)
	torrentBytes = append(torrentBytes, 'e')
	wantSum := sha1.Sum(infoDict)
	wantHash := hex.EncodeToString(wantSum[:])
	gotHash, err := ExtractTorrentInfoHash(torrentBytes)
	if err != nil || gotHash != wantHash {
		t.Fatalf("torrent infohash mismatch: got %q err=%v want %q", gotHash, err, wantHash)
	}
}

func TestRecordAndResolveDownloadHint(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	svc := NewService(database)
	ctx := context.Background()

	hash := "abcdef0123456789abcdef0123456789abcdef01"
	svc.RecordDownloadHint(ctx, DownloadHintInput{
		Title:      "[LoliHouse] Saikyosoubi - 06 [WebRip 1080p].mkv",
		Enclosure:  "magnet:?xt=urn:btih:" + hash,
		SourceType: "subscribe",
		SourceID:   "99",
		MediaType:  "tv",
		TMDBID:     299999,
		Season:     1,
	})

	// Exact hash resolution works even when torrent name differs completely.
	h := svc.ResolveDownloadHint(ctx, hash, "completely_different_name.mkv")
	if h == nil || h.TMDBID != 299999 || h.Season != 1 || h.MediaType != "tv" {
		t.Fatalf("expected hash hint match TMDB 299999 S1, got %+v", h)
	}

	// Fallback title resolution works when hash is missing/different.
	h2 := svc.ResolveDownloadHint(ctx, "deadbeef", "[LoliHouse] Saikyosoubi - 06 [WebRip 1080p]")
	if h2 == nil || h2.TMDBID != 299999 {
		t.Fatalf("expected title fallback hint match TMDB 299999, got %+v", h2)
	}
}
