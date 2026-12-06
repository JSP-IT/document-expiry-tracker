package export

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

var today = domain.MustDate("2026-12-06")

func sample() []store.Document {
	months := 12
	return []store.Document{
		{ID: 1, Title: "=HYPERLINK(\"http://evil.example\")", CategoryName: "Työturvallisuus", Owner: "Äijälä", ResponsibleName: "Anna",
			ExpiryDate: domain.MustDate("2026-11-30"), ReminderDays: []int{30, 7}, RenewalMonths: months},
		{ID: 2, Title: "Trukin tarkastus", Identifier: "+358", ExpiryDate: domain.MustDate("2026-12-20"), ReminderDays: []int{30}},
		{ID: 3, Title: "Rekisteröinti", Reference: "@intranet", Confidential: true},
	}
}

func TestCSV(t *testing.T) {
	var buf bytes.Buffer
	if err := CSV(&buf, sample(), i18n.For("fi"), today); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.HasPrefix(out, "\uFEFF") {
		t.Error("no byte order mark")
	}
	if !strings.Contains(out, "\r\n") {
		t.Error("no CRLF line ends")
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(out, "\uFEFF")))
	r.Comma = ';'
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || rows[0][0] != "Asiakirja" || rows[0][7] != "Päättyy" {
		t.Fatalf("header %v", rows[0])
	}
	first := rows[1]
	if first[0] != "'=HYPERLINK(\"http://evil.example\")" {
		t.Errorf("formula not neutralised: %q", first[0])
	}
	if first[7] != "2026-11-30" || first[8] != "-6" || first[9] != "Vanhentunut" || first[10] != "12" || first[11] != "30, 7" {
		t.Errorf("row %v", first)
	}
	if rows[2][2] != "'+358" || rows[3][12] != "'@intranet" || rows[3][13] != "Kyllä" || rows[3][8] != "" {
		t.Errorf("rows %v %v", rows[2], rows[3])
	}

	buf.Reset()
	if err := CSV(&buf, sample(), i18n.For("en"), today); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Document,Category,") {
		t.Error("English CSV does not use commas")
	}
}

func TestPDF(t *testing.T) {
	for _, lang := range []string{"en", "fi"} {
		var buf bytes.Buffer
		info := ReportInfo{OrgName: "Esimerkki Oy", FilterText: "Kaikki", GeneratedAt: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC), Location: time.UTC}
		docs := sample()
		for i := 0; i < 80; i++ { // several pages
			docs = append(docs, store.Document{ID: int64(10 + i), Title: strings.Repeat("Pitkä nimi ", 8), ExpiryDate: today.AddDays(i)})
		}
		if err := PDF(&buf, docs, i18n.For(lang), today, info); err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(buf.Bytes(), []byte("%PDF-")) || buf.Len() < 2000 {
			t.Errorf("%s: not a PDF (%d bytes)", lang, buf.Len())
		}
	}
	var buf bytes.Buffer
	if err := PDF(&buf, nil, i18n.For("en"), today, ReportInfo{GeneratedAt: time.Now(), Location: time.UTC}); err != nil {
		t.Fatal(err)
	}
}
