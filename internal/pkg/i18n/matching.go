package i18n

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// MaxScore is the maximum match score for locale matching.
const (
	MaxScore = 1000
)

// AcceptedLanguage represents an accepted language from the HTTP
// Accept-Language header.
type AcceptedLanguage struct {
	Language string // ISO 639-1 language code lowercased.
	Country  string // ISO 3166-1 country code lowercased.
	Score    uint16 // from 0 to 1000.
}

// GetFromAcceptLanguage finds the locale that is closest/best to the given
// HTTP Accept-Language header value.
func GetFromAcceptLanguage(value string) Locale {
	for _, v := range ParseAcceptLanguage(value) {
		for _, l := range All() {
			if strings.EqualFold(l.Language(), v.Language) && strings.EqualFold(l.Country(), v.Country) ||
				strings.EqualFold(l.Language(), v.Language) && v.Country == "*" ||
				v.Language == "*" && strings.EqualFold(l.Country(), v.Country) {
				return l
			}
		}
	}
	return DefaultLocale
}

// ParseAcceptLanguage parses a HTTP Accept-Language header value and
// returns the parsed values, sorted.
func ParseAcceptLanguage(value string) []AcceptedLanguage {
	maxParts := 2
	res := make([]AcceptedLanguage, 0)
	for part := range strings.SplitSeq(value, ",") {
		partParts := strings.SplitN(strings.TrimSpace(part), ";", maxParts)
		if len(partParts) != maxParts {
			if language, country, match := parseAcceptLanguageLanguage(partParts[0]); match {
				res = append(res, AcceptedLanguage{
					Language: language,
					Country:  country,
					Score:    MaxScore,
				})
			}
			continue
		}
		language := ""
		country := ""
		score := uint16(MaxScore)
		for _, v := range partParts {
			if l, c, ok := parseAcceptLanguageLanguage(strings.TrimSpace(v)); ok {
				language = l
				country = c
				continue
			}
			if s, ok := parseAcceptLanguageScore(strings.TrimSpace(v)); ok {
				score = s
			}
		}
		if language != "" && country != "" {
			res = append(res, AcceptedLanguage{
				Language: language,
				Country:  country,
				Score:    score,
			})
		}
	}
	slices.SortFunc(res, func(a, b AcceptedLanguage) int {
		return int(b.Score) - int(a.Score)
	})
	return res
}

var languageRe = regexp.MustCompile(`^((?:[a-zA-Z]{2})|\*)(?:[_\-]?((?:[a-zA-Z]{2})|\*)(?:\..*)?)?$`)

func parseAcceptLanguageLanguage(v string) (string, string, bool) {
	matches := languageRe.FindStringSubmatch(v)
	if matches == nil {
		return "", "", false
	}
	language := strings.ToLower(matches[1])
	country := "*"
	if len(matches) > 2 && matches[2] != "" {
		country = strings.ToLower(matches[2])
	}
	return language, country, true
}

var scoreRe = regexp.MustCompile(`^q\s*=\s*(1|(?:0\.\d{1,3})|0)$`)

func parseAcceptLanguageScore(v string) (uint16, bool) {
	matches := scoreRe.FindStringSubmatch(v)
	if matches == nil {
		return 0, false
	}
	// regexp ensures that parseFloat will not err and 0<=n<=1.
	score, _ := strconv.ParseFloat(matches[1], 32)
	return uint16(math.Round(score * MaxScore)), true
}
