package downloader

import (
	"bytes"
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	reMagnetBTIH = regexp.MustCompile(`(?i)xt=urn:btih:([a-z0-9]{32,40})`)
	reVideoExt   = regexp.MustCompile(`(?i)\.(mkv|mp4|avi|ts|m2ts|mov|wmv|flv|webm|rmvb|iso)$`)
)

// ExtractMagnetInfoHash extracts the 40-char lowercase hex BitTorrent v1 InfoHash from a magnet URI.
// Supports both 40-char hex and 32-char Base32 encodings.
func ExtractMagnetInfoHash(rawURL string) string {
	m := reMagnetBTIH.FindStringSubmatch(strings.TrimSpace(rawURL))
	if len(m) != 2 {
		return ""
	}
	token := strings.TrimSpace(m[1])
	if len(token) == 40 {
		if _, err := hex.DecodeString(token); err == nil {
			return strings.ToLower(token)
		}
	}
	if len(token) == 32 {
		dec, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(token))
		if err == nil && len(dec) == 20 {
			return hex.EncodeToString(dec)
		}
	}
	return ""
}

// ExtractTorrentInfoHash computes the BitTorrent v1 InfoHash (SHA-1 of the raw bencoded "info" dict).
func ExtractTorrentInfoHash(data []byte) (string, error) {
	if len(data) < 2 || data[0] != 'd' {
		return "", errors.New("not a bencoded dictionary")
	}
	pos := 1
	for pos < len(data) && data[pos] != 'e' {
		key, nextPos, err := readBencodeBytes(data, pos)
		if err != nil {
			return "", err
		}
		valStart := nextPos
		valEnd, err := skipBencodeValue(data, valStart)
		if err != nil {
			return "", err
		}
		if string(key) == "info" {
			sum := sha1.Sum(data[valStart:valEnd])
			return hex.EncodeToString(sum[:]), nil
		}
		pos = valEnd
	}
	return "", errors.New("info dictionary not found")
}

func readBencodeBytes(data []byte, pos int) ([]byte, int, error) {
	colon := bytes.IndexByte(data[pos:], ':')
	if colon <= 0 {
		return nil, pos, errors.New("invalid bencode string length")
	}
	n, err := strconv.Atoi(string(data[pos : pos+colon]))
	if err != nil || n < 0 {
		return nil, pos, errors.New("invalid bencode string length number")
	}
	start := pos + colon + 1
	end := start + n
	if end > len(data) {
		return nil, pos, errors.New("bencode string out of bounds")
	}
	return data[start:end], end, nil
}

func skipBencodeValue(data []byte, pos int) (int, error) {
	if pos >= len(data) {
		return pos, errors.New("unexpected end of bencode data")
	}
	switch data[pos] {
	case 'i':
		end := bytes.IndexByte(data[pos+1:], 'e')
		if end < 0 {
			return pos, errors.New("unterminated bencode integer")
		}
		return pos + 1 + end + 1, nil
	case 'l':
		p := pos + 1
		for p < len(data) && data[p] != 'e' {
			var err error
			p, err = skipBencodeValue(data, p)
			if err != nil {
				return p, err
			}
		}
		if p >= len(data) {
			return p, errors.New("unterminated bencode list")
		}
		return p + 1, nil
	case 'd':
		p := pos + 1
		for p < len(data) && data[p] != 'e' {
			var err error
			_, p, err = readBencodeBytes(data, p)
			if err != nil {
				return p, err
			}
			p, err = skipBencodeValue(data, p)
			if err != nil {
				return p, err
			}
		}
		if p >= len(data) {
			return p, errors.New("unterminated bencode dict")
		}
		return p + 1, nil
	default:
		if data[pos] >= '0' && data[pos] <= '9' {
			_, end, err := readBencodeBytes(data, pos)
			return end, err
		}
		return pos, errors.New("unexpected bencode token")
	}
}

// FetchTorrentInfoHash resolves the InfoHash from either a magnet link or an HTTP(S) .torrent URL.
// Best-effort: returns "" on any network/format error so pushing a torrent is never blocked.
func FetchTorrentInfoHash(ctx context.Context, rawURL, proxyURL string) string {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return ""
	}
	if h := ExtractMagnetInfoHash(u); h != "" {
		return h
	}
	lower := strings.ToLower(u)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return ""
	}

	reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	transport := &http.Transport{
		DialContext: (&net.Dialer{Timeout: 4 * time.Second}).DialContext,
	}
	if strings.TrimSpace(proxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(proxyURL)); err == nil {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	client := &http.Client{Timeout: 6 * time.Second, Transport: transport}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Nastool-Remake/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || len(body) == 0 {
		return ""
	}
	hash, err := ExtractTorrentInfoHash(body)
	if err != nil {
		return ""
	}
	return hash
}

