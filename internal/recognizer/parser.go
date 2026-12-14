package recognizer

import (
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	videoExtStripRe     = regexp.MustCompile(`(?i)\.(mp4|mkv|ts|iso|rmvb|avi|mov|mpeg|mpg|wmv|3gp|asf|m4v|flv|m2ts|strm|tp|f4v)$`)
	crc32Re             = regexp.MustCompile(`(?i)[\[\(][0-9a-f]{8}[\]\)]`)
	cnBracketRe         = regexp.MustCompile(`【[^】]*】`)
	squareBracketRe     = regexp.MustCompile(`\[[^\]]*\]`)
	parenBracketRe      = regexp.MustCompile(`\([^)]*\)`)
	trailingGroupRe     = regexp.MustCompile(`-([A-Za-z0-9_]{2,20})(?:@[A-Za-z0-9_]+)?$`)
	leadingBracketGrpRe = regexp.MustCompile(`^\s*[\[【]([^\]】]{2,40})[\]】]`)

	animeCNBracketRe  = regexp.MustCompile(`【[+0-9A-Za-z\-一-龥]+】\s*【`)
	animeEnBracketRe  = regexp.MustCompile(`\[[+0-9A-Za-z_\-\s.]+\]\s*\[`)
	animeDashEpRe     = regexp.MustCompile(`\s+-\s+\d{1,4}(?:v[2-9])?(?:\s|[\[【(]|$)`)
	specialTagRe      = regexp.MustCompile(`(?i)(?:^|[\s._\[【(])(OVA|OAD|SP|Special|NCOP|NCED|特典|番外)(?:[\s._\]】)0-9]|$)`)
	theatricalMovieRe = regexp.MustCompile(`(?i)(?:剧场版|劇場版|The Movie|Movie\s*\d{1,2}|M\d{1,2}\b)`)

	seasonEpRangeRe = regexp.MustCompile(`(?i)\bS(\d{1,2})E(\d{1,4})(?:\s*[-~]\s*E?(\d{1,4}))?(?:v([2-9]))?\b`)
	seasonOnlyRe    = regexp.MustCompile(`(?i)\b(?:S(\d{1,2})|Season\s*(\d{1,2}))\b`)
	ordinalSeasonRe = regexp.MustCompile(`(?i)\b(\d{1,2})(?:st|nd|rd|th)\s+Season\b`)
	cnSeasonRe      = regexp.MustCompile(`第\s*([0-9一二三四五六七八九十]+)\s*季`)
	cnSeasonAllRe   = regexp.MustCompile(`(?:[全共]\s*([0-9一二三四五六七八九十]+)\s*季|([0-9一二三四五六七八九十]+)\s*季\s*全)`)

	epRangeRe      = regexp.MustCompile(`(?i)\bEP?(\d{1,4})\s*[-~]\s*EP?(\d{1,4})(?:v([2-9]))?\b`)
	epSingleRe     = regexp.MustCompile(`(?i)\b(?:EP?|Episode\s*)(\d{1,4})(?:v([2-9]))?\b`)
	cnEpRe         = regexp.MustCompile(`第\s*([0-9一二三四五六七八九十百零]+)(?:\s*(?:[-~到至]\s*第?\s*([0-9一二三四五六七八九十百零]+)))?\s*[集话話期]`)
	animeBracketEp = regexp.MustCompile(`[\[【]\s*(\d{1,4})(?:v([2-9]))?(?:\s*(?:END|FIN))?\s*[\]】]`)
	animeDashNumRe = regexp.MustCompile(`\s-\s(\d{1,4})(?:v([2-9]))?(?:\s|[\[【(]|$)`)
	revisionRe     = regexp.MustCompile(`(?i)(?:v([2-9])\b|[\[\(]v([2-9])[\]\)])`)
	partRe         = regexp.MustCompile(`(?i)\b(CD\d{1,2}|Part\s*\d{1,2}|Disc\s*\d{1,2})\b`)

	yearRe       = regexp.MustCompile(`(?:^|[\s.\[\(【])((?:19\d{2}|20\d{2}))(?:$|[\s.\]\)】])`)
	resolutionRe = regexp.MustCompile(`(?i)\b(4K|2160p|1080p|1080i|720p|576p|480p)\b|\[4k\]`)
	sourceRe     = regexp.MustCompile(`(?i)\b(UHD\s*Blu-?Ray|Blu-?Ray|BD-?Rip|BDRip|REMUX|WEB-?DL|WEBRip|HDTV|DVDRip|DVD)\b`)
	videoCodecRe = regexp.MustCompile(`(?i)\b(H\.?265|x265|HEVC|H\.?264|x264|AVC|AV1|VP9|MPEG-?2)\b`)
	audioCodecRe = regexp.MustCompile(`(?i)\b(DTS-HD(?:\s*MA)?|TrueHD|Atmos|DDP\d?\.?\d?|EAC3|AC3|FLAC|AAC|DTS|LPCM)\b`)
	effectRe     = regexp.MustCompile(`(?i)\b(Dolby\s*Vision|DoVi|DV|HDR10\+|HDR10|HDR|HLG|10bit|8bit|SDR)\b`)

	noiseTokenRe = regexp.MustCompile(`(?i)\b(Complete|Repack|Proper|Extended|Unrated|Director'?s\s*Cut|Theatrical|IMAX|REMASTERED|INTERNAL|CHS|CHT|BIG5|GB|JP|ENG|SUB|DUB|Baha|B-Global|Bilibili|CR|NF|AMZN|DSNP|ATVP)\b`)
	edgePunctRe  = regexp.MustCompile(`^[\s.\-_+/:~【】\[\]()]+|[\s.\-_+/:~【】\[\]()]+$`)
	multiSpaceRe = regexp.MustCompile(`\s{2,}`)
	bareNumRe    = regexp.MustCompile(`^\d{1,4}(?:v[2-9])?$`)
)

