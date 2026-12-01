package docs

import (
	"strings"
	"testing"
	"testing/fstest"
)

func page(extraFM, body string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte("---\ntitle: T\norder: 1\nsummary: S\n" + extraFM + "---\n" + body)}
}

func mustLib(t *testing.T, fsys fstest.MapFS) *Library {
	t.Helper()
	lib, err := New(fsys)
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

// The docs compiled into the binary are what users read: this fails on bad
// front matter, broken links, images, raw schemes, or a missing index.
func TestEmbeddedDocsAreValid(t *testing.T) {
	lib, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if len(lib.Pages) < 5 {
		t.Errorf("only %d pages", len(lib.Pages))
	}
	// Every page must be reachable from the index (directly linked).
	idx, _ := lib.Page("index")
	for _, p := range lib.Pages {
		if p.Slug != "index" && !strings.Contains(idx.Source, "]("+p.Slug+")") {
			t.Errorf("page %q is not linked from index.md", p.Slug)
		}
	}
}

func TestFrontMatterErrors(t *testing.T) {
	good := "title: T\norder: 1\nsummary: S\n"
	for name, raw := range map[string]string{
		"no front matter":  "just text",
		"unclosed":         "---\n" + good + "body",
		"missing title":    "---\norder: 1\nsummary: S\n---\nbody",
		"bad order":        "---\ntitle: T\norder: first\nsummary: S\n---\nbody",
		"unknown key":      "---\n" + good + "tags: x\n---\nbody",
		"duplicate key":    "---\n" + good + "title: again\n---\nbody",
		"blank line in fm": "---\ntitle: T\n\norder: 1\nsummary: S\n---\nbody",
		"empty body":       "---\n" + good + "---\n\n",
	} {
		if _, err := New(fstest.MapFS{"index.md": {Data: []byte(raw)}}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := New(fstest.MapFS{"index.md": page("", "ok")}); err != nil {
		t.Errorf("valid page rejected: %v", err)
	}
}

func TestLibraryStructureErrors(t *testing.T) {
	ok := page("audience: user\n", "Hello")
	for name, fsys := range map[string]fstest.MapFS{
		"empty":       {},
		"no index":    {"other.md": ok},
		"non-md file": {"index.md": page("", "x"), "logo.png": {Data: []byte("x")}},
		"bad slug":    {"index.md": page("", "x"), "Bad_Slug.md": ok},
		"nested dir":  {"index.md": page("", "x"), "sub/x.md": ok},
		"no audience": {"index.md": page("", "x"), "a.md": page("", "x")},
	} {
		if _, err := New(fsys); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPageOrdering(t *testing.T) {
	mk := func(order, extra string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte("---\ntitle: T\norder: " + order + "\nsummary: S\n" + extra + "---\nx")}
	}
	lib := mustLib(t, fstest.MapFS{"index.md": mk("0", ""), "b.md": mk("5", "audience: user\n"), "a.md": mk("5", "audience: user\n"), "z.md": mk("1", "audience: user\n")})
	var got []string
	for _, p := range lib.Pages {
		got = append(got, p.Slug)
	}
	if strings.Join(got, ",") != "index,z,a,b" {
		t.Errorf("order = %v", got)
	}
}

var testURLs = URLs{
	Page: func(s string) string { return "/docs/" + s },
	App:  func(s string) string { return "/base" + s },
}

func TestAudienceFrontMatter(t *testing.T) {
	p, err := parsePage("x", "---\ntitle: T\norder: 1\nsummary: S\naudience: admin\n---\nbody")
	if err != nil || p.Audience != AudienceAdmin {
		t.Fatalf("audience = %q, err %v", p.Audience, err)
	}
	if _, err := parsePage("x", "---\ntitle: T\norder: 1\nsummary: S\naudience: boss\n---\nbody"); err == nil {
		t.Error("unknown audience accepted")
	}
}

func TestGroupsFollowAudience(t *testing.T) {
	lib := mustLib(t, fstest.MapFS{
		"index.md": page("", "x"),
		"a.md":     page("audience: dev\n", "x"),
		"b.md":     page("audience: user\n", "x"),
		"c.md":     page("audience: admin\n", "x"),
	})
	var out []string
	for _, g := range lib.Groups() {
		var s []string
		for _, p := range g.Pages {
			s = append(s, p.Slug)
		}
		out = append(out, string(g.Audience)+":"+strings.Join(s, "+"))
	}
	if got, want := strings.Join(out, " "), "user:b admin:c dev:a"; got != want {
		t.Errorf("groups = %q, want %q", got, want)
	}
}

func renderOne(t *testing.T, body string) (string, error) {
	t.Helper()
	lib, err := New(fstest.MapFS{"index.md": page("", "Home\n"), "other.md": page("audience: user\n", "Other\n")})
	if err != nil {
		t.Fatal(err)
	}
	p := &Page{Slug: "t", Source: body}
	h, err := lib.Render(p, testURLs)
	return string(h), err
}

func TestRenderRewritesLinks(t *testing.T) {
	html, err := renderOne(t, "[a](other) [b](other#sec) [c](app:/squadron) [d](#local) [e](https://example.org/x) [f](mailto:a@b.c)")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`href="/docs/other"`, `href="/docs/other#sec"`, `href="/base/squadron"`, `href="#local"`, `href="https://example.org/x"`, `href="mailto:a@b.c"`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in %s", want, html)
		}
	}
}

func TestRenderRejectsBadLinksAndImages(t *testing.T) {
	for name, body := range map[string]string{
		"unknown page":  "[x](nope)",
		"http":          "[x](http://example.org)",
		"javascript":    "[x](javascript:alert(1))",
		"data":          "[x](data:text/html,hi)",
		"absolute path": "[x](/etc/passwd)",
		"parent path":   "[x](../secret)",
		"page with ext": "[x](other.md)",
		"image":         "![x](https://example.org/a.png)",
		"autolink http": "<http://example.org>",
		"app no slash":  "[x](app:squadron)",
		"empty":         "[x]()",
	} {
		if _, err := renderOne(t, body); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Raw HTML in a page must never reach the browser.
func TestRenderDoesNotPassRawHTML(t *testing.T) {
	html, err := renderOne(t, "Hello <script>alert(1)</script> <img src=x onerror=alert(2)>\n\n<div onclick=\"x()\">block</div>\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<script", "<img", "onerror=", "onclick=", "<div"} {
		if strings.Contains(html, bad) {
			t.Errorf("raw HTML %q passed through: %s", bad, html)
		}
	}
}

func TestRenderFeatures(t *testing.T) {
	html, err := renderOne(t, "# Title\n\n## Sub heading\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n`code` and **bold**\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<h2 id="sub-heading">`, "<table>", `<th scope="col">a</th>`, "<code>code</code>", "<strong>bold</strong>"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in %s", want, html)
		}
	}
}

func TestOutline(t *testing.T) {
	p := &Page{Source: "# T\n\n## First part\n\ntext\n\n### Deeper\n\n## The `code` part\n"}
	var got []string
	for _, h := range p.Outline() {
		got = append(got, h.ID+"="+h.Text)
	}
	if want := "first-part=First part,the-code-part=The code part"; strings.Join(got, ",") != want {
		t.Errorf("outline = %v, want %s", got, want)
	}
}
