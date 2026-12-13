package i18n

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
)

func TestLanguagesHaveTheSameKeys(t *testing.T) {
	for k := range en {
		if _, ok := fi[k]; !ok {
			t.Errorf("fi lacks %q", k)
		}
	}
	for k := range fi {
		if _, ok := en[k]; !ok {
			t.Errorf("en lacks %q", k)
		}
	}
}

var verb = regexp.MustCompile(`%[sdv]`)

func TestTranslationsTakeTheSameArguments(t *testing.T) {
	for k, e := range en {
		if a, b := verb.FindAllString(e, -1), verb.FindAllString(fi[k], -1); strings.Join(a, "") != strings.Join(b, "") {
			t.Errorf("%s: en %v, fi %v", k, a, b)
		}
	}
}

// TestUsedKeysExist checks every key the templates and the code name, so that no page shows a raw key.
func TestUsedKeysExist(t *testing.T) {
	inTemplate := regexp.MustCompile(`\.T "([a-z_.]+)"`)
	inTemplateN := regexp.MustCompile(`\.N "([a-z_.]+)"`)
	inCode := regexp.MustCompile(`"((?:nav|field|document|documents|category|user|account|settings|renewal|status|role|error|notice|filter|calendar|dashboard|delivery|login|common|export|step|days|report|mail|summary|feed|notify|bar|task|api)\.[a-z_.]+)"`)
	used := map[string]bool{}
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, "messages.go") {
			return err
		}
		if !strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, ".html") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range inTemplate.FindAllStringSubmatch(string(b), -1) {
			used[m[1]] = true
		}
		for _, m := range inTemplateN.FindAllStringSubmatch(string(b), -1) {
			used[m[1]+".one"], used[m[1]+".other"] = true, true
		}
		for _, m := range inCode.FindAllStringSubmatch(string(b), -1) {
			used[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Keys built at run time.
	for _, k := range []string{"status.expired", "status.expiring", "status.valid", "status.no_expiry", "status.archived",
		"role.admin", "role.editor", "role.viewer", "lang.en", "lang.fi", "delivery.pending", "delivery.sent", "delivery.failed",
		"renewal.years.one", "renewal.years.other", "renewal.months.one", "renewal.months.other",
		"notice.created", "notice.saved", "notice.renewed", "notice.archived", "notice.restored", "notice.deleted",
		"notice.signed_out", "notice.password_changed", "notice.user_created", "notice.password_set", "notice.task_sent",
		"api.unauthorized", "api.invalid_token", "api.forbidden", "api.not_found", "api.unavailable", "api.internal",
		"api.invalid_json", "api.validation", "api.too_large", "api.idempotency_key_reused"} {
		used[k] = true
	}
	if len(used) < 150 {
		t.Fatalf("found only %d keys; is the scan broken?", len(used))
	}
	for k := range used {
		if _, plural := en[k+".one"]; plural || strings.HasSuffix(k, ".") {
			continue // the base of a plural, or a prefix such as "status." completed at run time
		}
		if _, ok := en[k]; !ok {
			t.Errorf("missing key %q", k)
		}
	}
}

func TestFormatting(t *testing.T) {
	en, fi := For("en"), For("fi")
	d := domain.MustDate("2026-03-05")
	if en.Date(d) != "5 Mar 2026" || fi.Date(d) != "5.3.2026" || en.Date(domain.Date{}) != "–" {
		t.Errorf("dates %q %q", en.Date(d), fi.Date(d))
	}
	if fi.Month(d) != "maaliskuu 2026" || en.Month(d) != "March 2026" {
		t.Error("month names")
	}
	cases := map[int][2]string{0: {"expires today", "päättyy tänään"}, 1: {"expires tomorrow", "päättyy huomenna"},
		5: {"expires in 5 days", "päättyy 5 päivän päästä"}, -1: {"expired yesterday", "vanheni eilen"}, -3: {"expired 3 days ago", "vanheni 3 päivää sitten"}}
	for n, want := range cases {
		if en.DaysLeft(n) != want[0] || fi.DaysLeft(n) != want[1] {
			t.Errorf("%d: %q %q", n, en.DaysLeft(n), fi.DaysLeft(n))
		}
	}
	if en.Months(12) != "1 year" || en.Months(36) != "3 years" || fi.Months(18) != "18 kuukautta" || fi.Months(1) != "1 kuukausi" || en.Months(0) != "Not set" {
		t.Error("renewal periods")
	}
	if en.Step(domain.ExpiredStep) != "after expiry" || fi.Step(30) != "30 päivää ennen" || en.Step(0) != "on the expiry day" {
		t.Error("steps")
	}
	if For("sv").Lang != "en" || en.T("no.such.key") != "no.such.key" {
		t.Error("fallbacks")
	}
}

func TestPick(t *testing.T) {
	for header, want := range map[string]string{"fi-FI,fi;q=0.9,en;q=0.8": "fi", "sv-SE, en-GB;q=0.8": "en", "": "fi", "de": "fi"} {
		if got := Pick(header, "fi"); got != want {
			t.Errorf("%q: %s", header, got)
		}
	}
}
