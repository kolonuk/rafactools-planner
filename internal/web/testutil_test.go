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
	"rafactools-planner/internal/mail"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"golang.org/x/crypto/bcrypt"

	"rafactools-planner/internal/auth"
	"rafactools-planner/internal/config"
	"rafactools-planner/internal/db"
	"rafactools-planner/internal/programme"
	"rafactools-planner/internal/settings"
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
	t        *testing.T
	srv      *httptest.Server
	db       *sql.DB
	settings *settings.Store
	env      map[string]string // the "environment" the settings page sees
	auth     *auth.Service
	store    *programme.Store
	cfg      config.Config
	mail     *recordingMail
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
		SessionKey:  "test-session-key-0123456789abcdef0123",
		ClaimDomain: "rafac.mod.gov.uk",
		BaseURL:     "http://example.test",
	}
	for _, f := range tweak {
		f(&cfg)
	}
	a := &testApp{t: t, db: database, cfg: cfg, mail: &recordingMail{}}
	a.auth = auth.NewService(database, cfg.SessionKey, cfg.CookieSecure, cfg.ClaimDomain, cfg.SkipEmailVerification)
	a.store = programme.NewStore(database)
	a.settings, err = settings.New(database, cfg.SessionKey, config.MailKeys, []string{"SMTP_PASS"})
	if err != nil {
		t.Fatal(err)
	}
	a.env = map[string]string{}
	a.srv = httptest.NewServer(NewRouter(&Deps{Auth: a.auth, Store: a.store, Mail: a.mail, Docs: lib, Cfg: cfg,
		Settings: a.settings, Env: func(k string) string { return a.env[k] },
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
// through the real invite path.
func (a *testApp) member(ownerEmail, email, role string) {
	a.t.Helper()
	var sqID, ownerID int64
	if err := a.db.QueryRow(`SELECT squadron_id, id FROM users WHERE email = ?`, ownerEmail).Scan(&sqID, &ownerID); err != nil {
		a.t.Fatal(err)
	}
	tok, err := a.auth.CreateInvite(sqID, ownerID, email, role)
	if err != nil {
		a.t.Fatal(err)
	}
	if _, _, err := a.auth.AcceptInvite(tok, testPassword); err != nil {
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
	resp = c.postRaw("/login", url.Values{"csrf": {token}, "email": {email}, "password": {testPassword}, "cf-turnstile-response": {"good"}})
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
	page := func(title, since, changed, body string) *fstest.MapFile {
		fm := "---\ntitle: " + title + "\norder: 1\nsummary: s\nsince: " + since + "\n" + changed + "---\n" + body
		return &fstest.MapFile{Data: []byte(fm)}
	}
	lib, err := docs.New(fstest.MapFS{
		"1.1/index.md":   page("Home", "1.0", "", "Welcome one.\n\nSee [roles](roles).\n"),
		"1.1/roles.md":   page("Roles", "1.0", "", "Owners edit.\nViewers read.\n"),
		"next/index.md":  page("Home", "1.0", "changed:\n  - next: Reworded.\n", "Welcome two.\n\nSee [roles](roles) and [settings](app:/squadron).\n\nRaw <script>alert(1)</script> html.\n"),
		"next/roles.md":  page("Roles", "1.0", "audience: admin\nchanged:\n  - next: Viewers can export PDFs.\n", "Owners edit.\nEditors edit.\nViewers read and export.\n\n## Owners\n\nAn owner can do everything.\n"),
		"next/extra.md":  page("Extra", "next", "audience: dev\n", "A new page.\n"),
		"next/basics.md": page("Basics", "1.0", "audience: user\n", "The basics.\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

// recordingMail stands in for the SMTP sender and keeps what would have been
// emailed, so tests can follow the real links. Sending happens in the
// background in the handlers, so reads wait briefly.
type recordingMail struct {
	mu        sync.Mutex
	sent      []sentMail
	reports   []mail.IssueReport
	reportTo  []string
	reportErr error
	tests     []string
	temps     []tempMail
	tempErr   error
	verifies  []string
	changed   []string
	notices   []string
	notes     []sentNotice
	testErr   error
}

type sentNotice struct{ To, Subject, Body string }

type sentMail struct{ Kind, To, Token string }

func (m *recordingMail) add(kind, to, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, sentMail{kind, to, token})
	return nil
}

func (m *recordingMail) SendVerification(to, _, token string) error {
	return m.add("verify", to, token)
}
func (m *recordingMail) SendInvite(to, _, token, _, _ string) error {
	return m.add("invite", to, token)
}
func (m *recordingMail) SendMasterViewNotice(to, squadronName, whenUTC string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notices = append(m.notices, to+"|"+squadronName)
	return nil
}

func (m *recordingMail) SendTempPassword(to, squadronName, loginURL, password, expiresUTC string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tempErr != nil {
		return m.tempErr
	}
	m.temps = append(m.temps, tempMail{To: to, Squadron: squadronName, URL: loginURL, Password: password, Expires: expiresUTC})
	return nil
}

func (m *recordingMail) SendEmailChangeVerify(to, link string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.verifies = append(m.verifies, to+"|"+link)
	return nil
}

func (m *recordingMail) SendEmailChanged(to, newEmail string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.changed = append(m.changed, to+"|"+newEmail)
	return nil
}

type tempMail struct{ To, Squadron, URL, Password, Expires string }

func (m *recordingMail) SendTest(to string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tests = append(m.tests, to)
	return m.testErr
}

func (m *recordingMail) SendIssueReport(to string, r mail.IssueReport) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reports = append(m.reports, r)
	m.reportTo = append(m.reportTo, to)
	return m.reportErr
}

func (m *recordingMail) SendPasswordReset(to, _, token string) error {
	return m.add("reset", to, token)
}

// waitFor returns the first matching message, waiting up to two seconds.
func (m *recordingMail) waitFor(t *testing.T, kind, to string) (sentMail, bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		m.mu.Lock()
		for _, s := range m.sent {
			if s.Kind == kind && s.To == to {
				m.mu.Unlock()
				return s, true
			}
		}
		m.mu.Unlock()
		if time.Now().After(deadline) {
			return sentMail{}, false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// count returns how many messages of a kind went out (after a short settle,
// so a wrongly-sent background email would have arrived).
func (m *recordingMail) count(kind string) int {
	time.Sleep(150 * time.Millisecond)
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, s := range m.sent {
		if s.Kind == kind {
			n++
		}
	}
	return n
}

// Every page carries its own request id in a <meta> tag (and error pages show
// it as "(reference ...)"); comparisons of "these
// two responses must be identical" strip it first.
var requestIDMeta = regexp.MustCompile(`<meta name="request-id" content="[0-9a-f]+">|\(reference [0-9a-f]+\)`)

func stripRequestID(s string) string { return requestIDMeta.ReplaceAllString(s, "") }

// waitFor polls until cond is true (for work the server does in the background,
// such as sending a notice email), or fails the test after a few seconds.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out waiting for a background action")
}

// setClock sets the programme package's clock until the test ends.
func setClock(t *testing.T, at time.Time) {
	t.Helper()
	old := programme.Now
	programme.Now = func() time.Time { return at }
	t.Cleanup(func() { programme.Now = old })
}

func (m *recordingMail) SendNotice(to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notes = append(m.notes, sentNotice{to, subject, body})
	return nil
}
