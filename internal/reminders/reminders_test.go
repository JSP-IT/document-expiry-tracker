package reminders

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/demo"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/outbound"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// fakeSMTP is a minimal SMTP server that records what it receives.
type fakeSMTP struct {
	ln       net.Listener
	starttls bool
	mu       sync.Mutex
	data     []string
	rcpt     []string
}

func newFakeSMTP(t *testing.T, starttls bool) *fakeSMTP {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{ln: ln, starttls: starttls}
	t.Cleanup(func() { ln.Close() })
	go f.serve()
	return f
}

func (f *fakeSMTP) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

func (f *fakeSMTP) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(conn)
	}
}

func (f *fakeSMTP) handle(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	say := func(s string) { io.WriteString(conn, s+"\r\n") }
	say("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			if f.starttls {
				say("250-fake")
				say("250 STARTTLS")
			} else {
				say("250 fake")
			}
		case strings.HasPrefix(cmd, "MAIL FROM"):
			say("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO"):
			f.mu.Lock()
			f.rcpt = append(f.rcpt, strings.TrimSpace(line[len("RCPT TO:"):]))
			f.mu.Unlock()
			say("250 ok")
		case cmd == "DATA":
			say("354 go ahead")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			f.mu.Lock()
			f.data = append(f.data, b.String())
			f.mu.Unlock()
			say("250 queued")
		case cmd == "QUIT":
			say("221 bye")
			return
		default:
			say("502 not implemented")
		}
	}
}

func TestSMTPMailerSends(t *testing.T) {
	srv := newFakeSMTP(t, false)
	m := &SMTPMailer{Out: outbound.New(false), Config: SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "Tracker <tracker@example.com>", Security: SecurityNone}}
	msg := Message{To: "anna@example.com", Subject: "Muistutus: Tulityökortti\r\nBcc: evil@example.com", Text: "Rivi 1\nRivi 2 äö"}
	if err := m.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.data) != 1 || len(srv.rcpt) != 1 || srv.rcpt[0] != "<anna@example.com>" {
		t.Fatalf("received %d messages to %v", len(srv.data), srv.rcpt)
	}
	data := srv.data[0]
	if strings.Contains(data, "\r\nBcc:") {
		t.Error("header injection through the subject")
	}
	for _, want := range []string{"From: \"Tracker\" <tracker@example.com>\r\n", "To: anna@example.com\r\n", "Subject: =?utf-8?q?",
		"Auto-Submitted: auto-generated\r\n", "Content-Transfer-Encoding: quoted-printable\r\n", "Rivi 1\r\nRivi 2 =C3=A4=C3=B6"} {
		if !strings.Contains(data, want) {
			t.Errorf("message lacks %q:\n%s", want, data)
		}
	}
}

func TestSMTPMailerRequiresSTARTTLS(t *testing.T) {
	srv := newFakeSMTP(t, false)
	m := &SMTPMailer{Out: outbound.New(false), Config: SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "tracker@example.com", Security: SecurityStartTLS}}
	err := m.Send(context.Background(), Message{To: "anna@example.com", Subject: "x", Text: "x"})
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("sent without STARTTLS: %v", err)
	}
	if len(srv.data) != 0 {
		t.Error("data was sent")
	}
}

// In isolated mode the mailer refuses before it connects, also when something still calls it.
func TestSMTPMailerRefusesInIsolatedMode(t *testing.T) {
	f := newFakeSMTP(t, false)
	m := &SMTPMailer{Config: SMTPConfig{Host: "127.0.0.1", Port: f.port(), Security: SecurityNone, From: "app@example.com", Timeout: 5 * time.Second},
		Out: outbound.New(true)}
	if err := m.Send(context.Background(), Message{To: "person@example.com", Subject: "x", Text: "x"}); !errors.Is(err, outbound.ErrClosed) {
		t.Errorf("sending in isolated mode: %v", err)
	}
}

