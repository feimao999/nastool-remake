package transfer

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/feimao999/nastool-remake/internal/recognizer"
)

var mediaExts = map[string]struct{}{
	".mp4": {}, ".mkv": {}, ".ts": {}, ".iso": {}, ".rmvb": {},
	".avi": {}, ".mov": {}, ".mpeg": {}, ".mpg": {}, ".wmv": {},
	".3gp": {}, ".asf": {}, ".m4v": {}, ".flv": {}, ".m2ts": {},
	".strm": {}, ".tp": {}, ".f4v": {},
}

var subtitleExts = map[string]struct{}{
	".srt": {}, ".ass": {}, ".ssa": {}, ".vtt": {}, ".sub": {}, ".sup": {},
}

var (
	peripheralNameRe = regexp.MustCompile(`(?i)(?:(?:^|[\s._\-\[\(【（])(?:NCOP|NCED|Creditless[\s._\-]*(?:OP|ED))\s*\d*(?:v\d+)?(?:$|[\s._\-\]\)】）])|[\[【(]\s*(?:PV|CM|Spot|Menu|BD[\s._\-]*Menu|Preview|Web[\s._\-]*Preview|Trailer|Teaser|Sample)\s*\d*(?:v\d+)?\s*[\]】)]|\s-\s*(?:NCOP|NCED|PV|CM|Menu|BD[\s._\-]*Menu|Preview|Web[\s._\-]*Preview|Trailer|Teaser|Sample)\s*\d*(?:v\d+)?(?:$|[\s\[【(._])|^(?:NCOP|NCED|PV|CM|Menu|BD[\s._\-]*Menu|Preview|Trailer|Teaser|Sample)\s*\d*(?:v\d+)?$)`)
	peripheralDirRe  = regexp.MustCompile(`(?i)^(?:NCOPs?|NCEDs?|Menus?|BD[\s._\-]*Menus?|PVs?|CMs?|Trailers?|Previews?)$`)
	ovaSpecialNameRe = regexp.MustCompile(`(?i)(?:(?:^|[\s._\-\[\(【（])(?:OVA|OAD|OAV)\s*\d*(?:v\d+)?(?:$|[\s._\-\]\)】）])|(?:^|[\s._\-\[\(【（])(?:SP|Special|Specials)\s*\d+(?:v\d+)?(?:$|[\s._\-\]\)】）])|[\[【(]\s*(?:(?:SP|Special|Specials|Visual[\s._\-]*Commentary)(?:[\s._\-\d][^\]】)]*)?|(?:特别篇|特別篇|特典|映像特典|特典映像|番外|番外篇|小剧场|ミニアニメ)[^\]】)]*)[\]】)]|\s-\s*(?:OVA|OAD|OAV|SP|Special|特别篇|特別篇|特典|番外|Visual[\s._\-]*Commentary)\s*\d*(?:v\d+)?(?:$|[\s\[【(._])|\bS0+E\d{1,3}\b|(?:^|[\s._\-\[\(【（])(?:特别篇|特別篇|特典映像|映像特典|番外篇?)(?:$|[\s._\-\]\)】）\d]))`)
	ovaSpecialDirRe  = regexp.MustCompile(`(?i)^(?:SPs?|Specials?|OVAs?|OADs?|OAVs?|特典|映像特典|Season[\s._\-]*0+|S0+)$`)
	bonusHintRe      = regexp.MustCompile(`(?i)(?:CDs?|OST|Soundtrack|Radio|Drama|Scans?|Booklets?|SPs?|Specials?|Menus?|BDMV|\.(?:flac|wav|ape|cue|mka|tak|tta|png|jpg|webp|pdf|zip|rar|7z)$)`)
	mediaRevisionRe  = regexp.MustCompile(`(?i)(?:[\[【]\s*\d{1,4}\s*v([2-9])(?:\s*(?:END|FIN))?\s*[\]】]|\s-\s*\d{1,4}\s*v([2-9])(?:\s|[\[【(._]|$)|\bS\d{1,2}E\d{1,4}v([2-9])\b|\bEP?\d{1,4}v([2-9])\b|第\s*\d{1,4}\s*(?:v([2-9])\s*[话話集]|[话話集]\s*v([2-9]))|[\[【(]\s*v([2-9])\s*[\]】)]|\s-\s*v([2-9])(?:\.[a-z0-9]{2,4}$|$))`)
	emptyTokenClean  = regexp.MustCompile(`[-_\s.]*\x00EMPTY`)
	multiSpaceClean  = regexp.MustCompile(`\s{2,}`)
	trailingSepClean = regexp.MustCompile(`[\s.\-_]+$`)
)

