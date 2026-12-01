package web

import (
	"net/http"

	"rafactools-planner/internal/docs"
)

func (s *server) docsPageURL(slug string) string {
	if slug == "index" {
		return s.url("/docs/")
	}
	return s.url("/docs/" + slug)
}

func (s *server) docsURLs() docs.URLs {
	return docs.URLs{Page: s.docsPageURL, App: s.url}
}

func (s *server) docsRoot(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, s.docsPageURL("index"), http.StatusSeeOther)
}

func (s *server) docsPage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if slug == "" {
		slug = "index"
	}
	page, ok := s.Docs.Page(slug)
	if !ok {
		s.renderError(w, r, http.StatusNotFound, "Not found", "That documentation page doesn't exist.")
		return
	}
	body, err := s.Docs.Render(page, s.docsURLs())
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "Documentation", "This page could not be shown.")
		return
	}

	type navSection struct{ Title, URL string }
	type navItem struct {
		Title, URL string
		Current    bool
		Sections   []navSection // only for the current page
	}
	type navGroup struct {
		Title string
		Open  bool
		Items []navItem
	}
	var nav []navGroup
	for _, g := range s.Docs.Groups() {
		ng := navGroup{Title: g.Title}
		for _, p := range g.Pages {
			item := navItem{Title: p.Title, URL: s.docsPageURL(p.Slug), Current: p.Slug == slug}
			if item.Current {
				ng.Open = true
				for _, h := range p.Outline() {
					item.Sections = append(item.Sections, navSection{h.Text, item.URL + "#" + h.ID})
				}
			}
			ng.Items = append(ng.Items, item)
		}
		nav = append(nav, ng)
	}
	// On the help home nothing is current, so open the first branch.
	if slug == "index" && len(nav) > 0 {
		nav[0].Open = true
	}
	extra := map[string]any{
		"Nav":         nav,
		"HomeURL":     s.docsPageURL("index"),
		"HomeCurrent": slug == "index",
		"Page":        page,
		"Body":        body,
	}
	s.render(w, r, "docs_page", page.Title+" · Help", extra)
}
