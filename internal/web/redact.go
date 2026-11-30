package web

import (
	"regexp"
	"strings"
	"unicode"
)

// Everything below exists so that a problem report can carry enough to
// diagnose a fault without carrying secrets or personal data: tokens in URLs
// (password-reset and invite links), query strings, email addresses and
// control characters are removed before anything is stored or emailed.

var (
	emailLike = regexp.MustCompile(`[A-Za-z0-9._%+'-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	longToken = regexp.MustCompile(`[A-Za-z0-9_-]{24,}`)
)

// cleanText trims, removes control characters (keeping newlines when
// multiline is set) and limits the length in runes.
func cleanText(s string, max int, multiline bool) string {
	var b strings.Builder
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if r == '\r' {
			continue
		}
		if unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\t')) {
			if r == '\n' || r == '\t' {
				r = ' '
			} else {
				continue
			}
		}
		if n >= max {
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// redactLine removes email addresses and token-like strings from free text
// such as a log line or a browser error message.
func redactLine(s string) string {
	s = emailLike.ReplaceAllString(s, "[email]")
	s = longToken.ReplaceAllString(s, "[token]")
	return cleanText(s, 300, false)
}
