package web

import (
	"encoding/base64"
	"errors"
	"html/template"
	"log"
	"net/http"
	"strings"

	qrcode "github.com/skip2/go-qrcode"

	"rafactools-planner/internal/auth"
)

// A join link lets one person create an account in the squadron. A member
// makes it; the link and a QR code of it are shown once.

func (s *server) joinURL(token string) string {
	return strings.TrimSuffix(s.Cfg.BaseURL, "/") + "/join/" + token
}

func (s *server) joinLinkCreate(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		s.renderError(w, r, http.StatusBadRequest, "Squadron settings", "Form expired, try again.")
		return
	}
	u := userFrom(r.Context())
	token, err := s.Auth.CreateJoinLink(u.SquadronID, u.ID)
	if err != nil {
		log.Printf("create join link: %v", err)
		s.renderError(w, r, http.StatusInternalServerError, "Squadron settings", "Could not make the link. Try again.")
		return
	}
	s.audit(r, u.SquadronID, auth.AuditMemberAdded, "join link made")
	link := s.joinURL(token)
	png, err := qrcode.Encode(link, qrcode.Medium, 280)
	if err != nil {
		log.Printf("join link qr: %v", err)
		s.renderError(w, r, http.StatusInternalServerError, "Squadron settings", "Could not make the QR code.")
		return
	}
	s.render(w, r, "join_link", "Join link", map[string]any{
		"Link": link,
		// A PNG the server just made from the join link, so it is safe as an image address.
		"QR": template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png)), // #nosec G203
	})
}

func (s *server) joinLinkRevoke(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		s.renderError(w, r, http.StatusBadRequest, "Squadron settings", "Form expired, try again.")
		return
	}
	u := userFrom(r.Context())
	if id, ok := parseID(r, "id"); ok {
		_ = s.Auth.RevokeJoinLink(u.SquadronID, id)
	}
	http.Redirect(w, r, s.url("/squadron#join"), http.StatusSeeOther)
}

func (s *server) joinForm(w http.ResponseWriter, r *http.Request) {
	if err := s.Auth.CheckJoinLink(r.PathValue("token")); err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Join", err.Error()+".")
		return
	}
	s.render(w, r, "join", "Join the squadron", map[string]any{"Token": r.PathValue("token")})
}

func (s *server) joinSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		s.renderError(w, r, http.StatusBadRequest, "Join", "Form expired, try again.")
		return
	}
	if !s.turnstileOK(r) {
		s.renderError(w, r, http.StatusBadRequest, "Join", turnstileFailMsg)
		return
	}
	token := r.PathValue("token")
	yourName, err := auth.CheckDisplayName(r.FormValue("display_name"))
	var userID int64
	if err == nil {
		userID, _, err = s.Auth.JoinWithLink(token, r.FormValue("username"), r.FormValue("password"))
	}
	if err != nil {
		if errors.Is(err, auth.ErrJoinInvalid) {
			s.renderError(w, r, http.StatusBadRequest, "Join", err.Error()+".")
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		s.render(w, r, "join", "Join the squadron", map[string]any{"Token": token, "Error": err.Error()})
		return
	}
	if yourName != "" {
		if err := s.Auth.SetDisplayName(userID, yourName); err != nil {
			log.Printf("set name on join: %v", err)
		}
	}
	sessToken, expiresAt, err := s.Auth.CreateSessionFor(userID, r.UserAgent())
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "Join", "Account created. Please log in.")
		return
	}
	s.setSessionCookie(w, sessToken, expiresAt)
	http.Redirect(w, r, s.url("/"), http.StatusSeeOther)
}
