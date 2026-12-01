package auth

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Owner tools for members who cannot get in: mark a member inactive (no
// sign-in, no password reset until made active again) or send a temporary
// password by email.

// TempPasswordTTL is how long a temporary password works.
const TempPasswordTTL = 7 * 24 * time.Hour

var (
	ErrSelfAction     = errors.New("you can't do that to your own account; use Your details instead")
	ErrMemberInactive = errors.New("that member is inactive: make them active before sending a password")
)

// SetMemberActive marks a member of the squadron active or inactive. Going
// inactive signs them out everywhere and cancels any reset link or temporary
// password. The acting owner cannot change their own status, and the
// squadron's last active owner cannot be made inactive.
func (s *Service) SetMemberActive(squadronID, targetUserID, actingUserID int64, active bool) error {
	if targetUserID == actingUserID {
		return ErrSelfAction
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var isMaster bool
	err = tx.QueryRow(`SELECT is_master_admin FROM users WHERE id = ? AND squadron_id = ?`, targetUserID, squadronID).Scan(&isMaster)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotMember
	} else if err != nil {
		return fmt.Errorf("lookup member: %w", err)
	}
	if isMaster {
		return ErrNotMember // the site administrator is never managed from a squadron
	}
	if !active {
		last, err := isLastActiveOwner(tx, squadronID, targetUserID)
		if err != nil {
			return err
		}
		if last {
			return ErrLastOwner
		}
	}
	if _, err := tx.Exec(`UPDATE users SET active = ? WHERE id = ? AND squadron_id = ?`, boolInt(active), targetUserID, squadronID); err != nil {
		return err
	}
	if !active {
		for _, q := range []string{
			`DELETE FROM sessions WHERE user_id = ?`,
			`UPDATE users SET must_change_password = 0, temp_password_expires_at = NULL WHERE id = ?`,
		} {
			if _, err := tx.Exec(q, targetUserID); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// TempPassword is a prepared (not yet applied) temporary password. Plain is
// shown to the owner once and is never stored.
type TempPassword struct {
	UserID    int64
	Email     string
	Plain     string
	ExpiresAt time.Time
	hash      string
	squadron  int64
}

// tempAlphabet leaves out look-alike characters (0/O, 1/l/I).
const tempAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func newTempPlain() (string, error) {
	const groups, per = 4, 5
	raw := make([]byte, groups*per)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	var b strings.Builder
	for i, v := range raw {
		if i > 0 && i%per == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(tempAlphabet[int(v)%len(tempAlphabet)])
	}
	return b.String(), nil
}

// PrepareTempPassword checks that an owner may give this member a temporary
// password and makes one, without changing anything yet: the caller then calls
// ApplyTempPassword.
func (s *Service) PrepareTempPassword(squadronID, targetUserID, actingUserID int64) (*TempPassword, error) {
	if targetUserID == actingUserID {
		return nil, ErrSelfAction
	}
	var email string
	var active, isMaster bool
	err := s.db.QueryRow(`SELECT email, active, is_master_admin FROM users WHERE id = ? AND squadron_id = ?`, targetUserID, squadronID).Scan(&email, &active, &isMaster)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotMember
	} else if err != nil {
		return nil, fmt.Errorf("lookup member: %w", err)
	}
	if isMaster {
		return nil, ErrNotMember
	}
	if !active {
		return nil, ErrMemberInactive
	}
	plain, err := newTempPlain()
	if err != nil {
		return nil, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), HashCost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}
	return &TempPassword{UserID: targetUserID, Email: email, Plain: plain, ExpiresAt: time.Now().Add(TempPasswordTTL), hash: string(hash), squadron: squadronID}, nil
}

// ApplyTempPassword makes the prepared password the member's password. They
// are signed out everywhere and at their next
// sign-in they must choose their own password before doing anything else.
func (s *Service) ApplyTempPassword(t *TempPassword) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active bool
	if err := tx.QueryRow(`SELECT active FROM users WHERE id = ? AND squadron_id = ?`, t.UserID, t.squadron).Scan(&active); err != nil || !active {
		return ErrMemberInactive
	}
	if _, err := tx.Exec(`UPDATE users SET password_hash = ?, must_change_password = 1, temp_password_expires_at = ? WHERE id = ?`, t.hash, t.ExpiresAt, t.UserID); err != nil {
		return err
	}
	for _, q := range []string{`DELETE FROM sessions WHERE user_id = ?`} {
		if _, err := tx.Exec(q, t.UserID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
