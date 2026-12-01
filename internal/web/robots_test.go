package web

import (
	"strings"
	"testing"
)

func TestRobotsDisallowEverything(t *testing.T) {
	app := newApp(t)
	c := app.anon()
	resp := c.get("/robots.txt")
	if resp.StatusCode != 200 || !strings.Contains(body(resp), "Disallow: /") {
		t.Errorf("robots.txt = %d", resp.StatusCode)
	}
	resp = c.get("/login")
	resp.Body.Close()
	if got := resp.Header.Get("X-Robots-Tag"); !strings.Contains(got, "noindex") {
		t.Errorf("X-Robots-Tag = %q", got)
	}
	if !strings.Contains(body(c.get("/login")), `name="robots" content="noindex, nofollow"`) {
		t.Error("the page has no robots meta tag")
	}
}
