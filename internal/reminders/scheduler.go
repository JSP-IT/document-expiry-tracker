package reminders

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// Scheduler finds the reminders that are due and sends them.
type Scheduler struct {
	Store       *store.Store
	Mailer      Mailer
	Location    *time.Location
	BaseURL     string // for links in the emails; empty for none
	DefaultLang string // language of extra recipients
	Logger      *slog.Logger
	Now         func() time.Time
}

// Result counts what one run did.
type Result struct {
	Sent    int // emails sent
	Failed  int // emails that failed (retried later)
	Items   int // reminders included in the sent emails
	Skipped int // documents with a due reminder but no valid recipient
}

type item struct {
	doc        store.Document
	step       int
	deliveryID int64
}

// Run sends every reminder that is due now. Each reminder step goes once to each recipient, however often Run
// is called: reminders are claimed in the delivery log before sending. Reminders for one recipient are combined
// into one email.
func (s *Scheduler) Run(ctx context.Context) (Result, error) {
	var res Result
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	today := domain.DateOf(now(), s.Location)
	targets, err := s.Store.ReminderTargets(ctx)
	if err != nil {
		return res, err
	}
	admins, err := s.Store.AdminAddresses(ctx)
	if err != nil {
		return res, err
	}
	byRecipient := map[string][]item{}
	langOf := map[string]string{}
	for _, t := range targets {
		step, due := domain.DueStep(t.Document.ExpiryDate, t.Document.ReminderDays, today)
		if !due {
			continue
		}
		recipients := s.recipients(t, admins, langOf)
		if len(recipients) == 0 {
			res.Skipped++
			continue
		}
		for _, to := range recipients {
			id, claimed, err := s.Store.ClaimDelivery(ctx, t.Document.ID, t.Document.ExpiryDate, step, to)
			if err != nil {
				return res, err
			}
			if claimed {
				byRecipient[to] = append(byRecipient[to], item{doc: t.Document, step: step, deliveryID: id})
			}
		}
	}
	recipients := make([]string, 0, len(byRecipient))
	for to := range byRecipient {
		recipients = append(recipients, to)
	}
	slices.Sort(recipients)
	for _, to := range recipients {
		items := byRecipient[to]
		msg := compose(i18n.For(langOf[to]), to, items, today, s.BaseURL)
		sendErr := s.Mailer.Send(ctx, msg)
		for _, it := range items {
			if err := s.Store.FinishDelivery(ctx, it.deliveryID, sendErr); err != nil {
				return res, err
			}
		}
		if sendErr != nil {
			res.Failed++
			s.log().Warn("reminder email failed; it will be retried", "recipient", to, "error", sendErr)
			continue
		}
		res.Sent++
		res.Items += len(items)
	}
	return res, nil
}

// recipients returns the addresses for a document: the responsible person and the document's extra
// addresses; without either, the administrators.
func (s *Scheduler) recipients(t store.ReminderTarget, admins map[string]string, langOf map[string]string) []string {
	var out []string
	add := func(addr, lang string) {
		addr = strings.TrimSpace(addr)
		if !ValidAddress(addr) {
			return
		}
		key := strings.ToLower(addr)
		for _, o := range out {
			if strings.ToLower(o) == key {
				return
			}
		}
		out = append(out, addr)
		if _, ok := langOf[addr]; !ok {
			langOf[addr] = lang
		}
	}
	if t.ResponsibleEmail != "" {
		add(t.ResponsibleEmail, t.ResponsibleLang)
	}
	for _, a := range SplitAddresses(t.Document.ExtraRecipients) {
		add(a, s.DefaultLang)
	}
	if len(out) == 0 {
		addrs := make([]string, 0, len(admins))
		for a := range admins {
			addrs = append(addrs, a)
		}
		slices.Sort(addrs)
		for _, a := range addrs {
			add(a, admins[a])
		}
	}
	return out
}

// SplitAddresses splits a list of addresses separated by commas, semicolons, spaces or line breaks.
func SplitAddresses(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\r' || r == '\t' })
}

// compose writes the reminder email for one recipient. Confidential documents are named only as "a confidential
// document", so that the email does not spread their details.
func compose(l i18n.Localizer, to string, items []item, today domain.Date, baseURL string) Message {
	slices.SortFunc(items, func(a, b item) int { return a.doc.ExpiryDate.Time().Compare(b.doc.ExpiryDate.Time()) })
	var subject string
	if len(items) == 1 {
		d := items[0].doc
		title := d.Title
		if d.Confidential {
			title = l.T("mail.confidential")
		}
		left := d.DaysLeft(today)
		if left < 0 {
			subject = l.T("mail.subject.expired", title)
		} else {
			subject = l.T("mail.subject.one", title, l.DaysLeft(left))
		}
	} else {
		subject = l.T("mail.subject.many", len(items))
	}
	var b strings.Builder
	b.WriteString(l.T("mail.intro") + "\n\n")
	for _, it := range items {
		d := it.doc
		left := d.DaysLeft(today)
		if d.Confidential {
			fmt.Fprintf(&b, "- %s\n", l.T("mail.confidential"))
		} else {
			fmt.Fprintf(&b, "- %s\n", d.Title)
			if d.CategoryName != "" {
				fmt.Fprintf(&b, "  %s: %s\n", l.T("field.category"), d.CategoryName)
			}
			if d.Owner != "" {
				fmt.Fprintf(&b, "  %s: %s\n", l.T("field.owner"), d.Owner)
			}
			if d.Identifier != "" {
				fmt.Fprintf(&b, "  %s: %s\n", l.T("field.identifier"), d.Identifier)
			}
		}
		fmt.Fprintf(&b, "  %s: %s (%s)\n", l.T("field.expiry"), l.Date(d.ExpiryDate), l.DaysLeft(left))
		if baseURL != "" {
			fmt.Fprintf(&b, "  %s/documents/%d\n", strings.TrimRight(baseURL, "/"), d.ID)
		}
		b.WriteString("\n")
	}
	b.WriteString(l.T("mail.renew") + "\n\n")
	b.WriteString("-- \n" + l.T("mail.footer") + "\n")
	return Message{To: to, Subject: subject, Text: b.String()}
}

// Loop runs the scheduler at start and then every interval until ctx ends.
func (s *Scheduler) Loop(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		res, err := s.Run(ctx)
		if err != nil {
			s.log().Error("reminder run failed", "error", err)
		} else if res.Sent+res.Failed+res.Skipped > 0 {
			s.log().Info("reminders", "sent", res.Sent, "items", res.Items, "failed", res.Failed, "without_recipient", res.Skipped)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Scheduler) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}
