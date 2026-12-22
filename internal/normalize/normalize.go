// Package normalize cleans up song titles (noise stripping, version tags).
package normalize

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Result is a normalized song title.
type Result struct {
	// Title is the core, version-agnostic title.
	Title string
	// VersionTag is "", "live", "remastered", "acoustic", etc.
	VersionTag string
}

var (
	featRe = regexp.MustCompile(`\(feat\..*?\)|\[feat\..*?\]|\(ft\..*?\)`)

	versionRe = regexp.MustCompile(
		`(?i)\((remaster(ed)?( \d{4})?|live|acoustic|deluxe|radio edit|extended|instrumental|clean|demo)\)`)
	yearRe = regexp.MustCompile(`\s+\d{4}`)

	cosmeticNoise = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\(official.*?\)|\[official.*?\]`),
		regexp.MustCompile(`(?i)\(lyric.*?\)|\[lyric.*?\]`),
		regexp.MustCompile(`(?i)\(audio\)|\[audio\]`),
		regexp.MustCompile(`(?i)\(hd\)|\[hd\]|\(hq\)|\[hq\]`),
		regexp.MustCompile(`(?i)\(explicit\)|\[explicit\]`), // explicit tag ≠ different song
	}

	// Java's \s is [ \t\n\x0B\f\r]; Go's \s lacks \v, so spell it out.
	nonAlnumRe = regexp.MustCompile(`[^a-z0-9 \t\n\v\f\r]`)
	spaceRe    = regexp.MustCompile(`[ \t\n\v\f\r]+`)
)

// Normalize reduces a raw title to a comparable core title and extracts
// its version tag (e.g. "(Remastered 2009)" -> "remastered").
func Normalize(raw string) Result {
	s := strings.ToLower(stripMarks(norm.NFKD.String(raw)))

	// feat./ft. credits don't define a version.
	s = featRe.ReplaceAllString(s, "")

	// Extract the version tag before stripping it.
	var tag string
	if m := versionRe.FindStringSubmatch(s); m != nil {
		tag = strings.TrimSpace(yearRe.ReplaceAllString(m[1], ""))
	}
	s = versionRe.ReplaceAllString(s, "")

	for _, re := range cosmeticNoise {
		s = re.ReplaceAllString(s, "")
	}

	s = nonAlnumRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))

	return Result{Title: s, VersionTag: tag}
}

// stripMarks removes combining marks (Java's \p{M}).
func stripMarks(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.M, r) {
			return -1
		}
		return r
	}, s)
}
