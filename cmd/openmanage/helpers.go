package main

import (
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Small shared helpers: text, path and plural forms. Keep feature code out of this file.

// truncate cuts s to at most n bytes without splitting a UTF-8 character.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// clip trims s and keeps at most max characters (runes).
func clip(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > max {
		r = r[:max]
	}
	return string(r)
}

// plural renders "1 one" or "N many".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// attentionPlural is "s" for any count but 1.
func attentionPlural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// attentionPluralVerb is "s" for a count of exactly 1 (third-person verb).
func attentionPluralVerb(n int) string {
	if n == 1 {
		return "s"
	}
	return ""
}

// pathInt64 reads a positive integer path value (at most 18 digits).
func pathInt64(r *http.Request, name string) (int64, bool) {
	v := r.PathValue(name)
	var n int64
	if v == "" || len(v) > 18 {
		return 0, false
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int64(c-'0')
	}
	return n, n > 0
}

// validSSID is the one SSID check: 1 to 32 bytes of valid UTF-8 with no control characters.
func validSSID(ssid string) bool {
	if len(ssid) == 0 || len(ssid) > 32 || !utf8.ValidString(ssid) {
		return false
	}
	for _, r := range ssid {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
