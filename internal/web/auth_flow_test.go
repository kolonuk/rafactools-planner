package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHealth(t *testing.T) {
	a := newApp(t)
	resp := a.anon().get("/health")
	wantStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("content-type = %q", ct)
	}
}

func TestProtectedRoutesRedirectAnonymousUsers(t *testing.T) {
	a := newApp(t)
	c := a.anon()
	for _, path := range []string{"/", "/squadron", "/programmes/1", "/programmes/1/pdf"} {
		wantRedirect(t, c.get(path), "/login")
	}
	for _, path := range []string{"/programmes", "/squadron", "/squadron/join-links", "/programmes/1/closures", "/logout"} {
		wantRedirect(t, c.postRaw(path, url.Values{}), "/login")
	}
}

func TestLoginFlow(t *testing.T) {
	a := newApp(t)
	email := a.owner("101")

	t.Run("wrong password and unknown user get the same generic answer", func(t *testing.T) {
		var bodies []string
		for _, e := range []string{email, "nobody@rafac.mod.gov.uk"} {
			c := a.anon()
			tok := scrapeCSRF(t, c.get("/login"))
			resp := c.postRaw("/login", url.Values{"csrf": {tok}, "username": {e}, "password": {"wrong-password-123"}})
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status %d, want 401", resp.StatusCode)
			}
			bodies = append(bodies, body(resp))
		}
		// Each response also carries its own request id: strip it too.
		if bodies[0] != bodies[1] {
			// CSRF tokens differ per client, so compare with them stripped.
			strip := func(s string) string { return requestIDMeta.ReplaceAllString(csrfInput.ReplaceAllString(s, ""), "") }
			if strip(bodies[0]) != strip(bodies[1]) {
				t.Error("responses differ between known and unknown email: account enumeration")
			}
		}
	})

	t.Run("missing or forged CSRF is rejected before credentials are checked", func(t *testing.T) {
		c := a.anon()
		c.get("/login") // gets the anon cookie
		for _, tok := range []string{"", "deadbeef"} {
			resp := c.postRaw("/login", url.Values{"csrf": {tok}, "username": {email}, "password": {testPassword}})
			wantStatus(t, resp, http.StatusBadRequest)
		}
		if n := count(t, a.db, `SELECT COUNT(*) FROM sessions`); n != 0 {
			t.Errorf("%d sessions created by CSRF-less logins", n)
		}
	})

	t.Run("success sets a hardened session cookie", func(t *testing.T) {
		c := a.anon()
		tok := scrapeCSRF(t, c.get("/login"))
		resp := c.postRaw("/login", url.Values{"csrf": {tok}, "username": {email}, "password": {testPassword}})
		wantRedirect(t, resp, "/")
		var session *http.Cookie
		for _, ck := range resp.Cookies() {
			if ck.Name == sessionCookieName {
				session = ck
			}
		}
		if session == nil {
			t.Fatal("no session cookie")
		}
		if !session.HttpOnly || session.SameSite != http.SameSiteLaxMode || session.Path != "/" {
			t.Errorf("weak cookie attrs: %+v", session)
		}
		if len(session.Value) < 64 {
			t.Errorf("session token only %d chars", len(session.Value))
		}
		if time.Until(session.Expires) <= 0 && session.MaxAge <= 0 {
			t.Error("session cookie already expired")
		}
		wantStatus(t, c.get("/"), 200)
	})

	t.Run("email is case-insensitive", func(t *testing.T) {
		c := a.anon()
		tok := scrapeCSRF(t, c.get("/login"))
		wantRedirect(t, c.postRaw("/login", url.Values{"csrf": {tok}, "username": {" " + strings.ToUpper(email) + " "}, "password": {testPassword}}), "/")
	})
}

func TestLogoutInvalidatesSessionServerSide(t *testing.T) {
	a := newApp(t)
	c := a.login(a.owner("102"))
	stolen := c.hc.Jar.Cookies(mustURL(c.base))

	wantRedirect(t, c.post("/logout", nil), "/login")
	wantRedirect(t, c.get("/"), "/login")

	// Replaying the old token (as a thief would) must fail: logout deletes
	// the row, it doesn't merely clear the browser cookie.
	thief := a.anon()
	thief.hc.Jar.SetCookies(mustURL(c.base), stolen)
	wantRedirect(t, thief.get("/"), "/login")
}

func TestLogoutNeedsCSRF(t *testing.T) {
	a := newApp(t)
	c := a.login(a.owner("103"))
	wantRedirect(t, c.postRaw("/logout", url.Values{"csrf": {"forged"}}), "/")
	wantStatus(t, c.get("/"), 200) // still logged in
}

func TestExpiredSessionIsRejectedAndPurged(t *testing.T) {
	a := newApp(t)
	c := a.login(a.owner("104"))
	if _, err := a.db.Exec(`UPDATE sessions SET expires_at = ?`, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	wantRedirect(t, c.get("/"), "/login")
	if n := count(t, a.db, `SELECT COUNT(*) FROM sessions`); n != 0 {
		t.Errorf("expired session still in DB (%d rows)", n)
	}
}

func TestSetupFlow(t *testing.T) {
	a := newApp(t)
	c := a.anon()
	post := func(email, pw string) *http.Response {
		tok := scrapeCSRF(t, c.get("/setup"))
		return c.postRaw("/setup", url.Values{"csrf": {tok}, "username": {email}, "password": {pw}, "squadron_number": {"555"}, "squadron_name": {"Test Sqn"}})
	}

	for _, tc := range map[string]struct{ email, pw string }{
		"bad username":   {"no", testPassword},
		"short password": {"oc.555@rafac.mod.gov.uk", "short"},
	} {
		resp := post(tc.email, tc.pw)
		wantStatus(t, resp, 200) // re-rendered form with an error, not a redirect
	}
	if n := count(t, a.db, `SELECT COUNT(*) FROM squadrons`); n != 0 {
		t.Fatalf("invalid setups created %d squadrons", n)
	}

	resp := post("oc.555@rafac.mod.gov.uk", testPassword)
	wantRedirect(t, resp, "/login?created=1")
	tok := scrapeCSRF(t, c.get("/login"))
	wantRedirect(t, c.postRaw("/login", url.Values{"csrf": {tok}, "username": {"oc.555@rafac.mod.gov.uk"}, "password": {testPassword}}), "/")

	// Setup works once: the form is closed after the squadron exists.
	wantStatus(t, c.get("/setup"), 403)
	if strings.Contains(body(c.get("/login")), "/setup") {
		t.Error("login page still links to the closed setup form")
	}
	tok = scrapeCSRF(t, c.get("/login"))
	wantStatus(t, c.postRaw("/setup", url.Values{"csrf": {tok}, "username": {"someone.else@rafac.mod.gov.uk"}, "password": {testPassword}, "squadron_number": {"556"}}), 403)
	if n := count(t, a.db, `SELECT COUNT(*) FROM squadrons`); n != 1 {
		t.Errorf("squadrons = %d after a refused second setup, want 1", n)
	}
}