func TestConfigValidate(t *testing.T) {
	ok := SMTPConfig{Host: "smtp.example.com", Port: 587, From: "tracker@example.com", Security: SecurityStartTLS, Username: "u"}
	if err := ok.Validate(); err != nil {
		t.Error(err)
	}
	for name, c := range map[string]SMTPConfig{
		"credentials in clear": {Host: "h", Port: 25, From: "a@example.com", Security: SecurityNone, Username: "u"},
		"bad port":             {Host: "h", Port: 0, From: "a@example.com", Security: SecurityTLS},
		"bad from":             {Host: "h", Port: 465, From: "nobody", Security: SecurityTLS},
		"bad security":         {Host: "h", Port: 465, From: "a@example.com", Security: "ssl3"},
	} {
		if c.Validate() == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if (SMTPConfig{}).Validate() != nil {
		t.Error("an empty configuration (email off) is valid")
	}
}

func TestValidAddress(t *testing.T) {
	for _, a := range []string{"anna@example.com", "first.last+tag@sub.example.fi"} {
		if !ValidAddress(a) {
			t.Errorf("%q refused", a)
		}
	}
	for _, a := range []string{"", "anna", "Anna <anna@example.com>", "a@example.com\r\nBcc: x@example.com", "a@example.com,b@example.com"} {
		if ValidAddress(a) {
			t.Errorf("%q accepted", a)
		}
	}
}

// recorder is a Mailer that keeps the messages and can fail.
type recorder struct {
	msgs []Message
	fail bool
}

func (r *recorder) Send(_ context.Context, m Message) error {
	if r.fail {
		return errors.New("connection refused")
	}
	r.msgs = append(r.msgs, m)
	return nil
}

type schedEnv struct {
	st    *store.Store
	sched *Scheduler
	mail  *recorder
	now   time.Time
	anna  int64
	admin int64
}

func newSchedEnv(t *testing.T) *schedEnv {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &schedEnv{st: st, mail: &recorder{}, now: time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)}
	st.Now = func() time.Time { return e.now }
	ctx := context.Background()
	e.admin, _ = st.CreateUser(ctx, store.User{Email: "boss@example.com", Name: "Boss", Role: store.RoleAdmin, Language: "en", Active: true, PasswordHash: "x"})
	e.anna, _ = st.CreateUser(ctx, store.User{Email: "anna@example.com", Name: "Anna", Role: store.RoleEditor, Language: "fi", Active: true, PasswordHash: "x"})
	e.sched = &Scheduler{Store: st, Mailer: e.mail, Location: time.UTC, BaseURL: "https://tracker.example.com", DefaultLang: "en",
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return e.now }}
	return e
}

