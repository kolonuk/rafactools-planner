package web

import (
	"errors"
	"log"
	"net/http"
	"time"

	"rafactools-planner/internal/auth"
)

// setupOpen lets the setup form through only while the site has no squadron.
// Once the squadron exists the form is closed for good: members are added by
// someone already in the squadron.
func (s *server) setupOpen(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		open, err := s.Auth.SetupOpen()
		if err != nil {
			log.Printf("setup check: %v", err)
			s.renderError(w, r, http.StatusInternalServerError, "Create account", "Something went wrong. Try again.")
			return
		}
		if !open {
			s.renderError(w, r, http.StatusForbidden, "Setup is complete", "This site already has its squadron. If you belong to it, ask a member to add you.")
			return
		}
		next(w, r)
	}
}

func (s *server) setupForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "setup", "Create account", nil)
}

func (s *server) setupSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		s.renderError(w, r, http.StatusBadRequest, "Create account", "Form expired, try again.")
		return
	}
	fail := func(msg string) {
		s.render(w, r, "setup", "Create account", map[string]any{"Error": msg})
	}
	if !s.turnstileOK(r) {
		fail(turnstileFailMsg)
		return
	}
	password := r.FormValue("password")

	yourName, nameErr := auth.CheckDisplayName(r.FormValue("display_name"))
	var userID int64
	err := nameErr
	if err == nil {
		userID, err = s.Auth.CreateFirstAccount(r.FormValue("username"), password, r.FormValue("squadron_number"), r.FormValue("squadron_name"))
	}
	if err != nil {
		fail(err.Error())
		return
	}
	if yourName != "" {
		if err := s.Auth.SetDisplayName(userID, yourName); err != nil {
			log.Printf("set name on setup: %v", err)
		}
	}
	http.Redirect(w, r, s.url("/login?created=1"), http.StatusSeeOther)
}

func (s *server) loginForm(w http.ResponseWriter, r *http.Request) {
	extra := map[string]any{}
	switch {
	case r.URL.Query().Get("deleted") == "1":
		extra["Flash"] = "Your squadron and all its data have been deleted."
	case r.URL.Query().Get("created") == "1":
		extra["Flash"] = "Account created. You can log in now."
	}
	if open, err := s.Auth.SetupOpen(); err == nil {
		extra["SetupOpen"] = open
	}
	s.render(w, r, "login", "Log in", extra)
}

func (s *server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		s.renderError(w, r, http.StatusBadRequest, "Log in", "Form expired, try again.")
		return
	}
	if !s.turnstileOK(r) {
		s.renderError(w, r, http.StatusBadRequest, "Log in", turnstileFailMsg)
		return
	}
	user, err := s.Auth.Authenticate(r.FormValue("username"), r.FormValue("password"))
	if err != nil {
		msg := "Invalid username or password."
		switch {
		case errors.Is(err, auth.ErrAccountInactive), errors.Is(err, auth.ErrTempPasswordExpired):
			// Only reached with the right password, so this says nothing to
			// someone guessing which addresses have accounts.
			msg = err.Error() + "."
		}
		s.renderError(w, r, http.StatusUnauthorized, "Log in", msg)
		return
	}

	// Second factor, for accounts that have turned it on. It is checked only
	// after the password was right, so it says nothing about other addresses.
	if s.Auth.TOTPEnabled(user.ID) {
		if err := s.Auth.VerifyTOTP(user.ID, r.FormValue("code")); err != nil {
			msg := "Enter the 6-digit code from your authenticator app. That code was missing, wrong or already used."
			if errors.Is(err, auth.ErrTOTPLocked) {
				msg = err.Error() + "."
			}
			s.renderError(w, r, http.StatusUnauthorized, "Log in", msg)
			return
		}
	}

	token, expiresAt, err := s.Auth.CreateSessionFor(user.ID, r.UserAgent())
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "Log in", "Something went wrong.")
		return
	}
	s.setSessionCookie(w, token, expiresAt)
	s.ensureThisMonth(user)
	if err := s.Auth.AuditUser(user.ID, auth.AuditLogin, ""); err != nil {
		log.Printf("audit login: %v", err)
	}
	http.Redirect(w, r, s.url("/"), http.StatusSeeOther)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Redirect(w, r, s.url("/"), http.StatusSeeOther)
		return
	}
	_ = s.Auth.DeleteSession(s.sessionToken(r))
	s.setSessionCookie(w, "", time.Time{})
	http.Redirect(w, r, s.url("/login"), http.StatusSeeOther)
}
