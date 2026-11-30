package web

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"rafactools-planner/internal/auth"
)

func (s *server) privacyPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "privacy", "Privacy notice", nil)
}

// setupOpen lets the setup form through only while the site has no squadron.
// Once the squadron exists the form is closed for good: everyone else joins by
// invite.
func (s *server) setupOpen(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		open, err := s.Auth.SetupOpen()
		if err != nil {
			log.Printf("setup check: %v", err)
			s.renderError(w, r, http.StatusInternalServerError, "Create account", "Something went wrong. Try again.")
			return
		}
		if !open {
			s.renderError(w, r, http.StatusForbidden, "Setup is complete", "This site already has its squadron. If you belong to it, ask an owner to invite you.")
			return
		}
		next(w, r)
	}
}

func (s *server) setupForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "setup", "Create account", map[string]any{"ClaimDomain": s.Auth.ClaimDomain()})
}

func (s *server) setupSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		s.renderError(w, r, http.StatusBadRequest, "Create account", "Form expired, try again.")
		return
	}
	fail := func(msg string) {
		s.render(w, r, "setup", "Create account", map[string]any{
			"ClaimDomain": s.Auth.ClaimDomain(),
			"Error":       msg,
		})
	}
	if !s.turnstileOK(r) {
		fail(turnstileFailMsg)
		return
	}
	email := r.FormValue("email")
	password := r.FormValue("password")

	yourName, nameErr := auth.CheckDisplayName(r.FormValue("display_name"))
	var token string
	var userID int64
	err := nameErr
	if err == nil {
		userID, token, err = s.Auth.CreateFirstAccount(email, password, r.FormValue("squadron_number"), r.FormValue("squadron_name"))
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

	// token is "" when SKIP_EMAIL_VERIFICATION is set (dev only — see
	// config.Config.SkipEmailVerification): the account is already verified,
	// there's no token to email, and no email gets sent at all.
	if token == "" {
		http.Redirect(w, r, s.url("/login?created=1"), http.StatusSeeOther)
		return
	}

	if err := s.Mail.SendVerification(email, s.Cfg.BaseURL, token); err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "Create account", "Account created, but the confirmation email failed to send. Contact an admin.")
		return
	}
	http.Redirect(w, r, s.url("/check-email?email="+url.QueryEscape(email)), http.StatusSeeOther)
}

func (s *server) checkEmail(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "check_email", "Check your email", map[string]any{"Email": r.URL.Query().Get("email")})
}

func (s *server) verify(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if err := s.Auth.VerifyEmail(token); err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Verify email", "That link is invalid or has expired.")
		return
	}
	http.Redirect(w, r, s.url("/login?verified=1"), http.StatusSeeOther)
}

func (s *server) loginForm(w http.ResponseWriter, r *http.Request) {
	extra := map[string]any{}
	switch {
	case r.URL.Query().Get("verified") == "1":
		extra["Flash"] = "Email confirmed — you can log in now."
	case r.URL.Query().Get("emailchanged") == "1":
		extra["Flash"] = "Your email address has been changed. Sign in with the new one."
	case r.URL.Query().Get("deleted") == "1":
		extra["Flash"] = "Your squadron and all its data have been deleted."
	case r.URL.Query().Get("reset") == "1":
		extra["Flash"] = "Password changed. Log in with your new password."
	case r.URL.Query().Get("created") == "1":
		extra["Flash"] = "Account created — you can log in now (dev mode: no email verification)."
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
	user, err := s.Auth.Authenticate(r.FormValue("email"), r.FormValue("password"))
	if err != nil {
		msg := "Invalid email or password."
		switch {
		case errors.Is(err, auth.ErrEmailNotVerified):
			msg = "Confirm your email first — check your inbox for the verification link."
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

func (s *server) inviteForm(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	inv, err := s.Auth.GetInvite(token)
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Invite", "That invite link is invalid or has expired.")
		return
	}
	sq, err := s.Store.GetSquadron(inv.SquadronID)
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "Invite", "Something went wrong.")
		return
	}
	s.render(w, r, "invite_accept", "Join "+sq.Name, map[string]any{
		"Token": inv.Token, "Email": inv.Email, "Role": inv.Role, "SquadronName": sq.Name,
	})
}

func (s *server) inviteSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		s.renderError(w, r, http.StatusBadRequest, "Invite", "Form expired, try again.")
		return
	}
	if !s.turnstileOK(r) {
		s.renderError(w, r, http.StatusBadRequest, "Invite", turnstileFailMsg)
		return
	}
	token := r.PathValue("token")
	yourName, err := auth.CheckDisplayName(r.FormValue("display_name"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Invite", err.Error())
		return
	}
	userID, _, err := s.Auth.AcceptInvite(token, r.FormValue("password"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Invite", err.Error())
		return
	}
	if yourName != "" {
		if err := s.Auth.SetDisplayName(userID, yourName); err != nil {
			log.Printf("set name on invite: %v", err)
		}
	}
	sessToken, expiresAt, err := s.Auth.CreateSessionFor(userID, r.UserAgent())
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "Invite", "Account created — please log in.")
		return
	}
	s.setSessionCookie(w, sessToken, expiresAt)
	http.Redirect(w, r, s.url("/"), http.StatusSeeOther)
}

func (s *server) forgotForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "forgot", "Forgot your password", nil)
}

// forgotSubmit answers the same way whether or not the address has an
// account, and sends the email in the background so the response time does
// not give the answer away either.
func (s *server) forgotSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		s.renderError(w, r, http.StatusBadRequest, "Forgot your password", "Form expired, try again.")
		return
	}
	email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
	token, send, err := s.Auth.RequestPasswordReset(email)
	if err != nil {
		log.Printf("password reset request: %v", err)
	} else if send {
		go func() {
			if err := s.Mail.SendPasswordReset(email, s.Cfg.BaseURL, token); err != nil {
				log.Printf("password reset email: %v", err)
			}
		}()
	}
	s.render(w, r, "forgot", "Check your email", map[string]any{"Sent": true})
}

func (s *server) resetForm(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if err := s.Auth.CheckPasswordReset(token); err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Reset password", "That password reset link is invalid or has expired. You can ask for a new one.")
		return
	}
	s.render(w, r, "reset", "Choose a new password", map[string]any{"Token": token})
}

func (s *server) resetSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		s.renderError(w, r, http.StatusBadRequest, "Reset password", "Form expired, try again.")
		return
	}
	token := r.PathValue("token")
	err := s.Auth.ResetPassword(token, r.FormValue("password"))
	switch {
	case errors.Is(err, auth.ErrResetInvalid):
		s.renderError(w, r, http.StatusBadRequest, "Reset password", "That password reset link is invalid or has expired. You can ask for a new one.")
		return
	case err != nil:
		// A password the rules refuse leaves the link usable, so show the
		// form again with the reason.
		if r2 := s.Auth.CheckPasswordReset(token); r2 != nil {
			s.renderError(w, r, http.StatusBadRequest, "Reset password", "Something went wrong. Ask for a new link.")
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		s.render(w, r, "reset", "Choose a new password", map[string]any{"Token": token, "Error": err.Error()})
		return
	}
	http.Redirect(w, r, s.url("/login?reset=1"), http.StatusSeeOther)
}
