package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("unexpected format %q", hash)
	}
	if !CheckPassword(hash, "correct horse battery") {
		t.Fatal("the right password was rejected")
	}
	if CheckPassword(hash, "correct horse batterY") {
		t.Fatal("a wrong password was accepted")
	}
	other, _ := HashPassword("correct horse battery")
	if other == hash {
		t.Fatal("hashes must be salted")
	}
	for _, bad := range []string{"", "plain", "$argon2id$v=19$m=999999999,t=2,p=1$AAAA$AAAA", "$bcrypt$x$y$z$w"} {
		if CheckPassword(bad, "x") {
			t.Errorf("malformed hash %q accepted", bad)
		}
	}
	if CheckUnknownUser("anything") {
		t.Fatal("unknown users never sign in")
	}
}

func TestValidatePassword(t *testing.T) {
	if ValidatePassword("short") != ErrPasswordTooShort {
		t.Error("short password accepted")
	}
	if ValidatePassword("äöåäöåäöåä") != nil {
		t.Error("10 characters (not bytes) is enough")
	}
	if ValidatePassword(strings.Repeat("x", 201)) != ErrPasswordTooLong {
		t.Error("long password accepted")
	}
}

func TestThrottle(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	th := NewThrottle(3, 15*time.Minute)
	th.Now = func() time.Time { return now }
	for range 3 {
		if th.Blocked("10.0.0.1", "a@example.com") {
			t.Fatal("blocked too early")
		}
		th.Fail("10.0.0.1", "a@example.com")
	}
	if !th.Blocked("10.0.0.1") || !th.Blocked("A@EXAMPLE.COM") {
		t.Fatal("not blocked after 3 failures (keys are case-insensitive)")
	}
	if th.Blocked("10.0.0.2", "b@example.com") {
		t.Fatal("other keys must not be blocked")
	}
	now = now.Add(15 * time.Minute)
	if th.Blocked("10.0.0.1", "a@example.com") {
		t.Fatal("still blocked after the window")
	}
	th.Fail("10.0.0.1")
	th.Reset("10.0.0.1")
	if len(th.failures) != 0 {
		t.Fatal("reset should forget the key")
	}
}

func TestPermissions(t *testing.T) {
	admin := store.User{ID: 1, Role: store.RoleAdmin, Active: true}
	editor := store.User{ID: 2, Role: store.RoleEditor, Active: true}
	otherEditor := store.User{ID: 3, Role: store.RoleEditor, Active: true}
	viewer := store.User{ID: 4, Role: store.RoleViewer, Active: true}
	inactive := store.User{ID: 5, Role: store.RoleAdmin, Active: false}
	public := store.Document{ID: 10, ResponsibleID: 2}
	secret := store.Document{ID: 11, ResponsibleID: 2, Confidential: true}
	viewersSecret := store.Document{ID: 12, ResponsibleID: 4, Confidential: true}

	cases := []struct {
		name string
		got  bool
		want bool
	}{
		{"admin views confidential", CanView(admin, secret), true},
		{"responsible editor views confidential", CanView(editor, secret), true},
		{"other editor cannot view confidential", CanView(otherEditor, secret), false},
		{"viewer views public", CanView(viewer, public), true},
		{"viewer cannot view others' confidential", CanView(viewer, secret), false},
		{"responsible viewer views own confidential", CanView(viewer, viewersSecret), true},
		{"inactive user sees nothing", CanView(inactive, public), false},
		{"editor edits public", CanEdit(otherEditor, public), true},
		{"responsible editor edits confidential", CanEdit(editor, secret), true},
		{"other editor cannot edit confidential", CanEdit(otherEditor, secret), false},
		{"viewer cannot edit", CanEdit(viewer, public), false},
		{"responsible viewer cannot edit own confidential", CanEdit(viewer, viewersSecret), false},
		{"admin edits confidential", CanEdit(admin, secret), true},
		{"editor creates", CanCreate(editor), true},
		{"viewer cannot create", CanCreate(viewer), false},
		{"only admin deletes", CanDelete(editor, public), false},
		{"admin deletes", CanDelete(admin, public), true},
		{"editor manages categories", CanManageCategories(editor), true},
		{"viewer cannot manage categories", CanManageCategories(viewer), false},
		{"editor cannot manage users", CanManageUsers(editor), false},
		{"admin manages users", CanManageUsers(admin), true},
		{"inactive admin manages nothing", CanManageUsers(inactive), false},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %v", c.name, c.got)
		}
	}
	if v := ViewerOf(admin); !v.Admin {
		t.Error("admin viewer")
	}
	if v := ViewerOf(viewer); v.Admin || v.UserID != 4 {
		t.Error("viewer")
	}
}
