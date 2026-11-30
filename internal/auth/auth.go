// Package auth handles first-time setup, inviting members, email
// confirmation, login sessions and CSRF tokens.
//
// There are two ways to get an account:
//  1. Setup: while the site has no squadron, one person creates the squadron
//     and its first owner account. The email address must be on the configured
//     RAFAC domain, and still has to be confirmed through an emailed link.
//     Once the squadron exists, setup is closed for good.
//  2. Invite: an owner invites any email address to the squadron. Accepting
//     the invite link creates the account immediately verified: the invite
//     link landing in that inbox is itself the proof, and the owner is
//     vouching for them.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrEmailDomainNotAllowed = errors.New("email must be a RAFAC email address")
	ErrSetupClosed           = errors.New("setup is already done: ask an owner to invite you")
	ErrSquadronNumberInvalid = errors.New("squadron number must be digits only, up to 8 of them")
	ErrEmailTaken            = errors.New("an account with that email already exists")
	ErrInvalidCredentials    = errors.New("invalid email or password")
	ErrEmailNotVerified      = errors.New("email address has not been verified yet")
	ErrTokenInvalid          = errors.New("verification link is invalid or has expired")
	ErrInviteInvalid         = errors.New("invite link is invalid, expired, or already used")
	ErrAccountInactive       = errors.New("this account is inactive: ask an owner of your squadron to make it active again")
	ErrTempPasswordExpired   = errors.New("that temporary password has expired: use \"Forgot your password?\", or ask an owner to send a new one")
)

// squadronNumberPattern is what a squadron number may look like.
var squadronNumberPattern = regexp.MustCompile(`^\d{1,8}$`)

// emailOnDomain reports whether email is a single address on domain.
func emailOnDomain(email, domain string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	domain = strings.ToLower(strings.TrimSpace(domain))
	at := strings.LastIndex(email, "@")
	if at < 1 || domain == "" || email[at+1:] != domain {
		return false
	}
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Address == email
}

type User struct {
	ID              int64
	SquadronID      int64
	Email           string
	DisplayName     string
	Role            string // owner | editor | viewer
	EmailVerifiedAt sql.NullTime

	// Active is false once an owner has marked the member inactive: they cannot
	// sign in or reset their password until reactivated.
	Active bool
	// MustChangePassword is set while the member is using a temporary password
	// an owner sent: every page but the change-password one is closed to them.
	MustChangePassword bool

	// IsMasterAdmin marks the one site-wide administrator account.
	IsMasterAdmin bool
	// ViewingOther is true while a master admin is looking at a squadron
	// other than their own: SquadronID is then that squadron and Role is
	// forced to viewer, so every existing role check makes it read-only.
	ViewingOther       bool
	ViewedSquadronName string
}

func (u User) Verified() bool { return u.EmailVerifiedAt.Valid }
func (u User) IsOwner() bool  { return u.Role == "owner" }
func (u User) CanEdit() bool  { return u.Role == "owner" || u.Role == "editor" }

type Invite struct {
	Token      string
	SquadronID int64
	Email      string
	Role       string
	ExpiresAt  time.Time
	SentAt     time.Time // when it was last emailed
	Accepted   bool
}

type Service struct {
	db                    *sql.DB
	sessionKey            []byte
	secure                bool
	claimDomain           string
	skipEmailVerification bool
	totp                  totpGuard // wrong-code counter for two-step sign-in
}

func NewService(db *sql.DB, sessionKey string, cookieSecure bool, claimDomain string, skipEmailVerification bool) *Service {
	return &Service{
		db: db, sessionKey: []byte(sessionKey), secure: cookieSecure,
		claimDomain: claimDomain, skipEmailVerification: skipEmailVerification,
	}
}

func (s *Service) CookieSecure() bool  { return s.secure }
func (s *Service) ClaimDomain() string { return s.claimDomain }

