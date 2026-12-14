package recognizer

import (
	"slices"
	"strings"
)

// DefaultCategoryConfig mirrors legacy nas-tools default-category.yaml rules.
func DefaultCategoryConfig() CategoryConfig {
	return CategoryConfig{
		Enabled: true,
		Movie: []CategoryRule{
			{Name: "演唱会", Attributes: map[string]string{"genre_ids": "99,10402"}},
			{Name: "动画电影", Attributes: map[string]string{"genre_ids": "16"}},
			{Name: "华语电影", Attributes: map[string]string{"original_language": "zh,cn,bo,za"}},
			{Name: "外语电影", Attributes: map[string]string{}},
		},
		TV: []CategoryRule{
			{Name: "纪录片", Attributes: map[string]string{"genre_ids": "99"}},
			{Name: "儿童", Attributes: map[string]string{"genre_ids": "10762"}},
			{Name: "综艺", Attributes: map[string]string{"genre_ids": "10764,10767"}},
			{Name: "国产剧", Attributes: map[string]string{"origin_country": "CN,TW,HK"}},
			{Name: "欧美剧", Attributes: map[string]string{"origin_country": "US,FR,GB,DE,ES,IT,NL,PT,RU,UK"}},
			{Name: "日韩剧", Attributes: map[string]string{"origin_country": "JP,KP,KR,TH,IN,SG"}},
			{Name: "未分类", Attributes: map[string]string{}},
		},
		Anime: []CategoryRule{
			{Name: "国漫", Attributes: map[string]string{"origin_country": "CN,TW,HK", "original_language": "zh,cn,bo,za", "genre_ids": "16"}},
			{Name: "完结动漫", Attributes: map[string]string{"status": "Ended,Canceled", "genre_ids": "16"}},
			{Name: "动漫", Attributes: map[string]string{"genre_ids": "16"}},
		},
	}
}

// Classify selects the first matching secondary category for a media item.
func (c CategoryConfig) Classify(info *TMDBInfo, mtype MediaType) string {
	if !c.Enabled || info == nil {
		return ""
	}
	var rules []CategoryRule
	switch mtype {
	case MediaTypeMovie:
		rules = c.Movie
	case MediaTypeAnime:
		rules = c.Anime
		if len(rules) == 0 {
			rules = c.TV
		}
	default:
		rules = c.TV
	}
	for _, rule := range rules {
		if strings.TrimSpace(rule.Name) == "" {
			continue
		}
		if matchCategoryRule(rule.Attributes, info) {
			return strings.TrimSpace(rule.Name)
		}
	}
	return ""
}

func matchCategoryRule(attrs map[string]string, info *TMDBInfo) bool {
	if len(attrs) == 0 {
		return true
	}
	for attr, rawExpected := range attrs {
		expectedVals := splitUpperCSV(rawExpected)
		if len(expectedVals) == 0 {
			continue
		}
		actualVals := tmdbAttrValues(attr, info)
		if len(actualVals) == 0 {
			return false
		}
		if !hasIntersection(expectedVals, actualVals) {
			return false
		}
	}
	return true
}

func tmdbAttrValues(attr string, info *TMDBInfo) []string {
	switch strings.ToLower(strings.TrimSpace(attr)) {
	case "genre_ids":
		vals := make([]string, 0, len(info.GenreIDs))
		for _, g := range info.GenreIDs {
			vals = append(vals, strings.ToUpper(strconvItoa(g)))
		}
		return vals
	case "original_language":
		if strings.TrimSpace(info.OriginalLanguage) == "" {
			return nil
		}
		return []string{strings.ToUpper(strings.TrimSpace(info.OriginalLanguage))}
	case "origin_country", "production_countries":
		seen := make(map[string]struct{})
		var out []string
		for _, c := range append(slices.Clone(info.OriginCountry), info.ProductionCountries...) {
			u := strings.ToUpper(strings.TrimSpace(c))
			if u == "" {
				continue
			}
			if _, ok := seen[u]; !ok {
				seen[u] = struct{}{}
				out = append(out, u)
			}
		}
		return out
	case "status":
		if strings.TrimSpace(info.Status) == "" {
			return nil
		}
		return []string{strings.ToUpper(strings.TrimSpace(info.Status))}
	case "release_year", "year":
		if strings.TrimSpace(info.Year) == "" {
			return nil
		}
		return []string{strings.ToUpper(strings.TrimSpace(info.Year))}
	default:
		return nil
	}
}

func splitUpperCSV(s string) []string {
	parts := strings.Split(s, ",")
	var out []string
	for _, p := range parts {
		u := strings.ToUpper(strings.TrimSpace(p))
		if u != "" {
			out = append(out, u)
		}
	}
	return out
}

func hasIntersection(a, b []string) bool {
	set := make(map[string]struct{}, len(a))
	for _, x := range a {
		set[x] = struct{}{}
	}
	for _, y := range b {
		if _, ok := set[y]; ok {
			return true
		}
	}
	return false
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
