package auth

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rafactools-planner/internal/db"
)

const (
	testDomain = "rafac.mod.gov.uk"
	goodPW     = "twelve-chars!"
)

func newService(t *testing.T, _ bool) (*Service, *sql.DB) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return NewService(d, "unit-test-session-key-0123456789abcdef", false), d
}

func claimVerified(t *testing.T, s *Service, number string) (email string, userID int64) {
	t.Helper()
	email = "oc." + number + "@" + testDomain
	id, err := s.ClaimSquadron(email, goodPW, "")
	if err != nil {
		t.Fatal(err)
	}
	return email, id
}

func TestCreateFirstAccount(t *testing.T) {
	s, d := newService(t, true)
	if open, err := s.SetupOpen(); err != nil || !open {
		t.Fatalf("SetupOpen on an empty site = %v, %v; want true", open, err)
	}
	for _, bad := range []string{"", "ab", "has space", "UPPER NOT ok", "a/b", strings.Repeat("x", 41)} {
		if _, err := s.CreateFirstAccount(bad, goodPW, "1234", ""); err != ErrUsernameInvalid {
			t.Errorf("username %q: err = %v, want ErrUsernameInvalid", bad, err)
		}
	}
	for _, bad := range []string{"", "12a", "123456789", "-1"} {
		if _, err := s.CreateFirstAccount("a.b@"+testDomain, goodPW, bad, ""); err != ErrSquadronNumberInvalid {
			t.Errorf("number %q: err = %v, want ErrSquadronNumberInvalid", bad, err)
		}
	}
	if rowCount(t, d, "squadrons") != 0 {
		t.Fatal("a refused setup left a squadron behind")
	}
	if _, err := s.CreateFirstAccount("a.b@"+testDomain, goodPW, "1234", "Test Sqn"); err != nil {
		t.Fatalf("first account: %v", err)
	}
	if open, _ := s.SetupOpen(); open {
		t.Error("SetupOpen is still true after the squadron was created")
	}
	if _, err := s.CreateFirstAccount("c.d@"+testDomain, goodPW, "4321", ""); err != ErrSetupClosed {
		t.Errorf("second setup: err = %v, want ErrSetupClosed", err)
	}
	if n := rowCount(t, d, "squadrons"); n != 1 {
		t.Errorf("squadrons = %d, want 1", n)
	}
}

func TestClaimSquadron(t *testing.T) {
	s, d := newService(t, false)

	t.Run("password length boundary", func(t *testing.T) {
		if _, err := s.ClaimSquadron("oc.1@"+testDomain, strings.Repeat("a", 11), ""); err == nil {
			t.Error("11-char password accepted")
		}
		if _, err := s.ClaimSquadron("oc.1@"+testDomain, strings.Repeat("a", 12), ""); err != nil {
			t.Errorf("12-char password rejected: %v", err)
		}
	})

	t.Run("default squadron name", func(t *testing.T) {
		var name string
		d.QueryRow(`SELECT name FROM squadrons WHERE number = '1'`).Scan(&name)
		if name != "1 Squadron" {
			t.Errorf("name = %q", name)
		}
	})

	t.Run("password is stored hashed", func(t *testing.T) {
		var hash string
		d.QueryRow(`SELECT password_hash FROM users WHERE email = 'oc.1@` + testDomain + `'`).Scan(&hash)
		if hash == strings.Repeat("a", 12) || !strings.HasPrefix(hash, "$2") {
			t.Errorf("password not bcrypt-hashed: %q", hash)
		}
	})

	t.Run("duplicate squadron", func(t *testing.T) {
		if _, err := s.ClaimSquadron("snco.1@"+testDomain, goodPW, ""); err != ErrSetupClosed {
			t.Errorf("err = %v, want ErrSetupClosed", err)
		}
	})

	t.Run("failed claim leaves nothing behind", func(t *testing.T) {
		// An invite can register any address, including one that looks like
		// a claim address for a squadron nobody has claimed. Claiming that
		// squadron then inserts the squadron row, fails on the user row
		// (email taken) and must roll the squadron back.
		var sqID, ownerID int64
		d.QueryRow(`SELECT squadron_id, id FROM users WHERE email = 'oc.1@' || ?`, testDomain).Scan(&sqID, &ownerID)
		if _, err := s.addMember(sqID, ownerID, "oc.61@"+testDomain, goodPW); err != nil {
			t.Fatal(err)
		}
		before := rowCount(t, d, "squadrons")
		if _, err := s.ClaimSquadron("oc.61@"+testDomain, goodPW, ""); err != ErrEmailTaken {
			t.Fatalf("err = %v, want ErrEmailTaken", err)
		}
		if after := rowCount(t, d, "squadrons"); after != before {
			t.Errorf("squadrons %d -> %d: orphan row left by failed claim", before, after)
		}
	})
}

