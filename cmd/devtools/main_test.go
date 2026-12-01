package main

import (
	"strings"
	"testing"
)

func TestGithubSetupSettings(t *testing.T) {
	all := masterAdminSettings("RAFACTOOLS_")
	byName := map[string]setting{}
	for _, x := range all {
		byName[x.Name] = x
	}
	for name, kind := range map[string]string{
		"RAFACTOOLS_MASTER_ADMIN_EMAIL": "variable", "RAFACTOOLS_MASTER_ADMIN_PASSWORD": "secret",
	} {
		if byName[name].Kind != kind {
			t.Errorf("%s is %q, want %q", name, byName[name].Kind, kind)
		}
	}
	if len(all) != 2 {
		t.Errorf("%d settings, want 2", len(all))
	}
	for _, x := range all {
		if x.Kind == "variable" && x.Placeholder == "" {
			t.Errorf("variable %s has no placeholder", x.Name)
		}
	}
	s := []setting{byName["RAFACTOOLS_MASTER_ADMIN_EMAIL"], byName["RAFACTOOLS_MASTER_ADMIN_PASSWORD"]}
	if got := masterAdminSettings(""); got[len(got)-1].Name != "MASTER_ADMIN_PASSWORD" {
		t.Errorf("no-prefix names = %+v", got)
	}
	// The password must never be on a command line, where it would show in
	// process listings and shell history.
	cmd := strings.Join(setCommand("o/r", s[1]), " ")
	if strings.Contains(cmd, "--body") || strings.Contains(cmd, "--env-file") || s[1].Placeholder != "" {
		t.Errorf("secret command carries a value: %s", cmd)
	}
	if got := strings.Join(setCommand("o/r", s[0]), " "); got != "gh variable set RAFACTOOLS_MASTER_ADMIN_EMAIL --repo o/r --body CHANGE_ME" {
		t.Errorf("variable command = %s", got)
	}
}

func TestGithubSetupRejectsBadArguments(t *testing.T) {
	for _, args := range [][]string{
		{"-repo", "not a repo"}, {"-repo", "a/b/c"}, {"-repo", "--foo/bar"}, {"-repo", "owner/name; rm -rf /"},
		{"-prefix", "lower_"}, {"-prefix", "A B"}, {"-prefix", "X;"},
	} {
		if err := runGithubSetup(args); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
	if err := runGithubSetup(nil); err != nil { // prints the plan, runs nothing
		t.Errorf("default run: %v", err)
	}
}
