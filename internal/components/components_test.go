package components

import (
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.15.0", "1.15.0", 0},
		{"1.14.5", "1.15.0", -1},
		{"1.15.1", "1.15.0", 1},
		{"2.4.72", "2.4.57", 1},
		{"2.4.72", "2.4.72", 0},
		{"2.4.9", "2.4.10", -1},
		{"1.15", "1.15.0", 0},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestFirstVersion(t *testing.T) {
	cases := map[string]string{
		"1.15.0":                                "1.15.0",
		"Server version: Apache/2.4.72 (Win64)": "2.4.72",
		"Subversion 1.14.5 (r19100000)":         "1.14.5",
		"":                                      "",
	}
	for in, want := range cases {
		if got := firstVersion(in); got != want {
			t.Errorf("firstVersion(%q)=%q want %q", in, got, want)
		}
	}
}

func TestApacheLoungeRegex(t *testing.T) {
	page := `<a href="/download/VS18/binaries/httpd-2.4.72-261209-Win64-VS18.zip">x</a>`
	m := apacheLoungeRe.FindStringSubmatch(page)
	if m == nil {
		t.Fatal("no match")
	}
	if m[2] != "2.4.72" || !strings.HasSuffix(m[1], ".zip") {
		t.Fatalf("unexpected match %v", m)
	}
}
