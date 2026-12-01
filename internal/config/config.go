// Package config loads runtime configuration from the environment. There is
// no config file: the same binary runs everywhere with different env vars.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port         string
	DBPath       string
	BaseURL      string // public URL of the site, e.g. https://cadets.example.org
	BasePath     string // path component of BaseURL (e.g. "/planner"), derived: see Load
	SessionKey   string // HMAC secret for CSRF tokens; also seeds cookie signing
	CookieSecure bool

	// MasterAdminEmail / MasterAdminPassword configure the one site-wide
	// administrator account (a username, despite the name), created and kept in
	// step at every startup. Both must be set for it to exist. The password
	// belongs in a secret, never in a plain variable or the repository.
	MasterAdminEmail    string
	MasterAdminPassword string

	// MasterAdminReset2FA clears the master admin's two-step sign-in at the next
	// start, for an operator who has lost the authenticator app. Set it for one
	// start, then remove it.
	MasterAdminReset2FA bool
	// MasterAdminResetPassword replaces the master admin's STORED password with
	// MASTER_ADMIN_PASSWORD at the next start (recovery). Normally that setting
	// only seeds the account; the stored password then takes priority.
	MasterAdminResetPassword bool

	// TurnstileSiteKey / TurnstileSecret (TURNSTILE_SITE_KEY, TURNSTILE_SECRET)
	// switch on the Cloudflare Turnstile check on the login, create-account,
	// join and delete-squadron forms. Set both or neither; with neither, no check
	// runs and no third-party script is loaded. The secret belongs in a secret.
	TurnstileSiteKey string
	TurnstileSecret  string

	// BankHolidaysURL (BANK_HOLIDAYS_URL) is where the UK bank holiday list is
	// fetched from, about once a month. "off" stops the fetching (months then get
	// no bank-holiday closures from it).
	BankHolidaysURL string
}

func Load() (Config, error) {
	c := Config{
		Port:         getenv("PORT", "8080"),
		DBPath:       getenv("DB_PATH", "/data/rafactools.db"),
		BaseURL:      getenv("BASE_URL", "http://localhost:8080"),
		SessionKey:   os.Getenv("SESSION_KEY"),
		CookieSecure: getenvBool("COOKIE_SECURE", true),

		MasterAdminEmail:         strings.TrimSpace(os.Getenv("MASTER_ADMIN_EMAIL")),
		MasterAdminPassword:      os.Getenv("MASTER_ADMIN_PASSWORD"),
		MasterAdminReset2FA:      getenvBool("MASTER_ADMIN_RESET_2FA", false),
		MasterAdminResetPassword: getenvBool("MASTER_ADMIN_RESET_PASSWORD", false),
		BankHolidaysURL:          getenv("BANK_HOLIDAYS_URL", "https://www.gov.uk/bank-holidays.json"),
		TurnstileSiteKey:         strings.TrimSpace(os.Getenv("TURNSTILE_SITE_KEY")),
		TurnstileSecret:          strings.TrimSpace(os.Getenv("TURNSTILE_SECRET")),
	}
	if (c.TurnstileSiteKey == "") != (c.TurnstileSecret == "") {
		return c, fmt.Errorf("set both TURNSTILE_SITE_KEY and TURNSTILE_SECRET, or neither")
	}

	if c.SessionKey == "" {
		return c, fmt.Errorf("SESSION_KEY must be set (random 32+ byte string used to sign CSRF tokens)")
	}

	if len(c.SessionKey) < 32 {
		return c, fmt.Errorf("SESSION_KEY must be at least 32 characters (try `openssl rand -hex 32`)")
	}

	// When this app is reverse-proxied under a path prefix (e.g. a
	// Traefik PathPrefix(`/planner`) + stripprefix) the app itself always sees
	// unprefixed paths, but any URL IT generates for the browser to re-request
	// (a link, a form action, a redirect) must include the prefix or the proxy
	// routes it to the wrong service. BASE_URL is the one place that prefix is
	// configured, so BasePath is derived from it.
	parsedBase, err := url.Parse(c.BaseURL)
	if err != nil {
		return c, fmt.Errorf("BASE_URL: %w", err)
	}
	c.BasePath = strings.TrimSuffix(parsedBase.Path, "/")

	return c, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getenvBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}
