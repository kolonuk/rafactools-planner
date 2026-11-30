package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestSetupIsOpenOnlyUntilTheSquadronExists(t *testing.T) {
	app := newApp(t)
	if got := app.anon().get("/setup").StatusCode; got != http.StatusOK {
		t.Errorf("GET /setup on a new site = %d, want 200", got)
	}
	if login := body(app.anon().get("/login")); !strings.Contains(login, "/setup") {
		t.Error("login page lacks the create-account link on a new site")
	}

	email := app.owner("1301")
	anon := app.anon()
	if got := anon.get("/setup").StatusCode; got != http.StatusForbidden {
		t.Errorf("GET /setup once the squadron exists = %d, want 403", got)
	}
	resp := anon.post("/setup", url.Values{"email": {"someone@rafac.mod.gov.uk"}, "password": {"averylongpassword1"}, "squadron_number": {"1302"}})
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("POST /setup once the squadron exists = %d, want 403", resp.StatusCode)
	}
	if login := body(anon.get("/login")); strings.Contains(login, "/setup") {
		t.Error("login page still links to the closed setup form")
	}
	if got := anon.get("/claim").StatusCode; got != http.StatusNotFound {
		t.Errorf("GET /claim = %d, want 404", got)
	}
	if got := app.login(email).get("/").StatusCode; got != http.StatusOK {
		t.Errorf("existing user dashboard = %d, want 200", got)
	}
}

func TestPrivacyNoticeIsPublicAndLinkedEverywhere(t *testing.T) {
	app := newApp(t)
	page := body(app.anon().get("/privacy"))
	for _, want := range []string{"Privacy notice", "cadets' names", "No analytics", "delete the whole squadron"} {
		if !strings.Contains(page, want) {
			t.Errorf("privacy notice lacks %q", want)
		}
	}
	for _, path := range []string{"/login", "/setup", "/privacy"} {
		if !strings.Contains(body(app.anon().get(path)), `/privacy">Privacy</a>`) {
			t.Errorf("%s has no footer link to the privacy notice", path)
		}
	}
}
