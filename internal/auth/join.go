package auth

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// ErrJoinInvalid is returned for a join link that is unknown, used, revoked or
// expired. Callers must not say which.
var ErrJoinInvalid = errors.New("that link is invalid, already used or has expired")

// JoinTTL is how long a join link works.
const JoinTTL = 7 * 24 * time.Hour

// JoinLink is a pending join link. The secret itself is not kept, only its hash.
type JoinLink struct {
	ID        int64
	CreatedAt time.Time
	ExpiresAt time.Time
}

func hashJoinToken(token string) string {
	sum := sha256.Sum256([]byte("join:" + token))
	return hex.EncodeToString(sum[:])
}

// CreateJoinLink makes a single-use link that lets one person create an
// account in the squadron. The returned token is shown once.
func (s *Service) CreateJoinLink(squadronID, createdBy int64) (string, error) {
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	_, err = s.db.Exec(`INSERT INTO join_links (squadron_id, token_hash, created_by, expires_at) VALUES (?, ?, ?, ?)`,
		squadronID, hashJoinToken(token), createdBy, time.Now().Add(JoinTTL))
	if err != nil {
		return "", fmt.Errorf("insert join link: %w", err)
	}
	return token, nil
}

// CheckJoinLink says whether a token is a link that can still be used.
func (s *Service) CheckJoinLink(token string) error {
	var used sql.NullTime
	var expires time.Time
	err := s.db.QueryRow(`SELECT expires_at, used_at FROM join_links WHERE token_hash = ?`, hashJoinToken(token)).Scan(&expires, &used)
	if err != nil || used.Valid || time.Now().After(expires) {
		return ErrJoinInvalid
	}
	return nil
}

// JoinWithLink creates the account and uses up the link, in one step.
func (s *Service) JoinWithLink(token, username, password string) (userID, squadronID int64, err error) {
	u, err := CleanUsername(username)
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
	var linkID int64
	var used sql.NullTime
	var expires time.Time
	err = tx.QueryRow(`SELECT id, squadron_id, expires_at, used_at FROM join_links WHERE token_hash = ?`, hashJoinToken(token)).
		Scan(&linkID, &squadronID, &expires, &used)
	if err != nil || used.Valid || time.Now().After(expires) {
		return 0, 0, ErrJoinInvalid
	}
	res, err := tx.Exec(`INSERT INTO users (squadron_id, email, password_hash, role, email_verified_at) VALUES (?, ?, ?, 'owner', CURRENT_TIMESTAMP)`,
		squadronID, u, string(hash))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, 0, ErrEmailTaken
		}
		return 0, 0, fmt.Errorf("insert user: %w", err)
	}
	userID, err = res.LastInsertId()
	if err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(`UPDATE join_links SET used_at = CURRENT_TIMESTAMP WHERE id = ?`, linkID); err != nil {
		return 0, 0, err
	}
	return userID, squadronID, tx.Commit()
}

// PendingJoinLinks lists a squadron's links that can still be used.
func (s *Service) PendingJoinLinks(squadronID int64) ([]JoinLink, error) {
	rows, err := s.db.Query(`SELECT id, created_at, expires_at FROM join_links WHERE squadron_id = ? AND used_at IS NULL AND expires_at > ? ORDER BY id DESC`, squadronID, time.Now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JoinLink
	for rows.Next() {
		var l JoinLink
		if err := rows.Scan(&l.ID, &l.CreatedAt, &l.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// RevokeJoinLink cancels a pending link of the squadron.
func (s *Service) RevokeJoinLink(squadronID, id int64) error {
	_, err := s.db.Exec(`DELETE FROM join_links WHERE id = ? AND squadron_id = ? AND used_at IS NULL`, id, squadronID)
	return err
}
