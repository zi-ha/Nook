package archive

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// NaturalLess compares strings so that digit runs sort numerically
// ("第2话" < "第10话") and ASCII case is ignored.
func NaturalLess(a, b string) bool {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		ca, cb := a[ia], b[ib]
		if isDigit(ca) && isDigit(cb) {
			sa, sb := ia, ib
			for ia < len(a) && isDigit(a[ia]) {
				ia++
			}
			for ib < len(b) && isDigit(b[ib]) {
				ib++
			}
			na := strings.TrimLeft(a[sa:ia], "0")
			nb := strings.TrimLeft(b[sb:ib], "0")
			if na == "" {
				na = "0"
			}
			if nb == "" {
				nb = "0"
			}
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		ra, rb := unicode.ToLower(rune(ca)), unicode.ToLower(rune(cb))
		if ca >= 0x80 || cb >= 0x80 {
			// Fall back to byte comparison for non-ASCII; decode runes to stay stable.
			xa, wa := decodeRune(a[ia:])
			xb, wb := decodeRune(b[ib:])
			ia += wa
			ib += wb
			if xa != xb {
				return xa < xb
			}
			continue
		}
		if ra != rb {
			return ra < rb
		}
		ia++
		ib++
	}
	return len(a)-ia < len(b)-ib
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func decodeRune(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return 0, 1
}

var (
	reChapterNumber = regexp.MustCompile(`(?i)(?:chapter|chap|ch|episode|ep|vol(?:ume)?|第)\s*[-_.:#]?\s*(\d+(?:\.\d+)?)`)
	reBareNumber    = regexp.MustCompile(`(\d+(?:\.\d+)?)`)
	reCNNumber      = regexp.MustCompile(`第([零〇一二两三四五六七八九十百]+)[话話回卷部集册冊季]`)
)

// ExtractNumber pulls a chapter/volume number out of a file or folder name.
// It returns the float value and a clean display string such as "12" or "12.5".
func ExtractNumber(name string) (float64, string, bool) {
	if m := reChapterNumber.FindStringSubmatch(name); len(m) == 2 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			return v, formatNum(v), true
		}
	}
	if m := reCNNumber.FindStringSubmatch(name); len(m) == 2 {
		if v, ok := chineseNumber(m[1]); ok {
			return float64(v), strconv.Itoa(v), true
		}
	}
	if m := reBareNumber.FindStringSubmatch(name); len(m) == 2 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			return v, formatNum(v), true
		}
	}
	return 0, "", false
}

func formatNum(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// chineseNumber parses simple Chinese numerals up to 999 (十二, 二十, 一百零五 ...).
func chineseNumber(s string) (int, bool) {
	digits := map[rune]int{'零': 0, '〇': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	total, current := 0, 0
	seen := false
	for _, r := range s {
		switch r {
		case '十':
			if current == 0 {
				current = 1
			}
			total += current * 10
			current = 0
			seen = true
		case '百':
			if current == 0 {
				current = 1
			}
			total += current * 100
			current = 0
			seen = true
		default:
			d, ok := digits[r]
			if !ok {
				return 0, false
			}
			current = d
			seen = true
		}
	}
	if !seen {
		return 0, false
	}
	return total + current, true
}