// IsAnimeTitle detects anime/fansub release naming conventions.
func IsAnimeTitle(title string) bool {
	if animeCNBracketRe.MatchString(title) || animeEnBracketRe.MatchString(title) || animeDashEpRe.MatchString(title) {
		return true
	}
	lower := strings.ToLower(title)
	for _, kw := range []string{"raws", "sub", "字幕组", "字幕社", "压制组", "月番", "新番", "日漫", "國漫", "国漫"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

const slashTitleSentinel = "\x00TITLE_SLASH\x00"

// ParseFilename extracts structured media metadata from a file path, filename, or torrent title.
func ParseFilename(input string, words []CustomWord) ParsedMeta {
	cleanPath := strings.ReplaceAll(strings.TrimSpace(input), "\\", "/")
	cleanPath = strings.ReplaceAll(cleanPath, " / ", slashTitleSentinel)
	base := strings.ReplaceAll(filepath.Base(cleanPath), slashTitleSentinel, " / ")
	parent := strings.ReplaceAll(filepath.Base(filepath.Dir(cleanPath)), slashTitleSentinel, " / ")
	if parent == "." || parent == "/" {
		parent = ""
	}

	rawStem := videoExtStripRe.ReplaceAllString(base, "")
	revName, applied := ApplyCustomWords(rawStem, words)

	// Normalize fansub `[4k]` / `[TV01]` hints before token scanning.
	normalized := strings.ReplaceAll(revName, "【", "[")
	normalized = strings.ReplaceAll(normalized, "】", "]")
	normalized = strings.ReplaceAll(normalized, "[4k]", "2160p")
	normalized = strings.ReplaceAll(normalized, "[4K]", "2160p")

	meta := ParsedMeta{
		RawName:      rawStem,
		RevName:      revName,
		Type:         MediaTypeMovie,
		IsAnime:      IsAnimeTitle(revName) || IsAnimeTitle(parent),
		AppliedWords: applied,
	}

	// Extract release group from leading bracket or trailing `-Group`.
	if m := leadingBracketGrpRe.FindStringSubmatch(revName); len(m) > 1 && !bareNumRe.MatchString(strings.TrimSpace(m[1])) {
		meta.ReleaseGroup = strings.TrimSpace(m[1])
	} else if m := trailingGroupRe.FindStringSubmatch(normalized); len(m) > 1 {
		meta.ReleaseGroup = strings.TrimSpace(m[1])
	}

	// Extract technical attributes.
	if m := resolutionRe.FindStringSubmatch(normalized); len(m) > 0 {
		res := strings.ToUpper(m[1])
		if res == "" || res == "4K" {
			res = "2160p"
		} else {
			res = strings.ToLower(res)
		}
		meta.Resolution = res
	}
	if m := sourceRe.FindStringSubmatch(normalized); len(m) > 1 {
		meta.Source = strings.ReplaceAll(m[1], " ", "")
	}
	if m := videoCodecRe.FindStringSubmatch(normalized); len(m) > 1 {
		meta.VideoCodec = strings.ToUpper(strings.ReplaceAll(m[1], ".", ""))
	}
	if m := audioCodecRe.FindStringSubmatch(normalized); len(m) > 1 {
		meta.AudioCodec = strings.ToUpper(strings.TrimSpace(m[1]))
	}
	if m := effectRe.FindStringSubmatch(normalized); len(m) > 1 {
		meta.Effect = strings.TrimSpace(m[1])
	}
	if m := partRe.FindStringSubmatch(normalized); len(m) > 1 {
		meta.Part = strings.ReplaceAll(strings.ToUpper(m[1]), " ", "")
	}
	if m := revisionRe.FindStringSubmatch(normalized); len(m) > 0 {
		for _, g := range m[1:] {
			if g != "" {
				meta.Revision = "v" + g
				break
			}
		}
	}

	// Extract Year (last valid 4-digit year outside resolution/crc noise).
	yearMatches := yearRe.FindAllStringSubmatch(normalized, -1)
	if len(yearMatches) > 0 {
		meta.Year = yearMatches[len(yearMatches)-1][1]
	} else if parent != "" {
		if pm := yearRe.FindAllStringSubmatch(parent, -1); len(pm) > 0 {
			meta.Year = pm[len(pm)-1][1]
		}
	}

	// Extract Season & Episode from normalized title, falling back to parent directory if bare.
	searchTarget := normalized
	extractSeasonAndEpisodes(&meta, searchTarget)
	if (meta.Season == nil || len(meta.Episodes) == 0) && parent != "" {
		parentNorm := strings.ReplaceAll(strings.ReplaceAll(parent, "【", "["), "】", "]")
		extractSeasonAndEpisodes(&meta, parentNorm)
	}

	// Determine movie vs tv/anime.
	if theatricalMovieRe.MatchString(normalized) {
		meta.Type = MediaTypeMovie
		meta.Season = nil
		meta.Episodes = nil
	} else if meta.Season != nil || len(meta.Episodes) > 0 {
		if meta.IsAnime {
			meta.Type = MediaTypeAnime
		} else {
			meta.Type = MediaTypeTV
		}
	}

	// Extract clean title(s).
	titleSrc := revName
	cleanCandidate := extractCleanTitle(titleSrc, meta.Year)
	// If filename itself was essentially only `S01E02` or `[01]` or `12`, inspect parent folder.
	if (cleanCandidate == "" || bareNumRe.MatchString(cleanCandidate)) && parent != "" {
		parentRev, _ := ApplyCustomWords(parent, words)
		cleanCandidate = extractCleanTitle(parentRev, meta.Year)
	}

	// Handle slash-separated dual titles commonly used by anime fansubs: "中文名 / English Name".
	if strings.Contains(cleanCandidate, " / ") {
		parts := strings.Split(cleanCandidate, " / ")
		meta.Title = cleanFileStem(parts[0])
		if len(parts) > 1 {
			meta.EnTitle = cleanFileStem(parts[1])
		}
	} else {
		meta.Title = cleanFileStem(cleanCandidate)
	}

	meta.SearchQueries = buildSearchQueries(meta)
	return meta
}

func extractSeasonAndEpisodes(meta *ParsedMeta, text string) {
	// Special / OVA -> Season 0 unless explicitly theatrical movie.
	if specialTagRe.MatchString(text) && !theatricalMovieRe.MatchString(text) {
		zero := 0
		if meta.Season == nil {
			meta.Season = &zero
		}
		meta.IsSpecial = true
	}

	// 1. S01E02 or S01E02-E04
	if m := seasonEpRangeRe.FindStringSubmatch(text); len(m) > 2 {
		s, err1 := strconv.Atoi(m[1])
		e1, err2 := strconv.Atoi(m[2])
		if err1 == nil && err2 == nil {
			meta.Season = &s
			if len(meta.Episodes) == 0 {
				if m[3] != "" {
					if e2, err3 := strconv.Atoi(m[3]); err3 == nil && e2 >= e1 && e2-e1 <= 100 {
						for ep := e1; ep <= e2; ep++ {
							meta.Episodes = append(meta.Episodes, ep)
						}
					} else {
						meta.Episodes = []int{e1}
					}
				} else {
					meta.Episodes = []int{e1}
				}
			}
			if m[4] != "" && meta.Revision == "" {
				meta.Revision = "v" + m[4]
			}
			return
		}
	}

	// 2. Explicit Season patterns
	if meta.Season == nil {
		if m := seasonOnlyRe.FindStringSubmatch(text); len(m) > 2 {
			rawS := m[1]
			if rawS == "" {
				rawS = m[2]
			}
			if s, err := strconv.Atoi(rawS); err == nil {
				meta.Season = &s
			}
		} else if m := ordinalSeasonRe.FindStringSubmatch(text); len(m) > 1 {
			if s, err := strconv.Atoi(m[1]); err == nil {
				meta.Season = &s
			}
		} else if m := cnSeasonRe.FindStringSubmatch(text); len(m) > 1 {
			if s, ok := ParseNumber(m[1]); ok {
				meta.Season = &s
			}
		} else if m := cnSeasonAllRe.FindStringSubmatch(text); len(m) > 2 {
			rawS := m[1]
			if rawS == "" {
				rawS = m[2]
			}
			if s, ok := ParseNumber(rawS); ok {
				meta.Season = &s
			}
		}
	}

	if len(meta.Episodes) > 0 {
		return
	}

	// 3. Episode patterns (range, EP/E, Chinese 第X集, anime dash/bracket)
	if m := epRangeRe.FindStringSubmatch(text); len(m) > 2 {
		e1, err1 := strconv.Atoi(m[1])
		e2, err2 := strconv.Atoi(m[2])
		if err1 == nil && err2 == nil && e2 >= e1 && e2-e1 <= 100 {
			for ep := e1; ep <= e2; ep++ {
				meta.Episodes = append(meta.Episodes, ep)
			}
			if m[3] != "" && meta.Revision == "" {
				meta.Revision = "v" + m[3]
			}
			return
		}
	}

	if m := cnEpRe.FindStringSubmatch(text); len(m) > 1 {
		if e1, ok := ParseNumber(m[1]); ok {
			if m[2] != "" {
				if e2, ok2 := ParseNumber(m[2]); ok2 && e2 >= e1 && e2-e1 <= 100 {
					for ep := e1; ep <= e2; ep++ {
						meta.Episodes = append(meta.Episodes, ep)
					}
					return
				}
			}
			meta.Episodes = []int{e1}
			return
		}
	}

	if m := epSingleRe.FindStringSubmatch(text); len(m) > 1 {
		if ep, err := strconv.Atoi(m[1]); err == nil && ep < 2000 {
			meta.Episodes = []int{ep}
			if m[2] != "" && meta.Revision == "" {
				meta.Revision = "v" + m[2]
			}
			return
		}
	}

	if m := animeDashNumRe.FindStringSubmatch(text); len(m) > 1 {
		if ep, err := strconv.Atoi(m[1]); err == nil && ep < 1900 {
			meta.Episodes = []int{ep}
			if m[2] != "" && meta.Revision == "" {
				meta.Revision = "v" + m[2]
			}
			return
		}
	}

	for _, m := range animeBracketEp.FindAllStringSubmatch(text, -1) {
		ep, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		// Skip likely years (1900-2099) unless explicitly small episode numbers.
		if ep >= 1900 && ep <= 2099 {
			continue
		}
		if ep > 0 && ep < 1900 {
			meta.Episodes = []int{ep}
			if m[2] != "" && meta.Revision == "" {
				meta.Revision = "v" + m[2]
			}
			return
		}
	}

	// Bare filename like `01` or `12`.
	trimmed := strings.TrimSpace(text)
	if bareNumRe.MatchString(trimmed) {
		digits := strings.TrimRight(trimmed, "vV23456789")
		if digits == "" {
			digits = trimmed
		}
		if ep, err := strconv.Atoi(digits); err == nil && ep > 0 && ep < 1900 {
			meta.Episodes = []int{ep}
		}
	}
}

func extractCleanTitle(raw string, year string) string {
	s := crc32Re.ReplaceAllString(raw, " ")
	s = strings.ReplaceAll(s, "新番", " ")
	s = strings.ReplaceAll(s, "月番", " ")

	// Preserve leading/inline `【Title】` if title is inside brackets when outside is empty,
	// otherwise strip fansub/tag brackets.
	sNoGroup := cnBracketRe.ReplaceAllString(s, " ")
	sNoGroup = squareBracketRe.ReplaceAllString(sNoGroup, " ")
	sNoGroup = parenBracketRe.ReplaceAllString(sNoGroup, " ")

	candidate := stripAfterMarkers(sNoGroup, year)
	if strings.TrimSpace(candidate) == "" {
		// Fansub format like `【喵萌奶茶屋】【葬送的芙莉莲】【01】` put the title inside brackets!
		var bracketChunks []string
		for _, m := range cnBracketRe.FindAllString(s, -1) {
			inner := strings.Trim(m, "【】 ")
			if inner != "" && !bareNumRe.MatchString(inner) && !resolutionRe.MatchString(inner) {
				bracketChunks = append(bracketChunks, inner)
			}
		}
		for _, m := range squareBracketRe.FindAllString(s, -1) {
			inner := strings.Trim(m, "[] ")
			if inner != "" && !bareNumRe.MatchString(inner) && !resolutionRe.MatchString(inner) {
				bracketChunks = append(bracketChunks, inner)
			}
		}
		if len(bracketChunks) >= 2 {
			candidate = stripAfterMarkers(bracketChunks[1], year)
		} else if len(bracketChunks) == 1 {
			candidate = stripAfterMarkers(bracketChunks[0], year)
		}
	}
	return candidate
}

func stripAfterMarkers(s string, year string) string {
	out := s
	// Cut at season/episode markers so trailing episode names or technical specs do not pollute title.
	markers := []*regexp.Regexp{
		seasonEpRangeRe,
		seasonOnlyRe,
		ordinalSeasonRe,
		cnSeasonRe,
		cnSeasonAllRe,
		epRangeRe,
		cnEpRe,
		epSingleRe,
		animeDashNumRe,
		resolutionRe,
		sourceRe,
		videoCodecRe,
		audioCodecRe,
		effectRe,
	}
	cutIdx := len(out)
	for _, re := range markers {
		if loc := re.FindStringIndex(out); loc != nil && loc[0] > 0 && loc[0] < cutIdx {
			cutIdx = loc[0]
		}
	}
	if year != "" {
		if idx := strings.Index(out, year); idx > 0 && idx < cutIdx {
			cutIdx = idx
		}
	}
	out = out[:cutIdx]
	out = trailingGroupRe.ReplaceAllString(out, "")
	out = noiseTokenRe.ReplaceAllString(out, " ")

	// Turn dots/underscores into spaces unless title uses short abbreviations cleanly.
	if !strings.Contains(out, " ") && (strings.Contains(out, ".") || strings.Contains(out, "_")) {
		out = strings.NewReplacer(".", " ", "_", " ").Replace(out)
	} else {
		out = strings.ReplaceAll(out, "_", " ")
		// Replace standalone dots acting as separators.
		out = regexp.MustCompile(`\.+`).ReplaceAllString(out, " ")
	}
	out = multiSpaceRe.ReplaceAllString(out, " ")
	return strings.TrimSpace(edgePunctRe.ReplaceAllString(out, ""))
}

func buildSearchQueries(meta ParsedMeta) []string {
	seen := make(map[string]struct{})
	var queries []string
	add := func(q string) {
		q = strings.TrimSpace(q)
		if q == "" {
			return
		}
		key := strings.ToLower(q)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		queries = append(queries, q)
	}

	add(meta.Title)
	add(meta.EnTitle)
	add(meta.OriginalTitle)

	// Add cleaned Chinese-only or English-only halves when title is bilingual e.g. "繁花 Blossoms Shanghai".
	hasCN := false
	hasASCII := false
	var cnPart, asciiPart strings.Builder
	for _, r := range meta.Title {
		if r >= 0x4E00 && r <= 0x9FFF {
			hasCN = true
			cnPart.WriteRune(r)
		} else if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ' ' {
			hasASCII = true
			asciiPart.WriteRune(r)
		}
	}
	if hasCN && hasASCII {
		add(cnPart.String())
		add(asciiPart.String())
	}

	sort.SliceStable(queries, func(i, j int) bool {
		return len(queries[i]) > len(queries[j])
	})
	return queries
}
