package web

import (
	"context"
	"database/sql"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"rafactools-planner/internal/docs"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"golang.org/x/crypto/bcrypt"

	"rafactools-planner/internal/auth"
	"rafactools-planner/internal/config"
	"rafactools-planner/internal/db"
	"rafactools-planner/internal/programme"
)

const testPassword = "correct horse battery staple"

func TestMain(m *testing.M) {
	auth.HashCost = bcrypt.MinCost // signing in is slow on purpose; tests do it constantly (see auth.HashCost)
	log.SetOutput(io.Discard)      // the mailer logs links when SMTP is unset
	os.Exit(m.Run())
}

// testApp is the real router over a real (temp-file) SQLite database, served
// by httptest. Nothing is mocked: tests exercise middleware, handlers,
// templates, auth and storage together, the way a browser would.
type testApp struct {
	t     *testing.T
	srv   *httptest.Server
	db    *sql.DB
	auth  *auth.Service
	store *programme.Store
	cfg   config.Config
	// turnstileOK decides what the fake Turnstile verifier answers.
	turnstileOK func(token string) bool
}

func newApp(t *testing.T, tweak ...func(*config.Config)) *testApp {
	t.Helper()
	return newAppWithDocs(t, testDocs(t), tweak...)
}

func newAppWithDocs(t *testing.T, lib *docs.Library, tweak ...func(*config.Config)) *testApp {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "web.db"))
	if err != nil {
		t.Fatal(err)
	}
	// The site's clock stands before the supported years, so signing in does
	// not make a "this month" programme unless a test sets the clock itself.
	setClock(t, time.Date(1999, 12, 15, 12, 0, 0, 0, time.UTC))
	cfg := config.Config{
		SessionKey: "test-session-key-0123456789abcdef0123",
		BaseURL:    "http://example.test",
	}
	for _, f := range tweak {
		f(&cfg)
	}
	a := &testApp{t: t, db: database, cfg: cfg}
	a.auth = auth.NewService(database, cfg.SessionKey, cfg.CookieSecure)
	a.store = programme.NewStore(database)
	a.srv = httptest.NewServer(NewRouter(&Deps{Auth: a.auth, Store: a.store, Docs: lib, Cfg: cfg,
		Turnstile: func(_ context.Context, token, _ string) (bool, error) {
			return a.turnstileOK != nil && a.turnstileOK(token), nil
		}}))
	t.Cleanup(func() { a.srv.Close(); database.Close() })
	return a
}

// client is a cookie-keeping, non-redirect-following HTTP client bound to one
// user (or none). csrf is the token that user's forms would carry.
type client struct {
	t    *testing.T
	base string
	hc   *http.Client
	csrf string
	xff  string
}

func (a *testApp) anon() *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: a.t, base: a.srv.URL, hc: &http.Client{
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// owner creates squadron `number` with a verified owner, directly in the
// database (the site's own setup form only ever makes the first squadron), and
// returns the owner's email.
func (a *testApp) owner(number string) string {
	a.t.Helper()
	email := "oc." + number + "@rafac.mod.gov.uk"
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), auth.HashCost)
	if err != nil {
		a.t.Fatal(err)
	}
	res, err := a.db.Exec(`INSERT INTO squadrons (number, name) VALUES (?, ?)`, number, number+" Sqn")
	if err != nil {
		a.t.Fatal(err)
	}
	sqID, _ := res.LastInsertId()
	if _, err := a.db.Exec(`INSERT INTO users (squadron_id, email, password_hash, role, email_verified_at) VALUES (?, ?, ?, 'owner', CURRENT_TIMESTAMP)`, sqID, email, string(hash)); err != nil {
		a.t.Fatal(err)
	}
	return email
}

// member adds a user with the given role to the squadron of `ownerEmail`
// through the real join-link path.
func (a *testApp) member(ownerEmail, email string) {
	a.t.Helper()
	var sqID, ownerID int64
	if err := a.db.QueryRow(`SELECT squadron_id, id FROM users WHERE email = ?`, ownerEmail).Scan(&sqID, &ownerID); err != nil {
		a.t.Fatal(err)
	}
	tok, err := a.auth.CreateJoinLink(sqID, ownerID)
	if err != nil {
		a.t.Fatal(err)
	}
	if _, _, err := a.auth.JoinWithLink(tok, email, testPassword); err != nil {
		a.t.Fatal(err)
	}
}

func (a *testApp) squadronID(email string) int64 {
	a.t.Helper()
	var id int64
	if err := a.db.QueryRow(`SELECT squadron_id FROM users WHERE email = ?`, email).Scan(&id); err != nil {
		a.t.Fatal(err)
	}
	return id
}