func (e *schedEnv) add(t *testing.T, in store.DocumentInput) int64 {
	id, err := e.st.CreateDocument(context.Background(), in, e.admin)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *schedEnv) run(t *testing.T) Result {
	res, err := e.sched.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestSchedulerSendsEachStepOnce(t *testing.T) {
	e := newSchedEnv(t)
	today := domain.DateOf(e.now, time.UTC)
	e.add(t, store.DocumentInput{Title: "Tulityökortti", Owner: "Anna", ResponsibleID: e.anna, ExpiryDate: today.AddDays(25), OwnReminderDays: []int{30, 7}})
	e.add(t, store.DocumentInput{Title: "Trukin tarkastus", ResponsibleID: e.anna, ExpiryDate: today.AddDays(5), OwnReminderDays: []int{30, 7},
		ExtraRecipients: "huolto@example.com"})
	e.add(t, store.DocumentInput{Title: "Far away", ResponsibleID: e.anna, ExpiryDate: today.AddDays(200), OwnReminderDays: []int{30}})

	res := e.run(t)
	if res.Sent != 2 || res.Items != 3 || res.Failed != 0 {
		t.Fatalf("first run: %+v", res)
	}
	var toAnna Message
	for _, m := range e.mail.msgs {
		if m.To == "anna@example.com" {
			toAnna = m
		}
	}
	// Anna gets one Finnish digest with both documents, the nearer one first.
	if toAnna.Subject != "Muistutus: 2 asiakirjaa vaatii huomiota" {
		t.Errorf("subject %q", toAnna.Subject)
	}
	if i, j := strings.Index(toAnna.Text, "Trukin tarkastus"), strings.Index(toAnna.Text, "Tulityökortti"); i < 0 || j < 0 || i > j {
		t.Errorf("order in the digest:\n%s", toAnna.Text)
	}
	if !strings.Contains(toAnna.Text, "https://tracker.example.com/documents/") {
		t.Error("no link")
	}

	// Running again the same day, or the next day within the same step, sends nothing.
	if res := e.run(t); res.Sent != 0 {
		t.Errorf("second run sent %d", res.Sent)
	}
	e.now = e.now.Add(24 * time.Hour)
	if res := e.run(t); res.Sent != 0 {
		t.Errorf("next day sent %d", res.Sent)
	}
	// 18 days later the first document reaches its 7-day step and the second one has expired: Anna gets both,
	// the extra recipient the expiry notice.
	e.now = e.now.Add(17 * 24 * time.Hour)
	if res := e.run(t); res.Sent != 2 || res.Items != 3 {
		t.Errorf("7-day step and expiry notice: %+v", res)
	}
	if res := e.run(t); res.Sent != 0 {
		t.Errorf("repeated: %+v", res)
	}
}

func TestSchedulerRetriesFailures(t *testing.T) {
	e := newSchedEnv(t)
	today := domain.DateOf(e.now, time.UTC)
	e.add(t, store.DocumentInput{Title: "Permit", ResponsibleID: e.anna, ExpiryDate: today.AddDays(3), OwnReminderDays: []int{7}})
	e.mail.fail = true
	if res := e.run(t); res.Failed != 1 || res.Sent != 0 {
		t.Fatalf("failing run: %+v", res)
	}
	e.mail.fail = false
	if res := e.run(t); res.Sent != 0 {
		t.Error("retried at once")
	}
	e.now = e.now.Add(2 * time.Hour)
	if res := e.run(t); res.Sent != 1 {
		t.Errorf("not retried after an hour: %+v", res)
	}
}

func TestSchedulerConfidentialAndFallbackToAdmins(t *testing.T) {
	e := newSchedEnv(t)
	today := domain.DateOf(e.now, time.UTC)
	e.add(t, store.DocumentInput{Title: "Security clearance of Anna", ResponsibleID: e.anna, ExpiryDate: today.AddDays(2),
		OwnReminderDays: []int{7}, Confidential: true})
	e.add(t, store.DocumentInput{Title: "Nobody's permit", ExpiryDate: today.AddDays(-1), OwnReminderDays: []int{7}})
	e.add(t, store.DocumentInput{Title: "No reminders", ExpiryDate: today.AddDays(1), OwnReminderDays: []int{}})
	e.run(t)
	if len(e.mail.msgs) != 2 {
		t.Fatalf("%d messages", len(e.mail.msgs))
	}
	for _, m := range e.mail.msgs {
		if strings.Contains(m.Subject+m.Text, "Security clearance") {
			t.Errorf("the confidential title was sent to %s", m.To)
		}
		if m.To == "boss@example.com" && m.Subject != "Reminder: Nobody's permit has expired" {
			t.Errorf("admin subject %q", m.Subject)
		}
	}
}

func TestSchedulerSkipsArchivedAndInactive(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	today := domain.DateOf(e.now, time.UTC)
	id := e.add(t, store.DocumentInput{Title: "Archived", ResponsibleID: e.anna, ExpiryDate: today.AddDays(3), OwnReminderDays: []int{7}})
	if err := e.st.SetArchived(ctx, id, true, e.admin); err != nil {
		t.Fatal(err)
	}
	if res := e.run(t); res.Sent != 0 {
		t.Errorf("archived document reminded: %+v", res)
	}
	// An inactive responsible person gets nothing; the administrators do instead.
	e.add(t, store.DocumentInput{Title: "Card", ResponsibleID: e.anna, ExpiryDate: today.AddDays(3), OwnReminderDays: []int{7}})
	anna, _ := e.st.UserByID(ctx, e.anna)
	anna.Active = false
	if err := e.st.UpdateUser(ctx, anna); err != nil {
		t.Fatal(err)
	}
	e.run(t)
	if len(e.mail.msgs) != 1 || e.mail.msgs[0].To != "boss@example.com" {
		t.Errorf("messages: %+v", e.mail.msgs)
	}
}

func TestSchedulerNeverRemindsOfDemoDocuments(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	today := domain.DateOf(e.now, time.UTC)
	// The suite's demo data, added by an active editor, has reminders due for that editor, for the administrators
	// (documents of inactive demo people) and, here, for another address too.
	data := demo.Suite("en", e.now, time.UTC)
	data.Documents[0].Input.ExtraRecipients = "outside@example.com"
	if _, err := e.st.ReplaceDemo(ctx, data, e.anna); err != nil {
		t.Fatal(err)
	}
	real := e.add(t, store.DocumentInput{Title: "Real permit", ResponsibleID: e.anna, ExpiryDate: today.AddDays(3), OwnReminderDays: []int{7}})

	res := e.run(t)
	if res.Sent != 1 || res.Items != 1 || res.Skipped != 0 || len(e.mail.msgs) != 1 || e.mail.msgs[0].Subject != "Muistutus: Real permit päättyy 3 päivän päästä" {
		t.Fatalf("run with demo data: %+v, %+v", res, e.mail.msgs)
	}
	// Nothing is claimed for the demo documents either, so nothing is sent later.
	docs, err := e.st.Documents(ctx, store.Filter{}, store.Viewer{Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	var demoDocs int
	for _, d := range docs {
		deliveries, _ := e.st.Deliveries(ctx, d.ID)
		if d.Demo {
			demoDocs++
			if len(deliveries) > 0 {
				t.Errorf("demo document %q has deliveries: %+v", d.Title, deliveries)
			}
		} else if d.ID == real && len(deliveries) != 1 {
			t.Errorf("real document has %d deliveries", len(deliveries))
		}
	}
	if demoDocs == 0 {
		t.Fatal("no demo documents")
	}
	for range 40 {
		e.now = e.now.Add(24 * time.Hour)
		e.run(t)
	}
	for _, m := range e.mail.msgs {
		if !strings.Contains(m.Subject+m.Text, "Real permit") {
			t.Errorf("email about demo data to %s: %q", m.To, m.Subject)
		}
	}
}

func TestBuildRefusesBadRecipient(t *testing.T) {
	if _, err := Build("tracker@example.com", Message{To: "a@example.com\r\nBcc: b@example.com"}, time.Now()); err == nil {
		t.Error("accepted")
	}
}