// SetupOpen reports whether the site still has no squadron, which is the only
// time CreateFirstAccount works. The hidden master-admin squadron does not count.
func (s *Service) SetupOpen() (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM squadrons WHERE number != ?`, MasterHomeNumber).Scan(&n); err != nil {
		return false, err
	}
	return n == 0, nil
}

// CreateFirstAccount creates the site's one squadron and its first user (role
// "owner"). It works only while SetupOpen is true and only for an email on the
// RAFAC domain. number is the squadron number and squadronName its free-text
// display name, e.g. "2491 (Lyneham) Squadron".
func (s *Service) CreateFirstAccount(email, password, number, squadronName string) (userID int64, token string, err error) {
	return s.createOwner(email, password, number, squadronName, true)
}

// createOwner does the work of CreateFirstAccount. onlyFirst is false only in
// tests, which need several squadrons to check that they stay apart.
func (s *Service) createOwner(email, password, number, squadronName string, onlyFirst bool) (userID int64, token string, err error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !emailOnDomain(email, s.claimDomain) {
		return 0, "", ErrEmailDomainNotAllowed
	}
	number = strings.TrimSpace(number)
	if !squadronNumberPattern.MatchString(number) {
		return 0, "", ErrSquadronNumberInvalid
	}
	if err := checkPassword(password); err != nil {
		return 0, "", err
	}
	squadronName = strings.TrimSpace(squadronName)
	if squadronName == "" {
		squadronName = number + " Squadron"
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), HashCost)
	if err != nil {
		return 0, "", fmt.Errorf("hash password: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()

	// One statement checks and inserts, so two people setting up at once
	// cannot both succeed.
	insert := `INSERT INTO squadrons (number, name) SELECT ?1, ?2`
	if onlyFirst {
		insert += ` WHERE NOT EXISTS (SELECT 1 FROM squadrons WHERE number != ?3)`
	}
	args := []any{number, squadronName}
	if onlyFirst {
		args = append(args, MasterHomeNumber)
	}
	res, err := tx.Exec(insert, args...)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, "", ErrSetupClosed
		}
		return 0, "", fmt.Errorf("insert squadron: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, "", ErrSetupClosed
	}
	squadronID, err := res.LastInsertId()
	if err != nil {
		return 0, "", err
	}

	// SkipEmailVerification (dev only — see config.Config) marks the owner
	// verified immediately instead of going through the token+email dance,
	// so setting up needs nothing but this form. Never set outside
	// dev: it removes the one check that the setup email is real.
	userInsert := `INSERT INTO users (squadron_id, email, password_hash, role) VALUES (?, ?, ?, 'owner')`
	if s.skipEmailVerification {
		userInsert = `INSERT INTO users (squadron_id, email, password_hash, role, email_verified_at) VALUES (?, ?, ?, 'owner', CURRENT_TIMESTAMP)`
	}
	res, err = tx.Exec(userInsert, squadronID, email, string(hash))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, "", ErrEmailTaken
		}
		return 0, "", fmt.Errorf("insert user: %w", err)
	}
	userID, err = res.LastInsertId()
	if err != nil {
		return 0, "", err
	}

	if !s.skipEmailVerification {
		token, err = randomToken()
		if err != nil {
			return 0, "", err
		}
		if _, err := tx.Exec(`INSERT INTO email_verifications (token, user_id, expires_at) VALUES (?, ?, ?)`,
			token, userID, time.Now().Add(24*time.Hour)); err != nil {
			return 0, "", fmt.Errorf("insert verification token: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, "", err
	}
	return userID, token, nil
}

// VerifyEmail consumes a verification token and marks the owning user as
// verified. Tokens are single-use and expire after 24h.
func (s *Service) VerifyEmail(token string) error {
	var userID int64
	var expiresAt time.Time
	err := s.db.QueryRow(`SELECT user_id, expires_at FROM email_verifications WHERE token = ?`, token).
		Scan(&userID, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTokenInvalid
	} else if err != nil {
		return fmt.Errorf("lookup token: %w", err)
	}
	if time.Now().After(expiresAt) {
		return ErrTokenInvalid
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`UPDATE users SET email_verified_at = CURRENT_TIMESTAMP WHERE id = ?`, userID); err != nil {
		return fmt.Errorf("mark verified: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM email_verifications WHERE token = ?`, token); err != nil {
		return fmt.Errorf("consume token: %w", err)
	}
	return tx.Commit()
}