// NormalizeHintTitle produces a punctuation-insensitive lowercase key for fallback title matching.
func NormalizeHintTitle(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = filepath.Base(strings.ReplaceAll(s, "\\", "/"))
	s = reVideoExt.ReplaceAllString(s, "")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Han, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// RecordDownloadHint stores the mapping between a pushed torrent (hash/title/enclosure) and its known TMDB ID.
func (s *Service) RecordDownloadHint(ctx context.Context, input DownloadHintInput) {
	if s == nil || s.db == nil || input.TMDBID <= 0 {
		return
	}
	enc := strings.TrimSpace(input.Enclosure)
	hash := FetchTorrentInfoHash(ctx, enc, input.ProxyURL)
	titleRaw := strings.TrimSpace(input.Title)
	titleNorm := NormalizeHintTitle(titleRaw)
	if hash == "" && titleNorm == "" {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, _ = s.db.SQL().ExecContext(ctx, `
INSERT INTO download_hints (info_hash, title_norm, title_raw, enclosure, source_type, source_id, media_type, tmdb_id, season, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		hash, titleNorm, titleRaw, enc,
		strings.TrimSpace(input.SourceType),
		strings.TrimSpace(input.SourceID),
		strings.TrimSpace(input.MediaType),
		input.TMDBID,
		input.Season,
		now,
	)
	// Keep table compact (retain latest 2000 hints).
	_, _ = s.db.SQL().ExecContext(ctx, `
DELETE FROM download_hints
WHERE id NOT IN (SELECT id FROM download_hints ORDER BY id DESC LIMIT 2000)`)
}

// ResolveDownloadHint looks up the originating subscription/TMDB hint for a completed torrent.
// Priority: exact InfoHash match -> normalized title match. If the originating subscription still exists,
// its latest TMDB ID & season are returned so user edits after pushing take effect immediately.
func (s *Service) ResolveDownloadHint(ctx context.Context, infoHash, torrentName string) *DownloadHint {
	if s == nil || s.db == nil {
		return nil
	}
	h := strings.ToLower(strings.TrimSpace(infoHash))
	var out DownloadHint
	found := false

	if h != "" {
		err := s.db.SQL().QueryRowContext(ctx, `
SELECT info_hash, title_raw, source_type, source_id, media_type, tmdb_id, season
FROM download_hints
WHERE info_hash = ? AND tmdb_id > 0
ORDER BY id DESC LIMIT 1`, h).Scan(
			&out.InfoHash, &out.TitleRaw, &out.SourceType, &out.SourceID, &out.MediaType, &out.TMDBID, &out.Season,
		)
		if err == nil && out.TMDBID > 0 {
			found = true
		}
	}

	if !found {
		tNorm := NormalizeHintTitle(torrentName)
		if tNorm != "" {
			err := s.db.SQL().QueryRowContext(ctx, `
SELECT info_hash, title_raw, source_type, source_id, media_type, tmdb_id, season
FROM download_hints
WHERE title_norm = ? AND tmdb_id > 0
ORDER BY id DESC LIMIT 1`, tNorm).Scan(
				&out.InfoHash, &out.TitleRaw, &out.SourceType, &out.SourceID, &out.MediaType, &out.TMDBID, &out.Season,
			)
			if err == nil && out.TMDBID > 0 {
				found = true
			}
		}
	}

	if !found {
		return nil
	}

	// Refresh TMDB ID & season from the live subscription when it still exists.
	switch out.SourceType {
	case "subscribe":
		if id, err := strconv.ParseInt(out.SourceID, 10, 64); err == nil && id > 0 {
			var liveType string
			var liveTMDB, liveSeason int
			err := s.db.SQL().QueryRowContext(ctx,
				`SELECT media_type, tmdb_id, season FROM media_subscriptions WHERE id = ?`, id,
			).Scan(&liveType, &liveTMDB, &liveSeason)
			if err == nil && liveTMDB > 0 {
				out.TMDBID = liveTMDB
				if liveType != "" {
					out.MediaType = liveType
				}
				if liveSeason > 0 {
					out.Season = liveSeason
				}
			}
		}
	case "mikan":
		if out.SourceID != "" {
			var liveTMDB, liveSeason int
			err := s.db.SQL().QueryRowContext(ctx,
				`SELECT tmdb_id, season FROM mikan_subscriptions WHERE id = ?`, out.SourceID,
			).Scan(&liveTMDB, &liveSeason)
			if err == nil && !errors.Is(err, sql.ErrNoRows) && liveTMDB > 0 {
				out.TMDBID = liveTMDB
				if liveSeason > 0 {
					out.Season = liveSeason
				}
			}
		}
	}
	return &out
}
