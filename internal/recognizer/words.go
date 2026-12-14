package recognizer

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var offsetNumTokenRe = regexp.MustCompile(`[0-9一二三四五六七八九十百零]+`)

// ApplyCustomWords processes a title or filename using enabled custom recognition words.
func ApplyCustomWords(title string, words []CustomWord) (string, AppliedWords) {
	out := title
	var applied AppliedWords

	for _, w := range words {
		if !w.Enabled {
			continue
		}
		switch w.WordType {
		case WordIgnore:
			if w.Pattern == "" {
				continue
			}
			next, matched := replaceWord(out, w.Pattern, "", w.IsRegex)
			if matched {
				out = next
				applied.Ignored = append(applied.Ignored, w.Pattern)
			}
		case WordReplace:
			if w.Pattern == "" {
				continue
			}
			next, matched := replaceWord(out, w.Pattern, w.Replacement, w.IsRegex)
			if matched {
				out = next
				applied.Replaced = append(applied.Replaced, fmt.Sprintf("%s => %s", w.Pattern, w.Replacement))
			}
		case WordReplaceOffset:
			prev := out
			replaced := false
			if w.Pattern != "" {
				out, replaced = replaceWord(out, w.Pattern, w.Replacement, w.IsRegex)
			}
			next, offsetOK := applyEpisodeOffset(out, w.FrontRe, w.BackRe, w.OffsetExpr)
			if offsetOK {
				out = next
				if replaced {
					applied.Replaced = append(applied.Replaced, fmt.Sprintf("%s => %s", w.Pattern, w.Replacement))
				}
				applied.Offset = append(applied.Offset, fmt.Sprintf("%s..%s (%s)", w.FrontRe, w.BackRe, w.OffsetExpr))
			} else {
				// Revert partial replacement if offset failed, matching legacy WordsHelper.
				out = prev
			}
		case WordOffsetOnly:
			next, offsetOK := applyEpisodeOffset(out, w.FrontRe, w.BackRe, w.OffsetExpr)
			if offsetOK {
				out = next
				applied.Offset = append(applied.Offset, fmt.Sprintf("%s..%s (%s)", w.FrontRe, w.BackRe, w.OffsetExpr))
			}
		}
	}

	return strings.TrimSpace(out), applied
}

func replaceWord(text, pattern, replacement string, isRegex bool) (string, bool) {
	if !isRegex {
		if !strings.Contains(text, pattern) {
			return text, false
		}
		return strings.ReplaceAll(text, pattern, replacement), true
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return text, false
	}
	if !re.MatchString(text) {
		return text, false
	}
	return re.ReplaceAllString(text, replacement), true
}

func applyEpisodeOffset(title, frontRe, backRe, offsetExpr string) (string, bool) {
	if strings.TrimSpace(offsetExpr) == "" {
		return title, false
	}
	// Go RE2 lacks lookbehind (?<=...), so wrap front and back with capturing groups.
	expr := fmt.Sprintf(`(%s.*?)([0-9一二三四五六七八九十百零]+)(.*?%s)`, frontRe, backRe)
	re, err := regexp.Compile(expr)
	if err != nil {
		return title, false
	}
	loc := re.FindStringSubmatchIndex(title)
	if loc == nil || len(loc) < 6 {
		return title, false
	}

	middle := title[loc[4]:loc[5]]
	matches := offsetNumTokenRe.FindAllStringIndex(middle, -1)
	if len(matches) == 0 {
		// Still match entire front..back span directly if middle captured one number.
		matches = [][]int{{0, len(middle)}}
	}

	type replacement struct {
		start int
		end   int
		oldN  int
		newN  int
		width int
	}
	var reps []replacement
	for _, m := range matches {
		token := middle[m[0]:m[1]]
		oldN, ok := ParseNumber(token)
		if !ok {
			continue
		}
		newN, ok := evalOffsetExpr(oldN, offsetExpr)
		if !ok || newN < 0 {
			continue
		}
		reps = append(reps, replacement{
			start: loc[4] + m[0],
			end:   loc[4] + m[1],
			oldN:  oldN,
			newN:  newN,
			width: len(token),
		})
	}
	if len(reps) == 0 {
		return title, false
	}

	// Sort replacements from right to left so byte offsets remain valid while splicing.
	sort.Slice(reps, func(i, j int) bool {
		return reps[i].start > reps[j].start
	})

	out := title
	for _, r := range reps {
		var formatted string
		if r.width >= 2 && r.newN >= 0 {
			formatted = fmt.Sprintf("%0*d", r.width, r.newN)
		} else {
			formatted = strconv.Itoa(r.newN)
		}
		out = out[:r.start] + formatted + out[r.end:]
	}
	return out, true
}

// evalOffsetExpr safely evaluates simple expressions like "EP+12", "EP-13", "+1", "-12", or "12".
func evalOffsetExpr(ep int, expr string) (int, bool) {
	clean := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(expr), " ", ""))
	if clean == "" {
		return ep, false
	}

	if n, err := strconv.Atoi(clean); err == nil {
		// Bare signed or unsigned offset adds/subtracts directly unless plain unsigned? Wait:
		// "+12" / "-12" via Atoi works; plain "12" also treated as +12 if EP omitted.
		return ep + n, true
	}

	if !strings.Contains(clean, "EP") {
		return ep, false
	}
	rhs := strings.TrimPrefix(clean, "EP")
	if rhs == "" {
		return ep, true
	}
	op := rhs[0]
	val, err := strconv.Atoi(rhs[1:])
	if err != nil {
		return ep, false
	}
	switch op {
	case '+':
		return ep + val, true
	case '-':
		return ep - val, true
	case '*':
		return ep * val, true
	case '/':
		if val == 0 {
			return ep, false
		}
		return ep / val, true
	default:
		return ep, false
	}
}