// IsMediaFile checks whether a path has a supported video extension and is not an incomplete download.
func IsMediaFile(path string) bool {
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".!qb") || strings.HasSuffix(lower, ".part") || strings.HasSuffix(lower, ".tmp") {
		return false
	}
	_, ok := mediaExts[strings.ToLower(filepath.Ext(lower))]
	return ok
}

// IsSubtitleFile checks whether a path is a supported subtitle file.
func IsSubtitleFile(path string) bool {
	_, ok := subtitleExts[strings.ToLower(filepath.Ext(strings.ToLower(path)))]
	return ok
}

// IsPeripheralExtra returns true for NCOP/NCED/PV/CM/Trailer/Menu bonus clips skipped in collection transfers.
func IsPeripheralExtra(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	parent := filepath.Base(filepath.Dir(path))
	if parent != "" && parent != "." && peripheralDirRe.MatchString(parent) {
		return true
	}
	return peripheralNameRe.MatchString(stem)
}

// IsOVAOrSpecialHint checks both the actual video path and an optional original RSS/Mikan title hint
// for OVA/OAD/SP/特别篇 markers.
func IsOVAOrSpecialHint(path, titleHint string, parsed recognizer.ParsedMeta) bool {
	if IsOVAOrSpecialVideo(path, parsed) {
		return true
	}
	if strings.TrimSpace(titleHint) != "" && ovaSpecialNameRe.MatchString(titleHint) {
		return true
	}
	return false
}

// IsOVAOrSpecialVideo returns true for OVA/OAD/SP/特典/番外/S00 videos (excluding peripheral NCOP/PV/CM/Menu)
// that should be placed under {ShowRoot}/Specials/{OriginalFilename}.
func IsOVAOrSpecialVideo(path string, parsed recognizer.ParsedMeta) bool {
	if strings.TrimSpace(path) == "" || IsPeripheralExtra(path) {
		return false
	}
	if parsed.IsSpecial || (parsed.Season != nil && *parsed.Season == 0) {
		return true
	}
	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	parent := filepath.Base(filepath.Dir(path))
	if parent != "" && parent != "." && ovaSpecialDirRe.MatchString(parent) {
		return true
	}
	return ovaSpecialNameRe.MatchString(stem)
}

// ExtractMediaRevisionTag extracts episode revision suffix (e.g. "v2", "v3") from a source media filename.
// Regular v1 filenames return an empty string.
func ExtractMediaRevisionTag(fileName string) string {
	base := strings.TrimSpace(filepath.Base(strings.TrimSpace(fileName)))
	if base == "" || base == "." {
		return ""
	}
	maxVer := 1
	for _, m := range mediaRevisionRe.FindAllStringSubmatch(base, -1) {
		for _, g := range m[1:] {
			if n, err := strconv.Atoi(g); err == nil && n > maxVer {
				maxVer = n
			}
		}
	}
	if maxVer >= 2 {
		return fmt.Sprintf("v%d", maxVer)
	}
	return ""
}

// AppendRevisionTag appends " - v2"/" - v3" to a destination stem when the source filename carries a revision tag,
// keeping revised releases alongside the original episode instead of getting skipped or overwriting v1.
func AppendRevisionTag(destNoExt, srcFileName string) string {
	revTag := ExtractMediaRevisionTag(srcFileName)
	if revTag == "" || strings.TrimSpace(destNoExt) == "" {
		return destNoExt
	}
	suffix := " - " + revTag
	if strings.HasSuffix(strings.ToLower(destNoExt), strings.ToLower(suffix)) {
		return destNoExt
	}
	return destNoExt + suffix
}

// NormalizeMode validates a transfer mode with a safe fallback.
func NormalizeMode(m Mode) Mode {
	switch Mode(strings.ToLower(strings.TrimSpace(string(m)))) {
	case ModeSoftlink:
		return ModeSoftlink
	case ModeCopy:
		return ModeCopy
	case ModeMove:
		return ModeMove
	default:
		return ModeLink
	}
}