const inviteTTL = 7 * 24 * time.Hour

// CreateInvite lets any existing member invite an arbitrary email address
// into their squadron. role must be "owner", "editor" or "viewer".
func (s *Service) CreateInvite(squadronID, invitedBy int64, email, role string) (token string, err error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if addr, perr := mail.ParseAddress(email); perr != nil || addr.Address != email {
		return "", errors.New("invalid email address")
	}
	switch role {
	case "owner", "editor", "viewer":
	default:
		return "", fmt.Errorf("invalid role %q", role)
	}

	token, err = randomToken()
	if err != nil {
		return "", err
	}
	_, err = s.db.Exec(`INSERT INTO invites (token, squadron_id, email, role, invited_by, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
		token, squadronID, email, role, invitedBy, time.Now().Add(inviteTTL))
	if err != nil {
		return "", fmt.Errorf("insert invite: %w", err)
	}
	return token, nil
}

func (s *Service) GetInvite(token string) (*Invite, error) {
	var inv Invite
	var accepted sql.NullTime
	err := s.db.QueryRow(`SELECT token, squadron_id, email, role, expires_at, accepted_at FROM invites WHERE token = ?`, token).
		Scan(&inv.Token, &inv.SquadronID, &inv.Email, &inv.Role, &inv.ExpiresAt, &accepted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInviteInvalid
	} else if err != nil {
		return nil, fmt.Errorf("lookup invite: %w", err)
	}
	inv.Accepted = accepted.Valid
	if inv.Accepted || time.Now().After(inv.ExpiresAt) {
		return nil, ErrInviteInvalid
	}
	return &inv, nil
}

// AcceptInvite creates the invited user, already verified, and consumes the
// invite. The account is tied to the invite's squadron and role.
func (s *Service) AcceptInvite(token, password string) (userID int64, squadronID int64, err error) {
	inv, err := s.GetInvite(token)
	if err != nil {
		return 0, 0, err
	}
	if err := checkPassword(password); err != nil {
		return 0, 0, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), HashCost)
	if err != nil {
		return 0, 0, fmt.Errorf("hash password: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	res, err := tx.Exec(`INSERT INTO users (squadron_id, email, password_hash, role, email_verified_at) VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		inv.SquadronID, inv.Email, string(hash), inv.Role)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, 0, ErrEmailTaken
		}
		return 0, 0, fmt.Errorf("insert invited user: %w", err)
	}
	userID, err = res.LastInsertId()
	if err != nil {
		return 0, 0, err
	}

	if _, err := tx.Exec(`UPDATE invites SET accepted_at = CURRENT_TIMESTAMP WHERE token = ?`, token); err != nil {
		return 0, 0, fmt.Errorf("mark invite accepted: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return userID, inv.SquadronID, nil
}

// PendingInvites lists unaccepted, unexpired invites for a squadron's admin UI.
func (s *Service) PendingInvites(squadronID int64) ([]Invite, error) {
	rows, err := s.db.Query(`
		SELECT token, squadron_id, email, role, expires_at, sent_at, created_at FROM invites
		WHERE squadron_id = ? AND accepted_at IS NULL AND expires_at > CURRENT_TIMESTAMP
		ORDER BY created_at DESC`, squadronID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Invite
	for rows.Next() {
		var inv Invite
		var sent sql.NullTime
		var created time.Time
		if err := rows.Scan(&inv.Token, &inv.SquadronID, &inv.Email, &inv.Role, &inv.ExpiresAt, &sent, &created); err != nil {
			return nil, err
		}
		inv.SentAt = created
		if sent.Valid {
			inv.SentAt = sent.Time
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

// ErrInviteTooSoon is returned when an invitation is sent again too soon after the last time.
var ErrInviteTooSoon = errors.New("that invitation was sent a few minutes ago: wait a little before sending it again")

// resendWait is how long must pass before an invitation can be sent again.
const resendWait = 10 * time.Minute

// ResendInvite starts a pending invitation of the squadron afresh: the same link, a new seven
// days, and a new "sent" time. It returns the invite for the caller to email.
func (s *Service) ResendInvite(squadronID int64, token string) (*Invite, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var inv Invite
	var sent sql.NullTime
	var created time.Time
	err = tx.QueryRow(`SELECT token, squadron_id, email, role, sent_at, created_at FROM invites
		WHERE token = ? AND squadron_id = ? AND accepted_at IS NULL`, token, squadronID).
		Scan(&inv.Token, &inv.SquadronID, &inv.Email, &inv.Role, &sent, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInviteInvalid
	} else if err != nil {
		return nil, err
	}
	last := created
	if sent.Valid {
		last = sent.Time
	}
	if time.Since(last) < resendWait {
		return nil, ErrInviteTooSoon
	}
	now := time.Now().UTC()
	inv.ExpiresAt, inv.SentAt = now.Add(inviteTTL), now
	if _, err := tx.Exec(`UPDATE invites SET sent_at = ?, expires_at = ? WHERE token = ?`, now, inv.ExpiresAt, token); err != nil {
		return nil, err
	}
	return &inv, tx.Commit()
}

// RevokeInvite deletes a pending invite, scoped to the squadron so one
// squadron can't revoke another's.
func (s *Service) RevokeInvite(squadronID int64, token string) error {
	_, err := s.db.Exec(`DELETE FROM invites WHERE token = ? AND squadron_id = ?`, token, squadronID)
	return err
}

// ListMembers returns every user belonging to a squadron, for the squadron
// settings page.
func (s *Service) ListMembers(squadronID int64) ([]User, error) {
	rows, err := s.db.Query(`SELECT id, squadron_id, email, display_name, role, email_verified_at, active FROM users WHERE squadron_id = ? ORDER BY role, email`, squadronID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.SquadronID, &u.Email, &u.DisplayName, &u.Role, &u.EmailVerifiedAt, &u.Active); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

var (
	ErrLastOwner   = errors.New("can't remove or demote the squadron's only owner")
	ErrNotMember   = errors.New("that user isn't a member of this squadron")
	ErrInvalidRole = errors.New("invalid role")
)

// isLastActiveOwner reports whether target is an active owner and the squadron
// has no other active owner: removing, demoting or deactivating them would
// leave nobody who can manage it. An inactive owner does not count either way.
func isLastActiveOwner(q interface {
	QueryRow(query string, args ...any) *sql.Row
}, squadronID, targetID int64) (bool, error) {
	var targetActiveOwner int
	if err := q.QueryRow(`SELECT COUNT(*) FROM users WHERE id = ? AND squadron_id = ? AND role = 'owner' AND active = 1`, targetID, squadronID).Scan(&targetActiveOwner); err != nil {
		return false, err
	}
	if targetActiveOwner == 0 {
		return false, nil
	}
	var others int
	err := q.QueryRow(`SELECT COUNT(*) FROM users WHERE squadron_id = ? AND role = 'owner' AND active = 1 AND id != ?`, squadronID, targetID).Scan(&others)
	return others == 0, err
}

// SetMemberRole changes a squadron member's role. Refuses to demote the
// squadron's last owner — there'd be nobody left who could invite, remove,
// or change anyone's role, including re-promoting themselves.
func (s *Service) SetMemberRole(squadronID, targetUserID int64, newRole string) error {
	switch newRole {
	case "owner", "editor", "viewer":
	default:
		return ErrInvalidRole
	}

	// One transaction for the check and the change. The app uses a single
	// database connection, so nothing else can run in between: two owners
	// demoting each other at the same moment cannot both pass the check.
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var currentRole string
	err = tx.QueryRow(`SELECT role FROM users WHERE id = ? AND squadron_id = ?`, targetUserID, squadronID).Scan(&currentRole)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotMember
	} else if err != nil {
		return fmt.Errorf("lookup member: %w", err)
	}
	if currentRole == "owner" && newRole != "owner" {
		last, err := isLastActiveOwner(tx, squadronID, targetUserID)
		if err != nil {
			return err
		}
		if last {
			return ErrLastOwner
		}
	}
	if _, err := tx.Exec(`UPDATE users SET role = ? WHERE id = ? AND squadron_id = ?`, newRole, targetUserID, squadronID); err != nil {
		return err
	}
	return tx.Commit()
}

// RemoveMember deletes a member from a squadron (cascades to their sessions
// — see the users FK). Refuses to remove the last owner, same reasoning as
// SetMemberRole.
func (s *Service) RemoveMember(squadronID, targetUserID int64) error {
	// Check and delete in one transaction, for the same reason as SetMemberRole.
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var role string
	err = tx.QueryRow(`SELECT role FROM users WHERE id = ? AND squadron_id = ?`, targetUserID, squadronID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotMember
	} else if err != nil {
		return fmt.Errorf("lookup member: %w", err)
	}
	if role == "owner" {
		last, err := isLastActiveOwner(tx, squadronID, targetUserID)
		if err != nil {
			return err
		}
		if last {
			return ErrLastOwner
		}
	}

	// Rows that point at this user without a cascade would make the delete
	// fail (programmes.created_by, invites.invited_by), so clear them first:
	// the programmes stay, just without a creator, and invites this person
	// sent are withdrawn.
	if _, err := tx.Exec(`UPDATE programmes SET created_by = NULL WHERE created_by = ?`, targetUserID); err != nil {
		return fmt.Errorf("detach programmes: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM invites WHERE invited_by = ?`, targetUserID); err != nil {
		return fmt.Errorf("withdraw invites: %w", err)
	}
	res, err := tx.Exec(`DELETE FROM users WHERE id = ? AND squadron_id = ?`, targetUserID, squadronID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotMember
	}
	return tx.Commit()
}

// Authenticate checks email+password and requires a verified address.
func (s *Service) Authenticate(email, password string) (*User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	var u User
	var hash string
	var tempExpires sql.NullTime
	err := s.db.QueryRow(`SELECT id, squadron_id, email, display_name, role, password_hash, email_verified_at, active, is_master_admin, must_change_password, temp_password_expires_at FROM users WHERE email = ?`, email).
		Scan(&u.ID, &u.SquadronID, &u.Email, &u.DisplayName, &u.Role, &hash, &u.EmailVerifiedAt, &u.Active, &u.IsMasterAdmin, &u.MustChangePassword, &tempExpires)
	if errors.Is(err, sql.ErrNoRows) {
		// Burn the same bcrypt time as a real check so response latency
		// doesn't reveal which emails have accounts.
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return nil, ErrInvalidCredentials
	} else if err != nil {
		return nil, fmt.Errorf("lookup user: %w", err)
	}

	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		_ = s.AuditUser(u.ID, AuditLoginFailed, "")
		return nil, ErrInvalidCredentials
	}
	if !u.Active {
		return nil, ErrAccountInactive
	}
	if u.MustChangePassword && tempExpires.Valid && time.Now().After(tempExpires.Time) {
		return nil, ErrTempPasswordExpired
	}
	if !u.Verified() {
		return nil, ErrEmailNotVerified
	}
	return &u, nil
}

// HashCost is the bcrypt cost of every password hash the app makes. It is
// bcrypt's default in production and is only ever lowered by tests, where
// signing in hundreds of times under the race detector would otherwise take
// minutes. Nothing outside tests may change it.
var HashCost = bcrypt.DefaultCost

var (
	dummyOnce sync.Once
	dummy     []byte
)

// dummyHash is a valid bcrypt hash (of a fixed value) used to equalise
// Authenticate's timing for unknown emails. It is made at the current HashCost
// the first time it is needed, so it always costs the same as a real hash.
func dummyHash() []byte {
	dummyOnce.Do(func() { dummy, _ = bcrypt.GenerateFromPassword([]byte("timing-equaliser"), HashCost) })
	return dummy
}

const sessionTTL = 30 * 24 * time.Hour

// CreateSession starts a session without recording a browser; the web layer
// uses CreateSessionFor.
func (s *Service) CreateSession(userID int64) (token string, expiresAt time.Time, err error) {
	return s.CreateSessionFor(userID, "")
}

func (s *Service) DeleteSession(token string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token = ?`, token)
	return err
}

// UserBySession resolves a session cookie value to its user, or nil if the
// session is missing/expired.
func (s *Service) UserBySession(token string) (*User, error) {
	if token == "" {
		return nil, nil
	}
	var u User
	var expiresAt time.Time
	var acting sql.NullInt64
	var actingName string
	err := s.db.QueryRow(`
		SELECT u.id, u.squadron_id, u.email, u.display_name, u.role, u.email_verified_at, se.expires_at,
		       u.is_master_admin, se.acting_squadron_id, COALESCE(sq.name, ''), u.active, u.must_change_password
		FROM sessions se JOIN users u ON u.id = se.user_id
		LEFT JOIN squadrons sq ON sq.id = se.acting_squadron_id
		WHERE se.token = ?`, token).
		Scan(&u.ID, &u.SquadronID, &u.Email, &u.DisplayName, &u.Role, &u.EmailVerifiedAt, &expiresAt,
			&u.IsMasterAdmin, &acting, &actingName, &u.Active, &u.MustChangePassword)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("lookup session: %w", err)
	}
	if !u.Active {
		_ = s.DeleteSession(token) // marked inactive since they signed in
		return nil, nil
	}
	if time.Now().After(expiresAt) {
		_ = s.DeleteSession(token)
		return nil, nil
	}
	s.touchSession(token)
	// Only the master admin can have an acting squadron, and while they look
	// at another squadron they are a viewer there: every handler that scopes
	// by u.SquadronID and checks u.Role then shows that squadron read-only,
	// with no other code needing to know.
	if u.IsMasterAdmin && acting.Valid && acting.Int64 != u.SquadronID {
		u.SquadronID = acting.Int64
		u.Role = "viewer"
		u.ViewingOther = true
		u.ViewedSquadronName = actingName
	}
	return &u, nil
}

// CSRFToken derives a token from the session cookie value so a page refresh
// doesn't need a DB write — it's valid exactly as long as the session is.
func (s *Service) CSRFToken(sessionToken string) string {
	mac := hmac.New(sha256.New, s.sessionKey)
	mac.Write([]byte("csrf:" + sessionToken))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Service) ValidCSRF(sessionToken, submitted string) bool {
	expected := s.CSRFToken(sessionToken)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(submitted)) == 1
}

// Password rule violations, as values so callers can recognise them.
var (
	ErrPasswordShort = errors.New("password must be at least 12 characters")
	ErrPasswordLong  = errors.New("password must be at most 72 characters")
)

// checkPassword enforces 12-72 bytes. bcrypt silently ignores everything past
// 72 bytes (and newer x/crypto refuses outright), so a longer password would
// either be weaker than it looks or fail with an internal error message.
func checkPassword(password string) error {
	switch {
	case len(password) < 12:
		return ErrPasswordShort
	case len(password) > 72:
		return ErrPasswordLong
	}
	return nil
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// ErrDisplayName is returned for a display name that is too long or contains
// control characters.
var ErrDisplayName = errors.New("your name must be at most 80 characters, with no control characters")

// CheckDisplayName tidies a display name (blank is allowed) and returns it, or
// ErrDisplayName if it is too long or has control characters.
func CheckDisplayName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if len([]rune(name)) > 80 {
		return "", ErrDisplayName
	}
	for _, r := range name {
		if r < ' ' || r == 0x7f {
			return "", ErrDisplayName
		}
	}
	return name, nil
}

// SetDisplayName sets how a person appears in member lists and in the
// grid's Instructor suggestions. Blank clears it (their email is shown).
func (s *Service) SetDisplayName(userID int64, name string) error {
	name, err := CheckDisplayName(name)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE users SET display_name = ? WHERE id = ?`, name, userID)
	return err
}
