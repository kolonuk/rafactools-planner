package auth

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// A squadron with an owner and an invited editor (not on the claim domain).
func squadronWithEditor(t *testing.T) (svc *Service, sq, ownerID, editorID int64) {
	t.Helper()
	svc = newTestService(t)
	ownerID, err := svc.ClaimSquadron("snco.1234@rafac.mod.gov.uk", "ownerpassword1", "A")
	if err != nil {
		t.Fatal(err)
	}
	svc.db.QueryRow(`SELECT squadron_id FROM users WHERE id = ?`, ownerID).Scan(&sq)
	editorID, err = svc.addMember(sq, ownerID, "ed@example.org", "editorpassword1")
	if err != nil {
		t.Fatal(err)
	}
	return svc, sq, ownerID, editorID
}

func TestInactiveMemberCannotSignInOrReset(t *testing.T) {
	svc, sq, owner, editor := squadronWithEditor(t)
	sess, _, _ := svc.CreateSession(editor)

	if err := svc.SetMemberActive(sq, editor, owner, false); err != nil {
		t.Fatal(err)
	}
	if u, _ := svc.UserBySession(sess); u != nil {
		t.Error("an inactive member's existing session still works")
	}
	if _, err := svc.Authenticate("ed@example.org", "editorpassword1"); !errors.Is(err, ErrAccountInactive) {
		t.Errorf("right password, inactive = %v, want ErrAccountInactive", err)
	}
	if _, err := svc.Authenticate("ed@example.org", "wrong password here"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("wrong password, inactive = %v: it must not reveal the status", err)
	}

	if err := svc.SetMemberActive(sq, editor, owner, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate("ed@example.org", "editorpassword1"); err != nil {
		t.Errorf("after reactivation: %v", err)
	}
}

func TestDeactivationGuards(t *testing.T) {
	svc, sq, owner, editor := squadronWithEditor(t)
	if err := svc.SetMemberActive(sq, owner, owner, false); !errors.Is(err, ErrSelfAction) {
		t.Errorf("self = %v", err)
	}
	// With a second member, the first can be switched off.
	if err := svc.SetMemberActive(sq, owner, editor, false); err != nil {
		t.Errorf("deactivating one of two = %v", err)
	}
	if err := svc.SetMemberActive(sq, owner, editor, true); err != nil {
		t.Errorf("reactivating = %v", err)
	}
	if err := svc.RemoveMember(sq, editor); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetMemberActive(sq, owner, editor, false); !errors.Is(err, ErrNotMember) && !errors.Is(err, ErrLastOwner) {
		t.Errorf("the only member = %v, want it refused", err)
	}
	if err := svc.SetMemberActive(sq, 99999, owner, false); !errors.Is(err, ErrNotMember) {
		t.Errorf("unknown = %v", err)
	}
	// Another squadron's member is not reachable.
	other, _ := svc.ClaimSquadron("snco.4321@rafac.mod.gov.uk", "ownerpassword1", "B")
	if err := svc.SetMemberActive(sq, other, owner, false); !errors.Is(err, ErrNotMember) {
		t.Errorf("another squadron's member = %v", err)
	}

	// With a second owner, either can be deactivated, and an inactive owner
	// does not count as one: the remaining owner is then the last.
	second, _ := svc.addMember(sq, owner, "second@example.org", "secondpassword12")
	if err := svc.SetMemberActive(sq, second, owner, false); err != nil {
		t.Fatalf("second owner: %v", err)
	}
	if err := svc.SetMemberActive(sq, owner, second, false); !errors.Is(err, ErrLastOwner) {
		t.Errorf("deactivating the only ACTIVE owner = %v, want ErrLastOwner", err)
	}
	// An inactive owner can still be removed.
	if err := svc.RemoveMember(sq, second); err != nil {
		t.Errorf("removing an inactive owner: %v", err)
	}
}

func TestMasterAdminIsNeverManagedFromASquadron(t *testing.T) {
	s, _ := newService(t, false)
	s.EnsureMasterAdmin(masterEmail, masterPW)
	m, _ := s.Authenticate(masterEmail, masterPW)
	if err := s.SetMemberActive(m.SquadronID, m.ID, m.ID+999, false); !errors.Is(err, ErrNotMember) {
		t.Errorf("deactivating the master admin = %v", err)
	}
	if _, err := s.PrepareTempPassword(m.SquadronID, m.ID, m.ID+999); !errors.Is(err, ErrNotMember) {
		t.Errorf("temp password for the master admin = %v", err)
	}
}

func TestTemporaryPasswordLifecycle(t *testing.T) {
	svc, sq, owner, editor := squadronWithEditor(t)
	old, _, _ := svc.CreateSession(editor)

	if _, err := svc.PrepareTempPassword(sq, owner, owner); !errors.Is(err, ErrSelfAction) {
		t.Errorf("self = %v", err)
	}
	tp, err := svc.PrepareTempPassword(sq, editor, owner)
	if err != nil {
		t.Fatal(err)
	}
	if tp.Email != "ed@example.org" || len(tp.Plain) < 20 || strings.ContainsAny(tp.Plain, "0O1lI") {
		t.Errorf("prepared = %+v", tp)
	}
	// Preparing changes nothing: the old password still works.
	if _, err := svc.Authenticate("ed@example.org", "editorpassword1"); err != nil {
		t.Fatalf("prepare changed the password: %v", err)
	}
	if err := svc.ApplyTempPassword(tp); err != nil {
		t.Fatal(err)
	}
	if u, _ := svc.UserBySession(old); u != nil {
		t.Error("old session survived")
	}
	if _, err := svc.Authenticate("ed@example.org", "editorpassword1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("old password after reset = %v", err)
	}
	u, err := svc.Authenticate("ed@example.org", tp.Plain)
	if err != nil || !u.MustChangePassword {
		t.Fatalf("temp login: %v must=%v", err, u != nil && u.MustChangePassword)
	}
	var stored string
	svc.db.QueryRow(`SELECT password_hash FROM users WHERE id = ?`, editor).Scan(&stored)
	if strings.Contains(stored, tp.Plain) {
		t.Error("the temporary password is stored in the clear")
	}

	// The member chooses their own: the flag clears and the temporary one is dead.
	tok, _, _ := svc.CreateSession(editor)
	if err := svc.ChangePassword(editor, tok, tp.Plain, "my own new password"); err != nil {
		t.Fatal(err)
	}
	u, err = svc.Authenticate("ed@example.org", "my own new password")
	if err != nil || u.MustChangePassword {
		t.Errorf("after choosing their own: %v must=%v", err, u != nil && u.MustChangePassword)
	}
	if _, err := svc.Authenticate("ed@example.org", tp.Plain); err == nil {
		t.Error("the temporary password still works after being replaced")
	}
}

func TestTemporaryPasswordExpiresAfterSevenDays(t *testing.T) {
	svc, sq, owner, editor := squadronWithEditor(t)
	tp, _ := svc.PrepareTempPassword(sq, editor, owner)
	if d := time.Until(tp.ExpiresAt); d < 6*24*time.Hour+23*time.Hour || d > 7*24*time.Hour+time.Minute {
		t.Errorf("expires in %v, want 7 days", d)
	}
	svc.ApplyTempPassword(tp)
	svc.db.Exec(`UPDATE users SET temp_password_expires_at = ? WHERE id = ?`, time.Now().Add(-time.Minute), editor)
	if _, err := svc.Authenticate("ed@example.org", tp.Plain); !errors.Is(err, ErrTempPasswordExpired) {
		t.Errorf("expired temp password = %v, want ErrTempPasswordExpired", err)
	}
}

func TestNoTemporaryPasswordForInactiveOrOtherSquadronMembers(t *testing.T) {
	svc, sq, owner, editor := squadronWithEditor(t)
	svc.SetMemberActive(sq, editor, owner, false)
	if _, err := svc.PrepareTempPassword(sq, editor, owner); !errors.Is(err, ErrMemberInactive) {
		t.Errorf("inactive = %v, want ErrMemberInactive", err)
	}
	other, _ := svc.ClaimSquadron("snco.4321@rafac.mod.gov.uk", "ownerpassword1", "B")
	if _, err := svc.PrepareTempPassword(sq, other, owner); !errors.Is(err, ErrNotMember) {
		t.Errorf("other squadron = %v", err)
	}
	// Deactivated between prepare and apply: refused.
	svc.SetMemberActive(sq, editor, owner, true)
	tp, _ := svc.PrepareTempPassword(sq, editor, owner)
	svc.SetMemberActive(sq, editor, owner, false)
	if err := svc.ApplyTempPassword(tp); !errors.Is(err, ErrMemberInactive) {
		t.Errorf("apply after deactivation = %v", err)
	}
}