// FormatRelativeDest renders a template relative path (without extension) from parsed + TMDB info.
func FormatRelativeDest(format string, parsed recognizer.ParsedMeta, info *recognizer.TMDBInfo, isTV bool) string {
	if strings.TrimSpace(format) == "" {
		if isTV {
			format = DefaultTVFormat
		} else {
			format = DefaultMovieFormat
		}
	}

	title := parsed.Title
	origTitle := parsed.OriginalTitle
	enTitle := parsed.EnTitle
	year := parsed.Year
	imdbID := ""
	tmdbID := ""
	rating := ""
	ratingShort := ""
	ratingLong := ""
	epTitle := ""
	seasonNum := parsed.SeasonNumber()

	if info != nil {
		if info.Title != "" {
			title = info.Title
		}
		if info.OriginalTitle != "" {
			origTitle = info.OriginalTitle
		}
		if info.EnTitle != "" {
			enTitle = info.EnTitle
		}
		if info.Year != "" {
			year = info.Year
		}
		if info.IMDBID != "" {
			imdbID = info.IMDBID
		}
		if info.ID > 0 {
			tmdbID = strconv.Itoa(info.ID)
		}
		if info.VoteAverage > 0 {
			rating = fmt.Sprintf("%.1f", info.VoteAverage)
			rFloor := int(info.VoteAverage)
			ratingShort = strconv.Itoa(rFloor)
			ratingLong = fmt.Sprintf("%d-%d", rFloor, rFloor+1)
		}
		epTitle = info.EpisodeTitle
		if parsed.Season == nil && info.SeasonNumber > 0 {
			seasonNum = info.SeasonNumber
		}
	}

	decadeShort := ""
	decadeLong := ""
	if y, err := strconv.Atoi(year); err == nil && y >= 1900 {
		dec := (y / 10) * 10
		decadeShort = fmt.Sprintf("%ds", dec)
		decadeLong = fmt.Sprintf("%d-%d", dec, dec+9)
	}

	seasonStr := strconv.Itoa(seasonNum)
	epPadded := formatEpisodesPadded(parsed.Episodes)
	epPlain := formatEpisodesPlain(parsed.Episodes)
	seasonEp := fmt.Sprintf("S%02d", seasonNum)
	if epPadded != "" {
		seasonEp += "E" + strings.ReplaceAll(epPadded, "-", "-E")
	}

	const sentinel = "\x00EMPTY"
	val := func(s string) string {
		s = sanitizeSegment(s)
		if s == "" {
			return sentinel
		}
		return s
	}

	replacements := map[string]string{
		"{title}":          val(title),
		"{en_title}":       val(enTitle),
		"{original_title}": val(origTitle),
		"{original_name}":  val(parsed.RawName),
		"{rev_name}":       val(parsed.RevName),
		"{name}":           val(title),
		"{year}":           val(year),
		"{decade_short}":   val(decadeShort),
		"{decade_long}":    val(decadeLong),
		"{edition}":        val(strings.TrimSpace(parsed.Source + " " + parsed.Effect)),
		"{videoFormat}":    val(parsed.Resolution),
		"{releaseGroup}":   val(parsed.ReleaseGroup),
		"{effect}":         val(parsed.Effect),
		"{videoCodec}":     val(parsed.VideoCodec),
		"{audioCodec}":     val(parsed.AudioCodec),
		"{tmdbid}":         val(tmdbID),
		"{imdbid}":         val(imdbID),
		"{rating}":         val(rating),
		"{rating_short}":   val(ratingShort),
		"{rating_long}":    val(ratingLong),
		"{season}":         val(seasonStr),
		"{episode}":        val(epPlain),
		"{episode_title}":  val(epTitle),
		"{season_episode}": val(seasonEp),
		"{part}":           val(parsed.Part),
	}

	rendered := format
	if epPlain == "" {
		// Prevent dangling Chinese episode wrappers like "第集" when episode number is absent.
		for _, emptyEpWrapper := range []string{
			"第{episode}集", "第 {episode} 集",
			"第{episode}话", "第 {episode} 话",
			"第{episode}話", "第 {episode} 話",
		} {
			rendered = strings.ReplaceAll(rendered, emptyEpWrapper, sentinel)
		}
	}
	for k, v := range replacements {
		rendered = strings.ReplaceAll(rendered, k, v)
	}

	segments := strings.Split(rendered, "/")
	var cleanSegments []string
	for _, seg := range segments {
		s := emptyTokenClean.ReplaceAllString(seg, "")
		s = strings.ReplaceAll(s, sentinel, "")
		s = strings.ReplaceAll(s, "()", "")
		s = strings.ReplaceAll(s, "[]", "")
		s = multiSpaceClean.ReplaceAllString(s, " ")
		s = trailingSepClean.ReplaceAllString(strings.TrimSpace(s), "")
		s = strings.TrimLeft(s, ".-_ ")
		s = sanitizeSegment(s)
		if s != "" {
			cleanSegments = append(cleanSegments, s)
		}
	}
	if len(cleanSegments) == 0 {
		fallback := sanitizeSegment(title)
		if fallback == "" {
			fallback = sanitizeSegment(parsed.RawName)
		}
		return fallback
	}
	return filepath.Join(cleanSegments...)
}

