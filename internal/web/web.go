// Package web is the server-rendered website: plain HTML forms posting back
// to full-page handlers, no JS framework. Deliberately simple — the user
// base is a handful of squadron staff per unit, not a public product.
package web

import (
	"context"
	"crypto/subtle"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"time"

	"rafactools-planner/internal/auth"
	"rafactools-planner/internal/config"
	"rafactools-planner/internal/docs"
	"rafactools-planner/internal/programme"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

type Deps struct {
	Auth  *auth.Service
	Store *programme.Store
	Docs  *docs.Library
	Cfg   config.Config

	// Turnstile verifies a Turnstile response token. Nil uses Cloudflare's
	// siteverify endpoint; tests replace it.
	Turnstile func(ctx context.Context, token, remoteIP string) (bool, error)
}

type server struct {
	*Deps
	pages map[string]*template.Template
	files *fileCache // rendered PDFs, PNGs and calendars, see filecache.go

	// The public calendar is limited per caller and per link: a calendar app only
	// needs to look every few hours, and the answer is cached anyway.
	calendarByIP   *ipLimiter
	calendarByLink *ipLimiter
}

// pageNames are the content templates under templates/, one per file
// (excluding layout.html and error.html, handled separately). Each is
// parsed together with layout.html into its own template set — parsing them
// all into one set would make every file's {{define "content"}} collide,
// since html/template keeps a single flat namespace per set.
var pageNames = []string{
	"setup", "login", "member_password", "join_link", "join",
	"dashboard", "squadron_settings", "programme_edit", "confirm_remove_half", "time_off", "copy_month", "activities", "suggest", "confirm_reset_programme",
	"docs_page", "instructors", "account", "instructor_edit", "force_password",
}

// urlFunc builds the "url" template function: it joins basePath with the
// stringified concatenation of its arguments, e.g. {{url "/programmes/" .ID}}.
// Every internal href/form-action in the templates must go through this (or
// the equivalent server.url helper for redirects) instead of a bare "/path"
// literal — see the comment on config.Config.BasePath for why.
func urlFunc(basePath string) func(...any) string {
	return func(parts ...any) string {
		var b strings.Builder
		b.WriteString(basePath)
		for _, p := range parts {
			fmt.Fprint(&b, p)
		}
		return b.String()
	}
}

func loadPages(basePath string) map[string]*template.Template {
	funcs := template.FuncMap{"url": urlFunc(basePath), "auditText": auth.AuditText}
	pages := make(map[string]*template.Template, len(pageNames)+1)
	for _, name := range pageNames {
		pages[name] = template.Must(template.New("layout.html").Funcs(funcs).ParseFS(templateFS, "templates/layout.html", "templates/"+name+".html"))
	}
	pages["error"] = template.Must(template.New("layout.html").Funcs(funcs).ParseFS(templateFS, "templates/layout.html", "templates/error.html"))
	return pages
}

type ctxKey int

const (
	ctxUser ctxKey = iota
	ctxSessionToken
	ctxAnonCSRF
)

func NewRouter(d *Deps) http.Handler {
	s := &server{Deps: d, pages: loadPages(d.Cfg.BasePath), files: newFileCache(64),
		calendarByIP: newIPLimiter(60, 5*time.Minute), calendarByLink: newIPLimiter(300, 5*time.Minute)}

	// 20 attempts per 5 minutes per IP on the endpoints worth scripting an
	// attack against (credential stuffing on login, mass account-creation
	// spam, invite-token guessing). Generous enough not to lock out a
	// fumbling human, tight enough to blunt automation.
	authLimiter := newIPLimiter(20, 5*time.Minute)
	shareLimiter := newIPLimiter(120, 5*time.Minute)
	// A public form: a person needs a few tries at most, a script needs many.
	suggestLimiter := newIPLimiter(10, 10*time.Minute)

	mux := http.NewServeMux()

	staticSub, err := fs.Sub(staticFS, "static")
	if err != nil {
		log.Fatalf("static fs: %v", err)
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(staticSub)))

	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
	})

	mux.HandleFunc("GET /setup", s.withUserOptional(s.setupOpen(s.setupForm)))
	mux.HandleFunc("POST /setup", authLimiter.rateLimited(s.withUserOptional(s.setupOpen(s.setupSubmit))))
	mux.HandleFunc("GET /join/{token}", s.withUserOptional(s.joinForm))
	mux.HandleFunc("POST /join/{token}", authLimiter.rateLimited(s.withUserOptional(s.joinSubmit)))
	mux.HandleFunc("GET /login", s.withUserOptional(s.loginForm))
	mux.HandleFunc("POST /login", authLimiter.rateLimited(s.withUserOptional(s.loginSubmit)))
	mux.HandleFunc("POST /logout", s.requireAuth(s.logout))

	mux.HandleFunc("GET /{$}", s.requireAuth(s.dashboard))

	// Documentation: public, so people can read it before they have an account.
	// It holds no data of anyone's. Version labels are validated against the
	// library, never used as file paths.
	mux.HandleFunc("GET /docs", s.withUserOptional(s.docsRoot))
	mux.HandleFunc("GET /docs/{$}", s.withUserOptional(s.docsPage))
	mux.HandleFunc("GET /docs/{slug}", s.withUserOptional(s.docsPage))

	// Public sharing: no sign-in, a secret link instead (see share.go).
	mux.HandleFunc("GET /share/{token}/{file}", shareLimiter.rateLimited(s.shareFile))
	mux.HandleFunc("GET /suggest/{token}", shareLimiter.rateLimited(s.withUserOptional(s.suggestForm)))
	mux.HandleFunc("POST /suggest/{token}", suggestLimiter.rateLimited(s.withUserOptional(s.suggestSubmit)))
	mux.HandleFunc("POST /squadron/share", s.requireMember(s.shareRenew))
	mux.HandleFunc("POST /programmes/{id}/publish", s.requireMember(s.programmePublish))

	mux.HandleFunc("GET /squadron", s.requireMember(s.squadronSettings))
	mux.HandleFunc("POST /squadron", s.requireMember(s.squadronSave))
	mux.HandleFunc("POST /squadron/uniforms", s.requireMember(s.uniformsSave))
	mux.HandleFunc("POST /squadron/suggest", s.requireMember(s.suggestSettings))
	mux.HandleFunc("GET /squadron/suggest-qr.png", s.requireMember(s.suggestQR))
	mux.HandleFunc("POST /squadron/planning", s.requireMember(s.squadronPlanning))
	mux.HandleFunc("GET /squadron/security-log.csv", s.requireMember(s.securityLogCSV))
	mux.HandleFunc("POST /squadron/delete", authLimiter.rateLimited(s.requireMember(s.squadronDelete)))
	mux.HandleFunc("POST /squadron/join-links", s.requireMember(s.joinLinkCreate))
	mux.HandleFunc("POST /squadron/join-links/{id}/revoke", s.requireMember(s.joinLinkRevoke))
	mux.HandleFunc("POST /squadron/members/{memberID}/active", s.requireMember(s.memberSetActive))
	mux.HandleFunc("POST /squadron/members/{memberID}/temp-password", authLimiter.rateLimited(s.requireMember(s.memberTempPassword)))
	mux.HandleFunc("POST /squadron/members/{memberID}/remove", s.requireMember(s.memberRemove))

	mux.HandleFunc("GET /time-off", s.requireAuth(s.timeOffPage))
	mux.HandleFunc("POST /time-off", s.requireAuth(s.timeOffAdd))
	mux.HandleFunc("POST /time-off/{id}/edit", s.requireAuth(s.timeOffEdit))
	mux.HandleFunc("POST /time-off/{id}/delete", s.requireAuth(s.timeOffDelete))

	mux.HandleFunc("GET /activities", s.requireMember(s.activitiesPage))
	mux.HandleFunc("POST /activities", s.requireMember(s.activityAdd))
	mux.HandleFunc("POST /activities/suggestions/{id}/{action}", s.requireMember(s.suggestionAction))
	mux.HandleFunc("POST /activities/{id}/edit", s.requireMember(s.activityEdit))
	mux.HandleFunc("POST /activities/{id}/delete", s.requireMember(s.activityDelete))

	mux.HandleFunc("GET /instructors", s.requireMember(s.instructorsPage))
	mux.HandleFunc("POST /instructors", s.requireMember(s.instructorAdd))
	mux.HandleFunc("GET /instructors/{id}/edit", s.requireMember(s.instructorEditForm))
	mux.HandleFunc("POST /instructors/{id}/edit", s.requireMember(s.instructorEditSave))
	mux.HandleFunc("POST /instructors/{id}/delete", s.requireMember(s.instructorDelete))
	mux.HandleFunc("GET /account", s.requireAuth(s.accountPage))
	mux.HandleFunc("POST /account", s.requireAuth(s.accountSave))
	mux.HandleFunc("POST /account/switch", s.requireAuth(s.accountSwitch))
	mux.HandleFunc("POST /account/sessions/{id}/signout", s.requireAuth(s.accountSessionSignOut))
	mux.HandleFunc("POST /account/sessions/signout-others", s.requireAuth(s.accountSignOutOthers))
	mux.HandleFunc("POST /account/2fa/start", authLimiter.rateLimited(s.requireAuth(s.twoStepStart)))
	mux.HandleFunc("POST /account/2fa/confirm", authLimiter.rateLimited(s.requireAuth(s.twoStepConfirm)))
	mux.HandleFunc("POST /account/2fa/disable", authLimiter.rateLimited(s.requireAuth(s.twoStepDisable)))
	mux.HandleFunc("GET /account/new-password", s.requireAuth(s.newPasswordForm))
	mux.HandleFunc("POST /account/password", authLimiter.rateLimited(s.requireAuth(s.accountPassword)))

	mux.HandleFunc("POST /programmes", s.requireMember(s.programmeCreate))
	mux.HandleFunc("GET /programmes/{id}", s.requireAuth(s.programmeEdit))
	mux.HandleFunc("POST /programmes/{id}", s.requireMember(s.programmeSave))
	mux.HandleFunc("GET /programmes/{id}/pdf", s.requireAuth(s.programmePDF))
	mux.HandleFunc("GET /programmes/{id}/png", s.requireAuth(s.programmePNG))
	mux.HandleFunc("GET /programmes/{id}/qr.png", s.requireAuth(s.programmeQR))
	mux.HandleFunc("GET /programmes/{id}/copy", s.requireMember(s.copyForm))
	mux.HandleFunc("POST /programmes/{id}/copy", s.requireMember(s.copySubmit))
	mux.HandleFunc("GET /programmes/{id}/reset", s.requireMember(s.programmeResetConfirm))
	mux.HandleFunc("POST /programmes/{id}/reset", s.requireMember(s.programmeReset))
	mux.HandleFunc("POST /programmes/{id}/days/{dayID}/add-half", s.requireMember(s.dayAddHalf))
	mux.HandleFunc("POST /programmes/{id}/days/{dayID}/move", s.requireMember(s.dayMove))
	mux.HandleFunc("POST /programmes/{id}/days/{dayID}/remove-half", s.requireMember(s.dayRemoveHalf))
	mux.HandleFunc("POST /programmes/{id}/closures", s.requireMember(s.closureAdd))
	mux.HandleFunc("POST /programmes/{id}/closures/{closureID}/edit", s.requireMember(s.closureEdit))
	mux.HandleFunc("POST /programmes/{id}/weekend-notes/{noteID}/edit", s.requireMember(s.weekendNoteEdit))
	mux.HandleFunc("POST /programmes/{id}/requirements/{catID}/edit", s.requireMember(s.reqCategoryEdit))
	mux.HandleFunc("POST /programmes/{id}/requirements/{catID}/entries/{entryID}/edit", s.requireMember(s.reqEntryEdit))
	mux.HandleFunc("POST /programmes/{id}/closures/{closureID}/delete", s.requireMember(s.closureDelete))
	mux.HandleFunc("POST /programmes/{id}/weekend-notes", s.requireMember(s.weekendNoteAdd))
	mux.HandleFunc("POST /programmes/{id}/weekend-notes/{noteID}/delete", s.requireMember(s.weekendNoteDelete))
	mux.HandleFunc("POST /programmes/{id}/requirements", s.requireMember(s.reqCategoryAdd))
	mux.HandleFunc("POST /programmes/{id}/requirements/{catID}/delete", s.requireMember(s.reqCategoryDelete))
	mux.HandleFunc("POST /programmes/{id}/requirements/{catID}/entries", s.requireMember(s.reqEntryAdd))
	mux.HandleFunc("POST /programmes/{id}/requirements/{catID}/entries/{entryID}/delete", s.requireMember(s.reqEntryDelete))

	return requestID(s.securityHeaders(maxBody(1<<20, mux)))
}