func rowCount(t *testing.T, d *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Many people racing to set the site up: exactly one must win.
func TestCreateFirstAccountIsRaceSafe(t *testing.T) {
	s, d := newService(t, true)
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.CreateFirstAccount(fmt.Sprintf("person.%d@%s", i, testDomain), goodPW, fmt.Sprintf("%d", 70+i), "")
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	wins := 0
	for err := range results {
		if err == nil {
			wins++
		} else if err != ErrSetupClosed {
			t.Errorf("unexpected error: %v", err)
		}
	}
	if wins != 1 || rowCount(t, d, "squadrons") != 1 {
		t.Fatalf("wins=%d squadrons=%d, want 1/1", wins, rowCount(t, d, "squadrons"))
	}
}

func TestAuthenticate(t *testing.T) {
	s, _ := newService(t, false)
	email, _ := claimVerified(t, s, "20")

	u, err := s.Authenticate("  "+strings.ToUpper(email), goodPW)
	if err != nil || u.Role != "owner" || u.Email != email {
		t.Fatalf("Authenticate = %+v, %v", u, err)
	}
	for name, pw := range map[string]string{"wrong": "wrong-password!", "empty": "", "case-changed": strings.ToUpper(goodPW), "prefix": goodPW[:6]} {
		if _, err := s.Authenticate(email, pw); err != ErrInvalidCredentials {
			t.Errorf("%s password: %v", name, err)
		}
	}
	if _, err := s.Authenticate("ghost@example.org", goodPW); err != ErrInvalidCredentials {
		t.Errorf("unknown user: %v", err)
	}
	// SQL metacharacters are just data.
	if _, err := s.Authenticate("' OR '1'='1", "x"); err != ErrInvalidCredentials {
		t.Errorf("sql-ish email: %v", err)
	}
}

// Unknown-email logins must still pay for a bcrypt comparison, otherwise
// response time reveals which addresses have accounts.
func TestAuthenticateUnknownUserCostsABcrypt(t *testing.T) {
	if testing.Short() {
		t.Skip("timing test")
	}
	s, _ := newService(t, false)
	email, _ := claimVerified(t, s, "21")

	best := func(f func()) time.Duration {
		min := time.Hour
		for i := 0; i < 3; i++ {
			st := time.Now()
			f()
			if d := time.Since(st); d < min {
				min = d
			}
		}
		return min
	}
	known := best(func() { s.Authenticate(email, "wrong-password!") })
	unknown := best(func() { s.Authenticate("ghost@example.org", "wrong-password!") })
	if unknown < known/4 {
		t.Errorf("unknown-user login took %v vs %v for a real user: timing oracle", unknown, known)
	}
}

func TestSessions(t *testing.T) {
	s, d := newService(t, false)
	_, uid := claimVerified(t, s, "30")

	tok, exp, err := s.CreateSession(uid)
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) != 64 || time.Until(exp) < 29*24*time.Hour || time.Until(exp) > 31*24*time.Hour {
		t.Errorf("token len %d, expiry in %v", len(tok), time.Until(exp))
	}
	tok2, _, _ := s.CreateSession(uid)
	if tok == tok2 {
		t.Fatal("session tokens repeat")
	}

	if u, err := s.UserBySession(tok); err != nil || u == nil || u.ID != uid {
		t.Fatalf("UserBySession = %+v, %v", u, err)
	}
	if u, _ := s.UserBySession(""); u != nil {
		t.Error("empty token resolved to a user")
	}
	if u, _ := s.UserBySession("0000"); u != nil {
		t.Error("unknown token resolved to a user")
	}

	if err := s.DeleteSession(tok); err != nil {
		t.Fatal(err)
	}
	if u, _ := s.UserBySession(tok); u != nil {
		t.Error("deleted session still valid")
	}
	if u, _ := s.UserBySession(tok2); u == nil {
		t.Error("deleting one session killed another")
	}

	d.Exec(`UPDATE sessions SET expires_at = ?`, time.Now().Add(-time.Second))
	if u, _ := s.UserBySession(tok2); u != nil {
		t.Error("expired session accepted")
	}
	if rowCount(t, d, "sessions") != 0 {
		t.Error("expired session not purged on use")
	}

	t.Run("deleting the user's squadron cascades to sessions", func(t *testing.T) {
		tk, _, _ := s.CreateSession(uid)
		d.Exec(`DELETE FROM squadrons`)
		if u, _ := s.UserBySession(tk); u != nil {
			t.Error("session survived user deletion")
		}
	})
}