func formatEpisodesPadded(eps []int) string {
	if len(eps) == 0 {
		return ""
	}
	if len(eps) == 1 {
		return fmt.Sprintf("%02d", eps[0])
	}
	return fmt.Sprintf("%02d-%02d", eps[0], eps[len(eps)-1])
}

func formatEpisodesPlain(eps []int) string {
	if len(eps) == 0 {
		return ""
	}
	if len(eps) == 1 {
		return strconv.Itoa(eps[0])
	}
	return fmt.Sprintf("%d-%d", eps[0], eps[len(eps)-1])
}

func sanitizeSegment(s string) string {
	replacer := strings.NewReplacer(
		"<", "",
		">", "",
		":", "：",
		"\"", "",
		"/", " ",
		"\\", " ",
		"|", " ",
		"?", "",
		"*", "",
	)
	out := replacer.Replace(strings.TrimSpace(s))
	return strings.TrimRight(out, ". ")
}

// TransferFile places src at dst using mode and overwrite policy.
// Returns (transferred, skipped, error).
func TransferFile(src, dst string, mode Mode, overwrite OverwriteMode) (bool, bool, error) {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return false, false, err
	}
	if srcInfo.IsDir() {
		return false, false, fmt.Errorf("source is a directory: %s", src)
	}

	if absSrc, err1 := filepath.Abs(src); err1 == nil {
		if absDst, err2 := filepath.Abs(dst); err2 == nil && absSrc == absDst {
			return false, true, nil
		}
	}

	if dstInfo, err := os.Lstat(dst); err == nil {
		switch overwrite {
		case OverwriteAlways:
			_ = os.Remove(dst)
		case OverwriteSize:
			if srcInfo.Size() > dstInfo.Size() {
				_ = os.Remove(dst)
			} else {
				return false, true, nil
			}
		default: // never
			return false, true, nil
		}
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false, false, err
	}

	switch NormalizeMode(mode) {
	case ModeLink:
		if err := os.Link(src, dst); err != nil {
			return false, false, fmt.Errorf("硬链接失败（跨分区或文件系统不支持请改用复制/移动）: %w", err)
		}
		return true, false, nil
	case ModeSoftlink:
		if err := os.Symlink(src, dst); err != nil {
			return false, false, fmt.Errorf("软链接失败: %w", err)
		}
		return true, false, nil
	case ModeCopy:
		if err := copyFileAtomic(src, dst); err != nil {
			return false, false, err
		}
		return true, false, nil
	case ModeMove:
		if err := os.Rename(src, dst); err != nil {
			// Cross-device EXDEV fallback: copy atomically then delete source.
			if copyErr := copyFileAtomic(src, dst); copyErr != nil {
				return false, false, copyErr
			}
			if rmErr := os.Remove(src); rmErr != nil {
				return true, false, rmErr
			}
		}
		return true, false, nil
	default:
		return false, false, fmt.Errorf("unsupported mode: %s", mode)
	}
}

// TransferMatchingSubtitles transfers sibling subtitle files sharing the source video basename.
func TransferMatchingSubtitles(srcVideo, dstVideo string, mode Mode, overwrite OverwriteMode) {
	srcDir := filepath.Dir(srcVideo)
	srcStem := strings.TrimSuffix(filepath.Base(srcVideo), filepath.Ext(srcVideo))
	dstDir := filepath.Dir(dstVideo)
	dstStem := strings.TrimSuffix(filepath.Base(dstVideo), filepath.Ext(dstVideo))

	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return
	}
	subMode := NormalizeMode(mode)
	if subMode == ModeLink {
		// Copy small subtitles cleanly across any filesystem boundary, or link directly.
		subMode = ModeCopy
	}

	lowerStem := strings.ToLower(srcStem)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !IsSubtitleFile(name) {
			continue
		}
		ext := filepath.Ext(name)
		baseNoExt := strings.TrimSuffix(name, ext)
		lowerBase := strings.ToLower(baseNoExt)
		if lowerBase != lowerStem && !strings.HasPrefix(lowerBase, lowerStem+".") && !strings.HasPrefix(lowerBase, lowerStem+"_") {
			continue
		}
		suffix := baseNoExt[len(srcStem):]
		dstSub := filepath.Join(dstDir, dstStem+suffix+ext)
		_, _, _ = TransferFile(filepath.Join(srcDir, name), dstSub, subMode, overwrite)
	}
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	tmp := dst + ".nastool.tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = out.Close()
			_ = os.Remove(tmp)
		}
	}()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}
