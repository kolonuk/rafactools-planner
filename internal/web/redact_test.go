package web

import (
	"strings"
	"testing"
)

func TestRedactLine(t *testing.T) {
	tok := strings.Repeat("0f", 32)
	for _, tc := range []struct{ in, notWant string }{
		{"mail to oc.1234@rafac.mod.gov.uk failed", "rafac.mod.gov.uk"},
		{"link https://x/reset/" + tok + " sent", tok},
		{"ERROR master admin NOT configured: master admin email admin@example.org", "admin@example.org"},
	} {
		got := redactLine(tc.in)
		if strings.Contains(got, tc.notWant) {
			t.Errorf("redactLine(%q) = %q still contains %q", tc.in, got, tc.notWant)
		}
	}
	if got := redactLine("save programme 3: database is locked"); got != "save programme 3: database is locked" {
		t.Errorf("ordinary text altered: %q", got)
	}
}

func TestCleanText(t *testing.T) {
	if got := cleanText("  a\x00b\r\nc\td  ", 100, false); got != "ab c d" {
		t.Errorf("single-line = %q", got)
	}
	if got := cleanText("a\r\nb\x07c", 100, true); got != "a\nbc" {
		t.Errorf("multiline = %q", got)
	}
	if got := cleanText("héllo wörld", 5, false); got != "héllo" {
		t.Errorf("limit counts runes, not bytes: %q", got)
	}
}
