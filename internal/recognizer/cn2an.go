package recognizer

import (
	"strconv"
	"strings"
)

var cnDigits = map[rune]int{
	'零': 0, '〇': 0,
	'一': 1, '壹': 1,
	'二': 2, '贰': 2, '两': 2, '兩': 2,
	'三': 3, '叁': 3,
	'四': 4, '肆': 4,
	'五': 5, '伍': 5,
	'六': 6, '陆': 6,
	'七': 7, '柒': 7,
	'八': 8, '捌': 8,
	'九': 9, '玖': 9,
}

var cnUnits = map[rune]int{
	'十': 10, '拾': 10,
	'百': 100, '佰': 100,
	'千': 1000, '仟': 1000,
}

var romanNumerals = map[string]int{
	"I": 1, "II": 2, "III": 3, "IV": 4, "V": 5,
	"VI": 6, "VII": 7, "VIII": 8, "IX": 9, "X": 10,
	"XI": 11, "XII": 12,
}

// ParseNumber parses Arabic digits, Chinese numerals (e.g. 十二 -> 12, 一百零八 -> 108),
// or short Roman numerals (I..XII).
func ParseNumber(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}
	if n, ok := romanNumerals[strings.ToUpper(s)]; ok {
		return n, true
	}
	return ParseChineseNum(s)
}

// ParseChineseNum converts Chinese number strings up to thousands into an integer.
func ParseChineseNum(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}

	runes := []rune(s)
	// Plain digit sequence like "二三" or "一零八" when no units appear.
	hasUnit := false
	for _, r := range runes {
		if _, ok := cnUnits[r]; ok {
			hasUnit = true
			break
		}
	}
	if !hasUnit {
		val := 0
		for _, r := range runes {
			d, ok := cnDigits[r]
			if !ok {
				return 0, false
			}
			val = val*10 + d
		}
		return val, true
	}

	total := 0
	curr := 0
	seen := false
	for _, r := range runes {
		if d, ok := cnDigits[r]; ok {
			curr = d
			seen = true
			continue
		}
		if u, ok := cnUnits[r]; ok {
			if curr == 0 && !seen && u == 10 {
				// Leading "十" means 10 (e.g. "十二" -> 12).
				curr = 1
			} else if curr == 0 && u == 10 {
				// "一十" -> 10, handled above; "十" standalone -> 10
				curr = 1
			}
			total += curr * u
			curr = 0
			seen = true
			continue
		}
		return 0, false
	}
	if !seen {
		return 0, false
	}
	return total + curr, true
}

// IsChineseNumeralRune reports whether r is part of a Chinese numeral expression.
func IsChineseNumeralRune(r rune) bool {
	if _, ok := cnDigits[r]; ok {
		return true
	}
	_, ok := cnUnits[r]
	return ok
}
