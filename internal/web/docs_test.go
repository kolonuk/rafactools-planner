package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"rafactools-planner/internal/config"
)

// The docs are public: people read them before they have an account.
func TestDocsNeedNoLogin(t *testing.T) {
	app := newApp(t)
	c := app.anon()
	wantRedirect(t, c.get("/docs"), "/docs/")
	for _, p := range []string{"/docs/", "/docs/roles"} {
		resp := c.get(p)
		wantStatus(t, resp, 200)
		resp.Body.Close()
	}
	page := body(c.get("/docs/roles"))
	if !strings.Contains(page, `href="/login">&larr; Sign in to the planner`) {
		t.Error("signed-out reader is not offered a way to sign in")
	}
	if strings.Contains(page, "Back to the planner") || strings.Contains(page, "Log out") {
		t.Error("signed-out reader sees signed-in links")
	}
}

func TestDocsTreeGroupsPagesByAudience(t *testing.T) {
	app := newApp(t)
	page := body(app.anon().get("/docs/roles"))
	for _, want := range []string{
		`<summary>Using the planner</summary>`, `<summary>Squadron admins</summary>`, `<summary>Running the site`,
		`<details class="docs-group" open>`, // the branch holding the current page is open
		`class="docs-sections"`,             // the current page lists its own sections
		`href="/docs/roles#owners"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("tree missing %q:\n%.3000s", want, page)
		}
	}
}

func TestDocsPageRendersInTheAppLayout(t *testing.T) {
	app := newApp(t)
	c := app.login(app.owner("1102"))
	page := body(c.get("/docs/"))

	for name, want := range map[string]string{
		"app stylesheet (same theme)":    `href="/static/css/app.css"`,
		"top bar of the main site":       `class="topbar"`,
		"help link in the main nav":      `href="/docs">Help</a>`,
		"link back to the planner":       `href="/">&larr; Back to the planner</a>`,
		"page title":                     "Home",
		"docs page link rewritten":       `href="/docs/roles"`,
		"app: link rewritten to the app": `href="/squadron"`,
		"nav marks the current page":     `aria-current="page"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("%s: %q not found", name, want)
		}
	}
	for _, gone := range []string{"Version", "version", "Unreleased", "Compare"} {
		if strings.Contains(page, gone) {
			t.Errorf("the page still mentions %q", gone)
		}
	}
	// Raw HTML from a docs page never reaches the browser.
	if strings.Contains(page, "<script>alert(1)") {
		t.Error("raw <script> from the markdown was output")
	}
}

func TestDocsUnknownTargets(t *testing.T) {
	app := newApp(t)
	c := app.login(app.owner("1105"))
	for _, p := range []string{
		"/docs/nope", "/docs/..%2f..%2fetc%2fpasswd", "/docs/index.md", "/docs/ROLES", "/docs/next/roles", "/docs/compare",
	} {
		resp := c.get(p)
		if resp.StatusCode != 404 {
			t.Errorf("GET %s -> %d, want 404", p, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func TestDocsHonourTheBasePath(t *testing.T) {
	app := newApp(t, func(c *config.Config) { c.BasePath = "/planner" })
	c := app.anon()
	wantRedirect(t, c.get("/docs"), "/planner/docs/")
	own := app.owner("1109")
	cl := app.anon()
	tok := scrapeCSRF(t, cl.get("/login"))
	cl.postRaw("/login", url.Values{"csrf": {tok}, "username": {own}, "password": {testPassword}}).Body.Close()
	page := body(cl.get("/docs/"))
	for _, want := range []string{`href="/planner/docs/roles"`, `href="/planner/squadron"`, `href="/planner/"`} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, m := range regexpHref.FindAllStringSubmatch(page, -1) {
		if strings.HasPrefix(m[1], "/") && !strings.HasPrefix(m[1], "/planner/") && m[1] != "/planner" {
			t.Errorf("unprefixed internal link %q", m[1])
		}
	}
}

func TestDocsAreServedWithTheStrictHeaders(t *testing.T) {
	app := newApp(t)
	c := app.login(app.owner("1110"))
	resp := c.get("/docs/")
	resp.Body.Close()
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "script-src 'self'") || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("docs lack the app's security headers: %v", resp.Header)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status %d", resp.StatusCode)
	}
}
