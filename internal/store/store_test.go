package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
)

var ctx = context.Background()

type fixture struct {
	s                     *Store
	now                   time.Time
	admin, editor, viewer int64
	category              int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f := &fixture{s: s, now: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)}
	s.Now = func() time.Time { return f.now }
	mk := func(email string, role Role) int64 {
		id, err := s.CreateUser(ctx, User{Email: email, Name: email[:3], Role: role, Language: "en", Active: true, PasswordHash: "x"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	f.admin, f.editor, f.viewer = mk("adm@example.com", RoleAdmin), mk("edi@example.com", RoleEditor), mk("vie@example.com", RoleViewer)
	f.category, err = s.SaveCategory(ctx, Category{Name: "Equipment inspections", ReminderDays: []int{60, 14}, RenewalMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) doc(t *testing.T, in DocumentInput) int64 {
	t.Helper()
	id, err := f.s.CreateDocument(ctx, in, f.editor)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestDocumentsInheritCategorySettings(t *testing.T) {
	f := newFixture(t)
	id := f.doc(t, DocumentInput{Title: "Forklift inspection", CategoryID: f.category, ExpiryDate: domain.MustDate("2027-01-31")})
	d, err := f.s.DocumentByID(ctx, id, Viewer{Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	if domain.FormatReminderDays(d.ReminderDays) != "60, 14" || d.RenewalMonths != 12 || d.OwnReminderDays != nil || d.OwnRenewalMonths != nil {
		t.Fatalf("inherited settings: %+v", d)
	}
	// The document's own settings override the category's, including "no reminders" and "not recurring".
	none := 0
	if err := f.s.UpdateDocument(ctx, id, DocumentInput{Title: "Forklift inspection", CategoryID: f.category,
		ExpiryDate: domain.MustDate("2027-01-31"), OwnReminderDays: []int{}, OwnRenewalMonths: &none}, f.editor); err != nil {
		t.Fatal(err)
	}
	d, _ = f.s.DocumentByID(ctx, id, Viewer{Admin: true})
	if len(d.ReminderDays) != 0 || d.RenewalMonths != 0 || d.OwnReminderDays == nil {
		t.Fatalf("own settings: %+v", d)
	}
	// Deleting the category keeps the document.
	if err := f.s.DeleteCategory(ctx, f.category); err != nil {
		t.Fatal(err)
	}
	d, err = f.s.DocumentByID(ctx, id, Viewer{Admin: true})
	if err != nil || d.CategoryID != 0 {
		t.Fatalf("after category delete: %+v %v", d, err)
	}
}

func TestConfidentialDocumentsAreHidden(t *testing.T) {
	f := newFixture(t)
	f.doc(t, DocumentInput{Title: "Public permit", ExpiryDate: domain.MustDate("2027-03-01")})
	secret := f.doc(t, DocumentInput{Title: "Health certificate", ResponsibleID: f.editor, Confidential: true, ExpiryDate: domain.MustDate("2027-02-01")})
	count := func(v Viewer) int {
		docs, err := f.s.Documents(ctx, Filter{Today: domain.MustDate("2026-12-06")}, v)
		if err != nil {
			t.Fatal(err)
		}
		return len(docs)
	}
	if n := count(Viewer{Admin: true}); n != 2 {
		t.Errorf("admin sees %d", n)
	}
	if n := count(Viewer{UserID: f.editor}); n != 2 {
		t.Errorf("responsible sees %d", n)
	}
	if n := count(Viewer{UserID: f.viewer}); n != 1 {
		t.Errorf("viewer sees %d", n)
	}
	if _, err := f.s.DocumentByID(ctx, secret, Viewer{UserID: f.viewer}); !errors.Is(err, ErrNotFound) {
		t.Errorf("viewer opened a confidential document: %v", err)
	}
	// Searching does not reveal it either.
	docs, _ := f.s.Documents(ctx, Filter{Query: "health"}, Viewer{UserID: f.viewer})
	if len(docs) != 0 {
		t.Error("search found a confidential document")
	}
}

func TestFilterAndOrder(t *testing.T) {
	f := newFixture(t)
	today := domain.MustDate("2026-12-06")
	f.doc(t, DocumentInput{Title: "Valid", ExpiryDate: domain.MustDate("2027-06-01")})
	f.doc(t, DocumentInput{Title: "Expired", ExpiryDate: domain.MustDate("2026-12-05")})
	f.doc(t, DocumentInput{Title: "Expiring 100%_x", CategoryID: f.category, ExpiryDate: domain.MustDate("2027-01-20")})
	f.doc(t, DocumentInput{Title: "No expiry"})
	docs, err := f.s.Documents(ctx, Filter{Today: today}, Viewer{Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, d := range docs {
		titles = append(titles, d.Title)
	}
	want := []string{"Expired", "Expiring 100%_x", "Valid", "No expiry"}
	if len(titles) != 4 || titles[0] != want[0] || titles[1] != want[1] || titles[2] != want[2] || titles[3] != want[3] {
		t.Fatalf("order %v", titles)
	}
	for status, title := range map[domain.Status]string{domain.StatusExpired: "Expired", domain.StatusExpiring: "Expiring 100%_x",
		domain.StatusValid: "Valid", domain.StatusNoExpiry: "No expiry"} {
		docs, _ := f.s.Documents(ctx, Filter{Today: today, Status: status}, Viewer{Admin: true})
		if len(docs) != 1 || docs[0].Title != title {
			t.Errorf("status %s: %v", status, docs)
		}
	}
	// LIKE wildcards in the query are literal.
	if docs, _ := f.s.Documents(ctx, Filter{Query: "100%_"}, Viewer{Admin: true}); len(docs) != 1 {
		t.Errorf("literal search: %d", len(docs))
	}
	if docs, _ := f.s.Documents(ctx, Filter{Query: "%"}, Viewer{Admin: true}); len(docs) != 1 {
		t.Errorf("percent sign matched everything: %d", len(docs))
	}
	// Expiry range (the calendar).
	docs, _ = f.s.Documents(ctx, Filter{From: domain.MustDate("2026-12-01"), To: domain.MustDate("2026-12-31")}, Viewer{Admin: true})
	if len(docs) != 1 || docs[0].Title != "Expired" {
		t.Errorf("range: %v", docs)
	}
}

func TestRenewalHistory(t *testing.T) {
	f := newFixture(t)
	id := f.doc(t, DocumentInput{Title: "Fire extinguisher inspection", IssueDate: domain.MustDate("2025-12-15"), ExpiryDate: domain.MustDate("2026-12-15")})
	if err := f.s.Renew(ctx, id, domain.MustDate("2026-12-06"), domain.MustDate("2026-12-06"), domain.MustDate("2027-12-15"), "Inspected by Firecheck", f.editor); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Hour)
	if err := f.s.Renew(ctx, id, domain.MustDate("2026-12-06"), domain.MustDate("2026-12-06"), domain.MustDate("2028-12-15"), "Corrected", f.admin); err != nil {
		t.Fatal(err)
	}
	d, _ := f.s.DocumentByID(ctx, id, Viewer{Admin: true})
	if d.ExpiryDate.String() != "2028-12-15" || d.IssueDate.String() != "2026-12-06" {
		t.Fatalf("dates after renewal: %s %s", d.IssueDate, d.ExpiryDate)
	}
	hist, err := f.s.Renewals(ctx, id)
	if err != nil || len(hist) != 2 {
		t.Fatalf("history: %v %v", hist, err)
	}
	if hist[0].Note != "Corrected" || hist[0].PreviousExpiryDate.String() != "2027-12-15" || hist[0].RenewedBy != "adm" {
		t.Errorf("latest: %+v", hist[0])
	}
	if hist[1].PreviousIssueDate.String() != "2025-12-15" || hist[1].PreviousExpiryDate.String() != "2026-12-15" || hist[1].NewExpiryDate.String() != "2027-12-15" {
		t.Errorf("first: %+v", hist[1])
	}
	recent, titles, err := f.s.RecentRenewals(ctx, 5, Viewer{UserID: f.viewer})
	if err != nil || len(recent) != 2 || titles[id] != "Fire extinguisher inspection" {
		t.Errorf("recent: %v %v %v", recent, titles, err)
	}
	if err := f.s.Renew(ctx, 999, domain.MustDate("2026-12-06"), domain.Date{}, domain.MustDate("2027-12-15"), "", f.admin); !errors.Is(err, ErrNotFound) {
		t.Errorf("renew missing: %v", err)
	}
	// Deleting the document deletes its history.
	if err := f.s.DeleteDocument(ctx, id); err != nil {
		t.Fatal(err)
	}
	if hist, _ := f.s.Renewals(ctx, id); len(hist) != 0 {
		t.Error("history left behind")
	}
}

func TestDeliveriesAreClaimedOnce(t *testing.T) {
	f := newFixture(t)
	id := f.doc(t, DocumentInput{Title: "Permit", ExpiryDate: domain.MustDate("2026-12-31")})
	expiry := domain.MustDate("2026-12-31")
	did, ok, err := f.s.ClaimDelivery(ctx, id, expiry, 30, "a@example.com")
	if err != nil || !ok {
		t.Fatalf("first claim: %v %v", ok, err)
	}
	if _, ok, _ := f.s.ClaimDelivery(ctx, id, expiry, 30, "A@example.com"); ok {
		t.Fatal("claimed twice while pending (recipient is case-insensitive)")
	}
	if err := f.s.FinishDelivery(ctx, did, nil); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(48 * time.Hour)
	if _, ok, _ := f.s.ClaimDelivery(ctx, id, expiry, 30, "a@example.com"); ok {
		t.Fatal("a sent reminder was claimed again")
	}
	// Another step, recipient or expiry date is a separate reminder.
	for _, c := range []struct {
		step   int
		to     string
		expiry string
	}{{7, "a@example.com", "2026-12-31"}, {30, "b@example.com", "2026-12-31"}, {30, "a@example.com", "2027-12-31"}} {
		if _, ok, _ := f.s.ClaimDelivery(ctx, id, domain.MustDate(c.expiry), c.step, c.to); !ok {
			t.Errorf("%v should be claimable", c)
		}
	}
}

func TestFailedDeliveriesAreRetriedLaterAndLimited(t *testing.T) {
	f := newFixture(t)
	id := f.doc(t, DocumentInput{Title: "Permit", ExpiryDate: domain.MustDate("2026-12-31")})
	expiry := domain.MustDate("2026-12-31")
	did, _, _ := f.s.ClaimDelivery(ctx, id, expiry, 7, "a@example.com")
	f.s.FinishDelivery(ctx, did, errors.New("connection refused"))
	if _, ok, _ := f.s.ClaimDelivery(ctx, id, expiry, 7, "a@example.com"); ok {
		t.Fatal("retried immediately")
	}
	for attempt := 2; attempt <= MaxDeliveryAttempts; attempt++ {
		f.now = f.now.Add(RetryAfter)
		_, ok, _ := f.s.ClaimDelivery(ctx, id, expiry, 7, "a@example.com")
		if !ok {
			t.Fatalf("attempt %d not claimed", attempt)
		}
		f.s.FinishDelivery(ctx, did, errors.New("connection refused"))
	}
	f.now = f.now.Add(RetryAfter)
	if _, ok, _ := f.s.ClaimDelivery(ctx, id, expiry, 7, "a@example.com"); ok {
		t.Fatal("retried more than the limit")
	}
	log, _ := f.s.Deliveries(ctx, id)
	if len(log) != 1 || log[0].Attempts != MaxDeliveryAttempts || log[0].Status != DeliveryFailed || log[0].LastError != "connection refused" {
		t.Fatalf("log: %+v", log)
	}
	// A pending delivery (the process stopped while sending) is retried after RetryAfter.
	did2, _, _ := f.s.ClaimDelivery(ctx, id, expiry, 0, "a@example.com")
	_ = did2
	if _, ok, _ := f.s.ClaimDelivery(ctx, id, expiry, 0, "a@example.com"); ok {
		t.Fatal("pending claimed again at once")
	}
	f.now = f.now.Add(RetryAfter)
	if _, ok, _ := f.s.ClaimDelivery(ctx, id, expiry, 0, "a@example.com"); !ok {
		t.Fatal("stale pending delivery not retried")
	}
}

func TestUsersAndSessions(t *testing.T) {
	f := newFixture(t)
	if _, err := f.s.CreateUser(ctx, User{Email: "ADM@example.com", Name: "x", Role: RoleViewer, Language: "en", Active: true, PasswordHash: "x"}); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("duplicate email: %v", err)
	}
	admin, _ := f.s.UserByID(ctx, f.admin)
	admin.Role = RoleEditor
	if err := f.s.UpdateUser(ctx, admin); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("demoting the last admin: %v", err)
	}
	admin.Role, admin.Active = RoleAdmin, false
	if err := f.s.UpdateUser(ctx, admin); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("deactivating the last admin: %v", err)
	}

	token, err := f.s.CreateSession(ctx, f.viewer)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := f.s.SessionByToken(ctx, token, time.Hour, 24*time.Hour)
	if err != nil || sess.User.ID != f.viewer || sess.CSRFToken == "" {
		t.Fatalf("session: %+v %v", sess, err)
	}
	if _, err := f.s.SessionByToken(ctx, token+"x", time.Hour, 24*time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatal("wrong token accepted")
	}
	// Idle timeout.
	f.now = f.now.Add(2 * time.Hour)
	if _, err := f.s.SessionByToken(ctx, token, time.Hour, 24*time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatal("idle session accepted")
	}
	// Deactivating a user ends their sessions.
	token, _ = f.s.CreateSession(ctx, f.viewer)
	viewer, _ := f.s.UserByID(ctx, f.viewer)
	viewer.Active = false
	if err := f.s.UpdateUser(ctx, viewer); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SessionByToken(ctx, token, time.Hour, 24*time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatal("session of a deactivated user accepted")
	}
	// Changing the password signs out other sessions.
	a, _ := f.s.CreateSession(ctx, f.editor)
	b, _ := f.s.CreateSession(ctx, f.editor)
	if err := f.s.SetPassword(ctx, f.editor, "new", HashToken(a)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SessionByToken(ctx, a, time.Hour, 24*time.Hour); err != nil {
		t.Fatal("the current session should stay")
	}
	if _, err := f.s.SessionByToken(ctx, b, time.Hour, 24*time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatal("other sessions should end")
	}
}

func TestPeekSessionRecordsNoActivity(t *testing.T) {
	f := newFixture(t)
	token, err := f.s.CreateSession(ctx, f.editor)
	if err != nil {
		t.Fatal(err)
	}
	start := f.now
	// The suite bar's refreshes every few minutes do not keep the session alive.
	for range 3 {
		f.now = f.now.Add(20 * time.Minute)
		if _, err := f.s.PeekSession(ctx, token, time.Hour, 24*time.Hour); err != nil {
			t.Fatalf("peek: %v", err)
		}
	}
	f.now = f.now.Add(20 * time.Minute)
	if _, err := f.s.PeekSession(ctx, token, time.Hour, 24*time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatal("peeking kept an idle session alive")
	}
	// A page view does.
	f.now = start
	token, _ = f.s.CreateSession(ctx, f.editor)
	for range 4 {
		f.now = f.now.Add(20 * time.Minute)
		if _, err := f.s.SessionByToken(ctx, token, time.Hour, 24*time.Hour); err != nil {
			t.Fatalf("page view: %v", err)
		}
	}
}

func TestRenewalsByOthers(t *testing.T) {
	f := newFixture(t)
	doc, err := f.s.CreateDocument(ctx, DocumentInput{Title: "Permit", ExpiryDate: domain.MustDate("2027-01-01"), ResponsibleID: f.viewer}, f.admin)
	if err != nil {
		t.Fatal(err)
	}
	renew := func(by int64) {
		t.Helper()
		f.now = f.now.Add(time.Minute)
		if err := f.s.Renew(ctx, doc, domain.MustDate("2026-12-01"), domain.Date{}, domain.MustDate("2028-01-01"), "", by); err != nil {
			t.Fatal(err)
		}
	}
	from := f.now
	renew(f.editor)
	renew(f.viewer)
	renew(0)
	renew(f.admin)
	got, titles, err := f.s.RenewalsByOthers(ctx, f.viewer, from, f.now.Add(time.Second), 10)
	if err != nil || len(got) != 2 || got[0].RenewedBy != "adm" || got[1].RenewedBy != "edi" || titles[doc] != "Permit" ||
		!got[0].CreatedAt.After(got[1].CreatedAt) {
		t.Fatalf("renewals by others: %+v %v %v", got, titles, err)
	}
	if got, _, _ := f.s.RenewalsByOthers(ctx, f.editor, from, f.now.Add(time.Second), 10); len(got) != 0 {
		t.Errorf("renewals of documents the editor is not responsible for: %+v", got)
	}
	if got, _, _ := f.s.RenewalsByOthers(ctx, f.viewer, from, f.now.Add(time.Second), 1); len(got) != 1 {
		t.Errorf("limit: %d", len(got))
	}
}

func TestFileDatabaseBackupAndReopen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tracker.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := s.CreateDocument(ctx, DocumentInput{Title: "Business permit", ExpiryDate: domain.MustDate("2027-05-01")}, 0)
	if err := s.Backup(ctx, filepath.Join(dir, "backup.db")); err != nil {
		t.Fatal(err)
	}
	s.Close()
	b, err := Open(filepath.Join(dir, "backup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	d, err := b.DocumentByID(ctx, id, Viewer{Admin: true})
	if err != nil || d.Title != "Business permit" {
		t.Fatalf("backup: %+v %v", d, err)
	}
}

func TestLinkIdentity(t *testing.T) {
	st := newFixture(t).s
	existing, err := st.CreateUser(ctx, User{Email: "Anna@Example.com", Name: "Anna", Role: RoleViewer, Language: "fi", Active: true, PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser(ctx, User{Email: "taken@example.com", Name: "Taken", Role: RoleViewer, Language: "en", Active: true, PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}

	// Unverified email of an existing user: refused.
	if _, err := st.LinkIdentity(ctx, Identity{Subject: "s1", Email: "anna@example.com", Role: RoleEditor}); !errors.Is(err, ErrEmailUnverified) {
		t.Fatalf("unverified: %v", err)
	}
	// Verified: linked, case-insensitive, role and name updated, password kept.
	u, err := st.LinkIdentity(ctx, Identity{Subject: "s1", Email: "anna@example.com", EmailVerified: true, Name: "Anna A", Role: RoleEditor})
	if err != nil || u.ID != existing || u.OIDCSubject != "s1" || u.Role != RoleEditor || u.Name != "Anna A" || !u.HasPassword() {
		t.Fatalf("linked: %+v %v", u, err)
	}
	// Another subject with the same email: refused.
	if _, err := st.LinkIdentity(ctx, Identity{Subject: "s2", Email: "anna@example.com", EmailVerified: true, Role: RoleViewer}); !errors.Is(err, ErrEmailLinked) {
		t.Fatalf("second subject: %v", err)
	}
	// By subject: a changed email is taken over, unless another user has it.
	u, err = st.LinkIdentity(ctx, Identity{Subject: "s1", Email: "anna.new@example.com", Role: RoleAdmin})
	if err != nil || u.Email != "anna.new@example.com" || u.Role != RoleAdmin {
		t.Fatalf("new email: %+v %v", u, err)
	}
	u, err = st.LinkIdentity(ctx, Identity{Subject: "s1", Email: "taken@example.com", Role: RoleAdmin})
	if err != nil || u.Email != "anna.new@example.com" {
		t.Fatalf("taken email: %+v %v", u, err)
	}
	// New person: created without a password; the last admin rule does not stop a demotion by the provider.
	n, err := st.LinkIdentity(ctx, Identity{Subject: "s3", Email: "new@example.com", Role: RoleViewer, Language: "xx"})
	if err != nil || n.HasPassword() || n.Name != "new@example.com" || n.Language != "en" || !n.Active {
		t.Fatalf("new: %+v %v", n, err)
	}
	if u, err = st.LinkIdentity(ctx, Identity{Subject: "s1", Email: "anna.new@example.com", Role: RoleViewer}); err != nil || u.Role != RoleViewer {
		t.Fatalf("demotion: %+v %v", u, err)
	}
	if _, err := st.LinkIdentity(ctx, Identity{Subject: "", Email: "x@example.com", Role: RoleViewer}); err == nil {
		t.Error("identity without a subject was accepted")
	}
}
