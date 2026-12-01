// Package docs is the in-app documentation: Markdown pages embedded in the
// binary and rendered inside the app's own layout.
//
// The pages are content/<slug>.md. Everything is validated when the library is
// built (front matter, links), so a bad page fails the tests in CI and fails
// startup rather than failing for a reader. See .claude/skills/docs/SKILL.md
// for the authoring rules.
package docs

import (
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
)

//go:embed content
var embedded embed.FS

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Audience says who a page is written for. The help is shown as a tree with
// one branch per audience.
type Audience string

const (
	// AudienceUser is for everyone who uses the planner day to day.
	AudienceUser Audience = "user"
	// AudienceAdmin is for squadron owners, who manage members and settings.
	AudienceAdmin Audience = "admin"
	// AudienceDev is for whoever runs the site, and for contributors.
	AudienceDev Audience = "dev"
)

// audienceOrder is the order of the branches in the tree.
var audienceOrder = []Audience{AudienceUser, AudienceAdmin, AudienceDev}

// AudienceTitle is the heading of an audience's branch.
func AudienceTitle(a Audience) string {
	switch a {
	case AudienceAdmin:
		return "Squadron admins"
	case AudienceDev:
		return "Running the site (dev and power users)"
	}
	return "Using the planner"
}

// Page is one Markdown document.
type Page struct {
	Slug    string
	Title   string
	Summary string
	Order   int
	// Audience is who the page is for; empty for the index, which belongs to
	// no branch of the tree.
	Audience Audience
	Source   string // Markdown body, front matter removed
}

// Library is the full set of pages.
type Library struct {
	Pages []*Page // by Order, then Slug
	index map[string]*Page
}

// Page returns the page with the given slug.
func (l *Library) Page(slug string) (*Page, bool) {
	p, ok := l.index[slug]
	return p, ok
}

// Embedded loads the docs compiled into the binary.
func Embedded() (*Library, error) {
	sub, err := fs.Sub(embedded, "content")
	if err != nil {
		return nil, err
	}
	return New(sub)
}

// New builds a library from a filesystem of .md pages. It validates everything
// it loads.
func New(fsys fs.FS) (*Library, error) {
	files, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("docs: read root: %w", err)
	}
	l := &Library{index: map[string]*Page{}}
	for _, f := range files {
		name := f.Name()
		if f.IsDir() || !strings.HasSuffix(name, ".md") {
			return nil, fmt.Errorf("docs: %s: only .md pages are allowed", name)
		}
		slug := strings.TrimSuffix(name, ".md")
		if !slugRe.MatchString(slug) {
			return nil, fmt.Errorf("docs: %s: slug must be lower-case letters, digits and hyphens", name)
		}
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		p, err := parsePage(slug, string(raw))
		if err != nil {
			return nil, fmt.Errorf("docs: %s: %w", name, err)
		}
		if slug == "index" {
			p.Audience = ""
		} else if p.Audience == "" {
			return nil, fmt.Errorf("docs: %s: audience is required", name)
		}
		l.Pages = append(l.Pages, p)
		l.index[slug] = p
	}
	if _, ok := l.index["index"]; !ok {
		return nil, fmt.Errorf("docs: there is no index.md")
	}
	sort.Slice(l.Pages, func(i, j int) bool {
		if l.Pages[i].Order != l.Pages[j].Order {
			return l.Pages[i].Order < l.Pages[j].Order
		}
		return l.Pages[i].Slug < l.Pages[j].Slug
	})
	return l, l.validateLinks()
}

// Group is one branch of the help tree.
type Group struct {
	Audience Audience
	Title    string
	Pages    []*Page
}

// Groups returns the pages other than the index, grouped by audience in tree
// order. Empty groups are left out.
func (l *Library) Groups() []Group {
	var out []Group
	for _, a := range audienceOrder {
		g := Group{Audience: a, Title: AudienceTitle(a)}
		for _, p := range l.Pages {
			if p.Slug != "index" && p.Audience == a {
				g.Pages = append(g.Pages, p)
			}
		}
		if len(g.Pages) > 0 {
			out = append(out, g)
		}
	}
	return out
}
