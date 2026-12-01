package config

import (
	"strings"
	"testing"
)

const goodKey = "0123456789abcdef0123456789abcdef"

func env(t *testing.T, set map[string]string) {
	t.Helper()
	for _, k := range []string{"PORT", "DB_PATH", "BASE_URL", "SESSION_KEY", "COOKIE_SECURE", "MASTER_ADMIN_RESET_2FA",
		"MASTER_ADMIN_EMAIL", "MASTER_ADMIN_PASSWORD", "TURNSTILE_SITE_KEY", "TURNSTILE_SECRET", "BANK_HOLIDAYS_URL"} {
		t.Setenv(k, "")
	}
	for k, v := range set {
		t.Setenv(k, v)
	}
}

func TestLoadDefaultsAreSecure(t *testing.T) {
	env(t, map[string]string{"SESSION_KEY": goodKey})
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !c.CookieSecure {
		t.Error("COOKIE_SECURE must default to true")
	}
	if c.Port != "8080" || c.DBPath != "/data/rafactools.db" {
		t.Errorf("unexpected defaults: %+v", c)
	}
}

func TestLoadSessionKeyValidation(t *testing.T) {
	env(t, map[string]string{})
	if _, err := Load(); err == nil {
		t.Error("a missing SESSION_KEY was accepted")
	}
	env(t, map[string]string{"SESSION_KEY": strings.Repeat("k", 31)})
	if _, err := Load(); err == nil {
		t.Error("a 31-character SESSION_KEY was accepted")
	}
	env(t, map[string]string{"SESSION_KEY": goodKey})
	if _, err := Load(); err != nil {
		t.Errorf("a good key was refused: %v", err)
	}
}

func TestLoadBasePathDerivedFromBaseURL(t *testing.T) {
	for url, want := range map[string]string{
		"https://example.org":             "",
		"https://example.org/":            "",
		"https://example.org/rafactools":  "/rafactools",
		"https://example.org/rafactools/": "/rafactools",
		"https://example.org/a/b/":        "/a/b",
		"http://localhost:8080":           "",
	} {
		env(t, map[string]string{"SESSION_KEY": goodKey, "BASE_URL": url})
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if c.BasePath != want {
			t.Errorf("BASE_URL %q -> BasePath %q, want %q", url, c.BasePath, want)
		}
	}
	env(t, map[string]string{"SESSION_KEY": goodKey, "BASE_URL": "http://[::1"})
	if _, err := Load(); err == nil {
		t.Error("malformed BASE_URL accepted")
	}
}

func TestLoadTurnstileKeysComeInPairs(t *testing.T) {
	env(t, map[string]string{"SESSION_KEY": goodKey, "TURNSTILE_SITE_KEY": "a"})
	if _, err := Load(); err == nil {
		t.Error("a site key without a secret was accepted")
	}
	env(t, map[string]string{"SESSION_KEY": goodKey, "TURNSTILE_SITE_KEY": "a", "TURNSTILE_SECRET": "b"})
	if _, err := Load(); err != nil {
		t.Errorf("both keys refused: %v", err)
	}
}
