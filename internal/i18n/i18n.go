// Package i18n translates the interface, reports and emails into English and Finnish and formats dates and
// day counts for each language.
package i18n

import (
	"fmt"
	"strings"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
)

// Languages lists the supported language codes.
var Languages = []string{"en", "fi"}

// Supported reports whether lang is a supported language code.
func Supported(lang string) bool { return lang == "en" || lang == "fi" }

// Localizer translates for one language.
type Localizer struct {
	Lang string
}

// For returns the localizer of lang, falling back to English.
func For(lang string) Localizer {
	if !Supported(lang) {
		lang = "en"
	}
	return Localizer{Lang: lang}
}

func (l Localizer) messages() map[string]string {
	if l.Lang == "fi" {
		return fi
	}
	return en
}

// T returns the message for key, formatted with args like fmt.Sprintf. A missing key returns the key itself, so
// it shows up in testing (and a test checks that every key used exists in both languages).
func (l Localizer) T(key string, args ...any) string {
	msg, ok := l.messages()[key]
	if !ok {
		msg, ok = en[key]
		if !ok {
			return key
		}
	}
	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}

// N picks the singular (key + ".one") or plural (key + ".other") form for n and formats it with n.
func (l Localizer) N(key string, n int) string {
	if n == 1 || n == -1 {
		return l.T(key+".one", n)
	}
	return l.T(key+".other", n)
}

var monthsEN = []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

var monthNames = map[string][]string{
	"en": {"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	"fi": {"tammikuu", "helmikuu", "maaliskuu", "huhtikuu", "toukokuu", "kesäkuu", "heinäkuu", "elokuu", "syyskuu", "lokakuu", "marraskuu", "joulukuu"},
}

// Date formats a date: 31.12.2026 in Finnish, 31 Dec 2026 in English. The zero date gives "–".
func (l Localizer) Date(d domain.Date) string {
	if d.IsZero() {
		return "–"
	}
	if l.Lang == "fi" {
		return fmt.Sprintf("%d.%d.%d", d.Day(), int(d.Month()), d.Year())
	}
	return fmt.Sprintf("%d %s %d", d.Day(), monthsEN[d.Month()-1], d.Year())
}

// DateTime formats an instant in loc.
func (l Localizer) DateTime(t time.Time, loc *time.Location) string {
	if t.IsZero() {
		return "–"
	}
	t = t.In(loc)
	if l.Lang == "fi" {
		return fmt.Sprintf("%d.%d.%d klo %s", t.Day(), int(t.Month()), t.Year(), t.Format("15.04"))
	}
	return fmt.Sprintf("%d %s %d %s", t.Day(), monthsEN[t.Month()-1], t.Year(), t.Format("15:04"))
}

// Month names a month: "December 2026" or "joulukuu 2026".
func (l Localizer) Month(d domain.Date) string {
	return fmt.Sprintf("%s %d", monthNames[l.Lang][d.Month()-1], d.Year())
}

// Weekdays returns short weekday names from Monday.
func (l Localizer) Weekdays() []string {
	if l.Lang == "fi" {
		return []string{"ma", "ti", "ke", "to", "pe", "la", "su"}
	}
	return []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
}

// DaysLeft describes days to an expiry date: "expires today", "in 5 days", "expired 3 days ago".
func (l Localizer) DaysLeft(n int) string {
	switch {
	case n == 0:
		return l.T("days.today")
	case n == 1:
		return l.T("days.tomorrow")
	case n == -1:
		return l.T("days.yesterday")
	case n > 0:
		return l.T("days.in", n)
	default:
		return l.T("days.ago", -n)
	}
}

// Status names a status.
func (l Localizer) Status(s domain.Status) string {
	if s == "" {
		return l.T("status.archived")
	}
	return l.T("status." + string(s))
}

// Role names a role.
func (l Localizer) Role(r string) string { return l.T("role." + r) }

// Step describes a reminder step: "30 days before", "on the expiry day", "after expiry".
func (l Localizer) Step(step int) string {
	switch {
	case step == domain.ExpiredStep:
		return l.T("step.expired")
	case step == 0:
		return l.T("step.day")
	default:
		return l.T("step.before", step)
	}
}

// Months describes a renewal period: "every 12 months" or "not recurring".
func (l Localizer) Months(n int) string {
	if n <= 0 {
		return l.T("renewal.none")
	}
	if n%12 == 0 {
		return l.N("renewal.years", n/12)
	}
	return l.N("renewal.months", n)
}

// Pick chooses a supported language from an Accept-Language header, or def.
func Pick(acceptLanguage, def string) string {
	for _, part := range strings.Split(acceptLanguage, ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		base := strings.SplitN(tag, "-", 2)[0]
		if Supported(base) {
			return base
		}
	}
	if Supported(def) {
		return def
	}
	return "en"
}

// Keys returns the message keys of a language, for tests.
func Keys(lang string) map[string]string {
	if lang == "fi" {
		return fi
	}
	return en
}
