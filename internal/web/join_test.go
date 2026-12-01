package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

var joinLinkRe = regexp.MustCompile(`href="[^"]*/join/([0-9a-f]+)"`)

func TestJoinLinkAddsAMemberOnce(t *testing.T) {
	app := newApp(t)
	owner := app.owner("1801")
	o := app.login(owner)

	resp := o.post("/squadron/join-links", url.Values{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("make link = %d", resp.StatusCode)
	}
	page := body(resp)
	m := joinLinkRe.FindStringSubmatch(page)
	if m == nil || !strings.Contains(page, "data:image/png;base64,") {
		t.Fatalf("the page has no link or QR code:\n%s", page)
	}
	token := m[1]
	if p := body(o.get("/squadron")); strings.Contains(p, token) {
		t.Error("the secret link is shown again on the settings page")
	}

	c := app.anon()
	form := body(c.get("/join/" + token))
	if !strings.Contains(form, `name="username"`) {
		t.Fatalf("no join form:\n%s", form)
	}
	csrf := scrapeCSRF(t, c.get("/join/"+token))
	// Weak password and a bad username are refused and the link survives.
	wantStatus(t, c.postRaw("/join/"+token, url.Values{"csrf": {csrf}, "username": {"new.member"}, "password": {"short"}}), http.StatusBadRequest)
	wantStatus(t, c.postRaw("/join/"+token, url.Values{"csrf": {csrf}, "username": {"no spaces"}, "password": {testPassword}}), http.StatusBadRequest)
	wantRedirect(t, c.postRaw("/join/"+token, url.Values{"csrf": {csrf}, "username": {"New.Member"}, "password": {testPassword}}), "/")
	if n := count(t, app.db, `SELECT COUNT(*) FROM users WHERE email = 'new.member'`); n != 1 {
		t.Errorf("members named new.member = %d, want 1", n)
	}
	if got := c.get("/").StatusCode; got != http.StatusOK {
		t.Errorf("the new member is not signed in (%d)", got)
	}

	// Used up.
	c2 := app.anon()
	wantStatus(t, c2.get("/join/"+token), http.StatusBadRequest)
	wantStatus(t, c2.get("/join/nope"), http.StatusBadRequest)
}

func TestJoinLinkNeedsAMemberAndCanBeCancelled(t *testing.T) {
	app := newApp(t)
	owner := app.owner("1802")
	o := app.login(owner)
	wantRedirect(t, app.anon().postRaw("/squadron/join-links", url.Values{}), "/login")

	m := joinLinkRe.FindStringSubmatch(body(o.post("/squadron/join-links", url.Values{})))
	if m == nil {
		t.Fatal("no link")
	}
	page := body(o.get("/squadron"))
	re := regexp.MustCompile(`/squadron/join-links/(\d+)/revoke`)
	r := re.FindStringSubmatch(page)
	if r == nil {
		t.Fatalf("the pending link is not listed:\n%s", page)
	}
	// Another squadron cannot cancel it.
	other := app.login(app.owner("1803"))
	other.post("/squadron/join-links/"+r[1]+"/revoke", url.Values{})
	wantStatus(t, app.anon().get("/join/"+m[1]), http.StatusOK)
	wantRedirect(t, o.post("/squadron/join-links/"+r[1]+"/revoke", url.Values{}), "/squadron#join")
	wantStatus(t, app.anon().get("/join/"+m[1]), http.StatusBadRequest)
}
