package recognizer

import (
	"strings"
	"testing"
)

func TestSanitizeAIInputAndTavilyQuery(t *testing.T) {
	cases := []struct {
		in      string
		wantAI  string
		wantTav string
	}{
		{
			in:      "/downloads/downloads/[LoliHouse] Saikyosoubi - 06 [WebRip 1080p HEVC-10bit AAC SRTx2].mkv",
			wantAI:  "[LoliHouse] Saikyosoubi - 06 [WebRip 1080p HEVC-10bit AAC SRTx2].mkv",
			wantTav: "Saikyosoubi 中文 译名 TMDB",
		},
		{
			in:      "/downloads/downloads/[VCB-Studio] Minami-ke/[VCB-Studio] Minami-ke Okaeri [Ma10p_1080p]/[VCB-Studio] Minami-ke Okaeri [01][Ma10p_1080p][x265_flac].mkv",
			wantAI:  "[VCB-Studio] Minami-ke/[VCB-Studio] Minami-ke Okaeri [Ma10p_1080p]/[VCB-Studio] Minami-ke Okaeri [01][Ma10p_1080p][x265_flac].mkv",
			wantTav: "Minami-ke Okaeri 中文 译名 TMDB",
		},
		{
			in:      "[LoliHouse] 冷淡的佐藤同学只对我撒娇 / Shiotaiou - 11 [1080p].mkv",
			wantAI:  "[LoliHouse] 冷淡的佐藤同学只对我撒娇 / Shiotaiou - 11 [1080p].mkv",
			wantTav: "冷淡的佐藤同学只对我撒娇 / Shiotaiou",
		},
		{
			in:      "/downloads/downloads/MyShow/Season 1/01.mkv",
			wantAI:  "MyShow/Season 1/01.mkv",
			wantTav: "MyShow 中文 译名 TMDB",
		},
	}

	for _, tc := range cases {
		gotAI := SanitizeAIInput(tc.in)
		if gotAI != tc.wantAI {
			t.Errorf("SanitizeAIInput(%q) = %q, want %q", tc.in, gotAI, tc.wantAI)
		}
		gotTav := buildTavilyQuery(tc.in)
		if strings.Contains(gotTav, "/downloads/") {
			t.Errorf("buildTavilyQuery(%q) leaked download path: %q", tc.in, gotTav)
		}
		if gotTav != tc.wantTav {
			t.Errorf("buildTavilyQuery(%q) = %q, want %q", tc.in, gotTav, tc.wantTav)
		}
	}
}
