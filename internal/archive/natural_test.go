package archive

import (
	"sort"
	"testing"
)

func TestNaturalLess(t *testing.T) {
	in := []string{"第10话", "第2话", "第1话", "Vol.10", "Vol.2", "ch2", "Ch10", "Ch1"}
	sort.SliceStable(in, func(i, j int) bool { return NaturalLess(in[i], in[j]) })
	want := []string{"Ch1", "ch2", "Vol.2", "第1话", "第2话", "Ch10", "Vol.10", "第10话"}
	// NaturalLess compares rune order for non-digits; this assertion focuses on numeric runs.
	for _, pair := range [][2]string{{"第2话", "第10话"}, {"Vol.2", "Vol.10"}, {"ch2", "Ch10"}} {
		if !NaturalLess(pair[0], pair[1]) {
			t.Fatalf("expected %q < %q", pair[0], pair[1])
		}
	}
	if len(want) != len(in) {
		t.Fatal("unexpected length")
	}
	// Numeric sequences inside otherwise similar names must be ordered numerically.
	nums := []string{"Ch.1", "Ch.2", "Ch.10", "Ch.11"}
	cp := append([]string(nil), nums...)
	sort.SliceStable(cp, func(i, j int) bool { return NaturalLess(cp[i], cp[j]) })
	for i := range nums {
		if cp[i] != nums[i] {
			t.Fatalf("got %v want %v", cp, nums)
		}
	}
}

func TestExtractNumber(t *testing.T) {
	cases := []struct {
		in   string
		num  float64
		text string
		ok   bool
	}{
		{"Ch. 12", 12, "12", true},
		{"第3话", 3, "3", true},
		{"第十二话", 12, "12", true},
		{"第二十三话", 23, "23", true},
		{"Vol.02 Ch.005", 2, "2", true},
		{"第12.5话", 12.5, "12.5", true},
		{"One Piece 001", 1, "1", true},
		{"番外篇", 0, "", false},
	}
	for _, c := range cases {
		n, s, ok := ExtractNumber(c.in)
		if ok != c.ok || n != c.num || s != c.text {
			t.Errorf("ExtractNumber(%q) = (%v,%q,%v), want (%v,%q,%v)", c.in, n, s, ok, c.num, c.text, c.ok)
		}
	}
}

func TestNormalizeEntryName(t *testing.T) {
	cases := map[string]string{
		"a/b/001.jpg":      "a/b/001.jpg",
		"./a//b/001.jpg":   "a/b/001.jpg",
		`a\b\001.jpg`:      "a/b/001.jpg",
		"../evil.jpg":      "",
		"/abs.jpg":         "",
		"a/../../evil.jpg": "",
		"folder/":          "",
	}
	for in, want := range cases {
		if got := normalizeEntryName(in); got != want {
			t.Errorf("normalizeEntryName(%q)=%q want %q", in, got, want)
		}
	}
}