func TestCSRFTokens(t *testing.T) {
	s, _ := newService(t, false)
	a, b := s.CSRFToken("session-a"), s.CSRFToken("session-b")
	if a == b || a != s.CSRFToken("session-a") {
		t.Fatal("CSRF token must be deterministic per session and differ between sessions")
	}
	if len(a) != 64 {
		t.Errorf("token length %d", len(a))
	}
	if !s.ValidCSRF("session-a", a) {
		t.Error("own token rejected")
	}
	for name, bad := range map[string]string{"other session": b, "empty": "", "truncated": a[:63], "upper-cased": strings.ToUpper(a), "padded": a + "0"} {
		if s.ValidCSRF("session-a", bad) {
			t.Errorf("%s token accepted", name)
		}
	}
	// Different server key => different token (rotating SESSION_KEY invalidates forms).
	other := NewService(nil, "a-completely-different-key-0123456789", false)
	if other.CSRFToken("session-a") == a {
		t.Error("token independent of server key")
	}
}

func TestRandomTokensAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 2000; i++ {
		tk, err := randomToken()
		if err != nil || len(tk) != 64 || seen[tk] {
			t.Fatalf("token %q err=%v dup=%v", tk, err, seen[tk])
		}
		seen[tk] = true
	}
}

func TestCanEdit(t *testing.T) {
	if !(User{Role: "owner"}).CanEdit() || (User{Role: "viewer"}).CanEdit() {
		t.Error("only a viewing master admin may not edit")
	}
}

func TestPasswordLengthBounds(t *testing.T) {
	s, _ := newService(t, true)
	// bcrypt only uses the first 72 bytes; refuse longer ones with a clear
	// message instead of leaking "bcrypt: password length exceeds 72 bytes".
	_, err := s.ClaimSquadron("oc.80@"+testDomain, strings.Repeat("a", 73), "")
	if err == nil || strings.Contains(err.Error(), "bcrypt") || !strings.Contains(err.Error(), "72") {
		t.Errorf("73-byte password: %v (want a friendly message mentioning 72)", err)
	}
	if _, err := s.ClaimSquadron("oc.81@"+testDomain, strings.Repeat("a", 72), ""); err != nil {
		t.Errorf("72-byte password rejected: %v", err)
	}
	// Multi-byte characters count by bytes, which is what bcrypt truncates on.
	if _, err := s.ClaimSquadron("oc.82@"+testDomain, strings.Repeat("é", 37), ""); err == nil {
		t.Error("74-byte password of 37 characters accepted")
	}

	var sqID, ownerID int64
	s.db.QueryRow(`SELECT squadron_id, id FROM users LIMIT 1`).Scan(&sqID, &ownerID)
	tok, _ := s.CreateJoinLink(sqID, ownerID)
	if _, _, err := s.JoinWithLink(tok, "long.pw", strings.Repeat("a", 73)); err == nil || strings.Contains(err.Error(), "bcrypt") {
		t.Errorf("joining with 73 bytes: %v", err)
	}
	if err := s.CheckJoinLink(tok); err != nil {
		t.Error("join link used up by a rejected password")
	}
}