// maxBody caps request bodies so a POST can't exhaust memory/disk parsing an
// oversized form — there's nothing in this app (no file uploads) that
// legitimately needs more than a tiny form payload.
func maxBody(limit int64, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

// securityHeaders sets a conservative baseline on every response. There are
// no third-party requests anywhere in this app (see layout.html's comment on
// why Google Fonts was dropped), so everything is limited to this origin.
// JavaScript and TypeScript are welcome where they are needed, but only as
// files served from /static/ (script-src 'self'): no inline <script>, no
// inline event handlers, no eval and no third-party scripts. Do not add
// 'unsafe-inline', 'unsafe-eval' or a host to script-src — a test fails if
// you do.
func (s *server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Robots-Tag", "noindex, nofollow")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "geolocation=(), camera=(), microphone=(), payment=(), usb=(), display-capture=(self)")
		csp := "default-src 'self'; style-src 'self'; img-src 'self' data:; " +
			"script-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"
		if s.Cfg.TurnstileSiteKey != "" {
			csp = strings.Replace(csp, "script-src 'self'", "script-src 'self' "+turnstileOrigin, 1) +
				"; frame-src " + turnstileOrigin + "; connect-src 'self' " + turnstileOrigin
		}
		h.Set("Content-Security-Policy", csp)
		// The router sees paths with any reverse-proxy prefix already stripped.
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			h.Set("Cache-Control", "no-store")
		}
		// Only when the operator has told us we're reached over TLS
		// (COOKIE_SECURE, which defaults true) — sending this over plain
		// HTTP would be a lie the browser then enforces incorrectly.
		if s.Auth.CookieSecure() {
			h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	// Healthy means the database answers, not merely that the process is up.
	if err := s.Store.Ping(); err != nil {
		log.Printf("health check failed: %v", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"status": "database unavailable"}`))
		return
	}
	w.Write([]byte(`{"status": "ok"}`))
}

// --- rendering ---------------------------------------------------------

func (s *server) render(w http.ResponseWriter, r *http.Request, page, title string, extra map[string]any) {
	tmpl, ok := s.pages[page]
	if !ok {
		log.Printf("unknown page template %q", page)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	data := map[string]any{
		"Title":        title,
		"User":         userFrom(r.Context()),
		"CSRF":         s.csrfFor(r),
		"Flash":        "",
		"Error":        "",
		"RequestID":    requestIDFrom(r.Context()),
		"TurnstileKey": s.Cfg.TurnstileSiteKey,
	}
	for k, v := range extra {
		data[k] = v
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		log.Printf("template error: %v", err)
	}
}

func (s *server) renderError(w http.ResponseWriter, r *http.Request, status int, title, message string) {
	if status >= 500 {
		// "failed" so the line also lands in a problem report's recent errors.
		log.Printf("request %s failed: %d %s: %s", requestIDFrom(r.Context()), status, title, message)
	}
	w.WriteHeader(status)
	s.render(w, r, "error", title, map[string]any{"Error": message, "ErrorRef": true})
}

// url prefixes an internal path with BasePath for use in redirects — the Go
// equivalent of the "url" template func (urlFunc). Every http.Redirect
// target in this package must go through this; see config.Config.BasePath.
func (s *server) url(path string) string {
	return s.Cfg.BasePath + path
}

// csrfFor returns the token to embed in a page's forms: HMAC-derived from
// the session when logged in, otherwise the request's anon double-submit
// cookie (see ensureAnonCSRFCookie).
func (s *server) csrfFor(r *http.Request) string {
	if tok, _ := r.Context().Value(ctxSessionToken).(string); tok != "" {
		return s.Auth.CSRFToken(tok)
	}
	anon, _ := r.Context().Value(ctxAnonCSRF).(string)
	return anon
}

func (s *server) checkCSRF(r *http.Request) bool {
	submitted := r.FormValue("csrf")
	if tok, _ := r.Context().Value(ctxSessionToken).(string); tok != "" {
		return s.Auth.ValidCSRF(tok, submitted)
	}
	c, err := r.Cookie(anonCSRFCookieName)
	return err == nil && c.Value != "" && subtle.ConstantTimeCompare([]byte(c.Value), []byte(submitted)) == 1
}

func userFrom(ctx context.Context) *auth.User {
	u, _ := ctx.Value(ctxUser).(*auth.User)
	return u
}