// loginViaForm drives the real login form (anon CSRF cookie and all) and returns
// a client carrying the resulting session. Use it in tests of signing in itself
// (audit lines, sessions, two-step, resets); every other test uses login.
// login returns a client that is already signed in as the user: it starts the
// session straight in the test database, by the same call the app makes once a
// password has been checked, instead of going through the form and bcrypt. The
// built app has no such shortcut; this lives in test files only and the database
// is the test's own throw-away one. Tests of signing in use loginViaForm.
func (a *testApp) login(email string) *client {
	a.t.Helper()
	var id int64
	if err := a.db.QueryRow(`SELECT id FROM users WHERE email = ?`, email).Scan(&id); err != nil {
		a.t.Fatalf("login as %s: no such user: %v", email, err)
	}
	token, expires, err := a.auth.CreateSession(id)
	if err != nil {
		a.t.Fatalf("login as %s: %v", email, err)
	}
	c := a.anon()
	c.hc.Jar.SetCookies(mustURL(c.base), []*http.Cookie{{Name: sessionCookieName, Value: token, Path: "/", Expires: expires}})
	c.csrf = a.auth.CSRFToken(token)
	return c
}

func (a *testApp) loginViaForm(email string) *client {
	a.t.Helper()
	c := a.anon()
	resp := c.get("/login")
	token := scrapeCSRF(a.t, resp)
	resp = c.postRaw("/login", url.Values{"csrf": {token}, "username": {email}, "password": {testPassword}, "cf-turnstile-response": {"good"}})
	if resp.StatusCode != http.StatusSeeOther {
		a.t.Fatalf("login as %s: status %d, want 303", email, resp.StatusCode)
	}
	for _, ck := range c.hc.Jar.Cookies(mustURL(c.base)) {
		if ck.Name == sessionCookieName {
			c.csrf = a.auth.CSRFToken(ck.Value)
		}
	}
	if c.csrf == "" {
		a.t.Fatal("no session cookie after login")
	}
	return c
}

func mustURL(s string) *url.URL { u, _ := url.Parse(s); return u }

var csrfInput = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

func scrapeCSRF(t *testing.T, resp *http.Response) string {
	t.Helper()
	m := csrfInput.FindStringSubmatch(body(resp))
	if m == nil {
		t.Fatal("no csrf hidden input in page")
	}
	return m[1]
}

func body(resp *http.Response) string {
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return string(b)
}

func (c *client) do(req *http.Request) *http.Response {
	c.t.Helper()
	if c.xff != "" {
		req.Header.Set("X-Forwarded-For", c.xff)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	return resp
}

func (c *client) get(path string) *http.Response {
	c.t.Helper()
	req, _ := http.NewRequest("GET", c.base+path, nil)
	return c.do(req)
}

// postRaw posts form exactly as given.
func (c *client) postRaw(path string, form url.Values) *http.Response {
	c.t.Helper()
	req, _ := http.NewRequest("POST", c.base+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req)
}

// post adds this client's CSRF token unless the caller set one.
func (c *client) post(path string, form url.Values) *http.Response {
	c.t.Helper()
	if form == nil {
		form = url.Values{}
	}
	if _, ok := form["csrf"]; !ok {
		form.Set("csrf", c.csrf)
	}
	return c.postRaw(path, form)
}

func wantStatus(t *testing.T, resp *http.Response, want int) {
	t.Helper()
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status %d, want %d\n%.300s", resp.Request.Method, resp.Request.URL.Path, resp.StatusCode, want, body(resp))
	}
	resp.Body.Close()
}

func wantRedirect(t *testing.T, resp *http.Response, want string) {
	t.Helper()
	wantStatus(t, resp, http.StatusSeeOther)
	if got := resp.Header.Get("Location"); got != want {
		t.Fatalf("redirect to %q, want %q", got, want)
	}
}

func count(t *testing.T, d *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := d.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

var regexpHref = regexp.MustCompile(`(?:href|action)="([^"]+)"`)

// testDocs is a two-version docs library so version selection and
// comparison are exercised; the real embedded docs are validated separately
// in internal/docs.
func testDocs(t *testing.T) *docs.Library {
	t.Helper()
	page := func(title, extra, body string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte("---\ntitle: " + title + "\norder: 1\nsummary: s\n" + extra + "---\n" + body)}
	}
	lib, err := docs.New(fstest.MapFS{
		"index.md":  page("Home", "", "Welcome.\n\nSee [roles](roles) and [settings](app:/squadron).\n\nRaw <script>alert(1)</script> html.\n"),
		"roles.md":  page("Roles", "audience: admin\n", "Members edit.\n\n## Owners\n\nA member can do everything.\n"),
		"extra.md":  page("Extra", "audience: dev\n", "A new page.\n"),
		"basics.md": page("Basics", "audience: user\n", "The basics.\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

// setClock sets the programme package's clock until the test ends.
func setClock(t *testing.T, at time.Time) {
	t.Helper()
	old := programme.Now
	programme.Now = func() time.Time { return at }
	t.Cleanup(func() { programme.Now = old })
}

// requestIDMeta matches the "reference <id>" an error page shows, which differs
// between two otherwise identical responses.
var requestIDMeta = regexp.MustCompile(`\(reference [0-9a-f]+\)`)
