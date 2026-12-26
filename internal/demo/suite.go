package demo

import (
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// The demo data of JSP-IT Business Suite (POST /api/suite/demo): the documents of a small Finnish company, Esimerkki Oy
// (Example Ltd). The store marks every row, so that the suite can remove the data again. The people are made up and
// their addresses end in .invalid, a domain that can never be real.

var suitePeople = []struct {
	name, email string
	role        store.Role
}{
	{"Maija Virtanen", "maija.virtanen@demo.invalid", store.RoleEditor},
	{"Juha Nieminen", "juha.nieminen@demo.invalid", store.RoleEditor},
	{"Timo Korhonen", "timo.korhonen@demo.invalid", store.RoleEditor},
	{"Laura Hämäläinen", "laura.hamalainen@demo.invalid", store.RoleViewer},
}

// Indexes in suitePeople, and the special people of the store.
const (
	maija  = 0
	juha   = 1
	timo   = 2
	laura  = 3
	caller = store.DemoCaller // the administrator who adds the demo data
	nobody = store.DemoNobody
)

type suiteDoc struct {
	en, fi           string
	category         int // index in categories
	identifier       string
	ownerEN, ownerFI string
	responsible      int
	issuer           string
	expiresIn        int // days from today
	noExpiry         bool
	confidential     bool
	archived         bool
	renewals         int  // renewals in the history
	renewedToday     bool // the latest renewal was recorded today, by todayBy
	todayBy          int
	sentAsTask       bool // the renewal was sent as a task to Business Checklists yesterday, by the responsible person
	// sourceApp is the app the document was made from, with the record's title there in English and Finnish.
	sourceApp, sourceEN, sourceFI string
}

var suiteIssuersFI = map[string]string{"Tachograph workshop": "Ajopiirturikorjaamo"}

// suiteDocs are the example documents. The administrator who adds them is responsible for some, so that their own
// numbers and their day in the suite show something: one of their documents expires today, two of their reminders
// fall on today, and they recorded a renewal earlier today.
var suiteDocs = []suiteDoc{
	{en: "Forklift 2 periodic inspection", fi: "Trukki 2, määräaikaistarkastus", category: 2, identifier: "INSP-2291",
		ownerEN: "Forklift 2", ownerFI: "Trukki 2", responsible: caller, issuer: "Inspection company", expiresIn: 0, renewals: 2},
	{en: "Lifting platform inspection", fi: "Henkilönostimen tarkastus", category: 2, identifier: "INSP-1177",
		ownerEN: "Lifting platform", ownerFI: "Henkilönostin", responsible: caller, issuer: "Inspection company", expiresIn: -3,
		sentAsTask: true},
	{en: "Liability insurance certificate", fi: "Vastuuvakuutustodistus", category: 4, identifier: "POL-772001",
		ownerEN: "Example Ltd", ownerFI: "Esimerkki Oy", responsible: caller, issuer: "Insurance company", expiresIn: 14, renewals: 1,
		sourceApp: "contract-reminder", sourceEN: "Club room renovation", sourceFI: "Kerhohuoneen remontti"},
	{en: "Emergency plan review", fi: "Pelastussuunnitelman tarkistus", category: 1,
		ownerEN: "Main office", ownerFI: "Pääkonttori", responsible: caller, expiresIn: 30},
	{en: "Fire alarm system inspection", fi: "Paloilmoitinjärjestelmän määräaikaistarkastus", category: 2, identifier: "PIL-5521",
		ownerEN: "Main office", ownerFI: "Pääkonttori", responsible: caller, issuer: "Inspection company", expiresIn: 37},
	{en: "Quality management certificate (ISO 9001)", fi: "Laatujärjestelmäsertifikaatti (ISO 9001)", category: 5, identifier: "QMS-10442",
		ownerEN: "Example Ltd", ownerFI: "Esimerkki Oy", responsible: caller, issuer: "Certification body", expiresIn: 150, renewals: 1},
	{en: "Security clearance", fi: "Turvallisuusselvitys", category: 0, ownerEN: "Timo Korhonen", ownerFI: "Timo Korhonen",
		responsible: caller, issuer: "Authority", expiresIn: 300, confidential: true},
	{en: "Vehicle fleet insurance certificate", fi: "Ajoneuvovakuutustodistus", category: 4, identifier: "POL-881945",
		ownerEN: "Vans 1–3", ownerFI: "Pakettiautot 1–3", responsible: caller, issuer: "Insurance company", expiresIn: 369, renewals: 1,
		renewedToday: true, todayBy: caller},
	{en: "Hot work card", fi: "Tulityökortti", category: 1, identifier: "TT-48213", ownerEN: "Oskari Heikkinen", ownerFI: "Oskari Heikkinen",
		responsible: maija, issuer: "Training provider", expiresIn: -12, renewals: 1},
	{en: "Working at height card", fi: "Korkealla työskentelyn kortti", category: 1, identifier: "KT-90122", ownerEN: "Mikko Rantanen",
		ownerFI: "Mikko Rantanen", responsible: maija, issuer: "Training provider", expiresIn: 21},
	{en: "Occupational safety card", fi: "Työturvallisuuskortti", category: 1, identifier: "TTK-93410", ownerEN: "Antti Laine",
		ownerFI: "Antti Laine", responsible: juha, issuer: "Training provider", expiresIn: 1766,
		sourceApp: "employee-onboarding", sourceEN: "Onboarding: Antti Laine", sourceFI: "Perehdytys: Antti Laine"},
	{en: "First aid card", fi: "Ensiapukortti", category: 0, identifier: "EA-55710", ownerEN: "Sanna Koivisto", ownerFI: "Sanna Koivisto",
		responsible: maija, issuer: "First aid trainer", expiresIn: 75, renewals: 1},
	{en: "Fire extinguishers annual service", fi: "Käsisammuttimien vuosihuolto", category: 2, ownerEN: "Main office",
		ownerFI: "Pääkonttori", responsible: juha, issuer: "Fire safety service", expiresIn: 7, renewals: 1},
	{en: "Pressure equipment inspection (compressor)", fi: "Painelaitteen tarkastus (kompressori)", category: 2, identifier: "PL-30417",
		ownerEN: "Compressor", ownerFI: "Kompressori", responsible: juha, issuer: "Inspection company", expiresIn: 0},
	{en: "Electrical installation periodic inspection", fi: "Sähkölaitteiston määräaikaistarkastus", category: 2, identifier: "SLT-2208",
		ownerEN: "Warehouse", ownerFI: "Varasto", responsible: juha, issuer: "Inspection company", expiresIn: 26},
	{en: "Tachograph calibration", fi: "Ajopiirturin tarkastus", category: 2, identifier: "AP-6612", ownerEN: "Van 2",
		ownerFI: "Pakettiauto 2", responsible: juha, issuer: "Tachograph workshop", expiresIn: 10},
	{en: "Professional driver's qualification", fi: "Kuljettajan ammattipätevyys", category: 0, identifier: "CPC-71230",
		ownerEN: "Jari Salonen", ownerFI: "Jari Salonen", responsible: juha, issuer: "Driving school", expiresIn: 55},
	{en: "Forklift 1 periodic inspection", fi: "Trukki 1, määräaikaistarkastus", category: 2, identifier: "INSP-1904",
		ownerEN: "Forklift 1 (sold)", ownerFI: "Trukki 1 (myyty)", responsible: juha, issuer: "Inspection company", expiresIn: -200,
		archived: true},
	{en: "Scaffolding inspection", fi: "Telineiden käyttöönottotarkastus", category: 2, ownerEN: "Site Koivurinteentie 4",
		ownerFI: "Työmaa Koivurinteentie 4", responsible: timo, issuer: "Inspection company", expiresIn: -1},
	{en: "Road safety card", fi: "Tieturvakortti", category: 1, identifier: "TTV-11873", ownerEN: "Jari Salonen", ownerFI: "Jari Salonen",
		responsible: timo, issuer: "Training provider", expiresIn: 2},
	{en: "Electrical safety qualification", fi: "Sähkötyöturvallisuuskortti", category: 0, identifier: "ST-33018",
		ownerEN: "Mikko Rantanen", ownerFI: "Mikko Rantanen", responsible: timo, issuer: "Training provider", expiresIn: 1093,
		renewals: 1, renewedToday: true, todayBy: timo},
	{en: "Workers' compensation insurance certificate", fi: "Työtapaturmavakuutustodistus", category: 4, identifier: "POL-660312",
		ownerEN: "Example Ltd", ownerFI: "Esimerkki Oy", responsible: laura, issuer: "Insurance company", expiresIn: 3},
	{en: "Food premises registration", fi: "Elintarvikehuoneiston rekisteröinti", category: 3, identifier: "REG-2019-044",
		ownerEN: "Café", ownerFI: "Kahvila", responsible: nobody, issuer: "Municipal authority", noExpiry: true},
}

// Suite returns the suite's demo data in lang ("fi" or "en"), with dates relative to now in loc: documents that
// expired, expire today, within a week, within a month and later, renewals in the past and two recorded earlier
// today.
func Suite(lang string, now time.Time, loc *time.Location) store.DemoData {
	now = now.Truncate(time.Second)
	today := domain.DateOf(now, loc)
	at := func(d domain.Date, hour, minute int) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day(), hour, minute, 0, 0, loc)
	}
	// Renewals recorded today happen before now, never in the future.
	start := at(today, 0, 0)
	earlierToday := func(ago time.Duration, part int64) time.Time {
		t := now.Add(-ago)
		if t.Before(start) {
			t = start.Add(now.Sub(start) * time.Duration(part) / 3).Truncate(time.Second)
		}
		if t.Before(start) {
			t = start
		}
		return t
	}
	todaySlots := []time.Time{earlierToday(2*time.Hour+10*time.Minute, 1), earlierToday(25*time.Minute, 2)}

	var data store.DemoData
	for _, p := range suitePeople {
		data.Users = append(data.Users, store.User{Email: p.email, Name: p.name, Role: p.role, Language: lang})
	}
	// The default categories may exist in the other language: the demo data uses them as they are.
	for _, c := range categories {
		name, desc, other := c.en, c.enDesc, c.fi
		if lang == "fi" {
			name, desc, other = c.fi, c.fiDesc, c.en
		}
		data.Categories = append(data.Categories, store.DemoCategory{
			Category:   store.Category{Name: name, Description: desc, ReminderDays: c.days, RenewalMonths: c.months},
			OtherNames: []string{other},
		})
	}
	slot := 0
	for i, d := range suiteDocs {
		title, owner, issuer := d.en, d.ownerEN, d.issuer
		if lang == "fi" {
			title, owner = d.fi, d.ownerFI
			if fi, ok := issuersFI[issuer]; ok {
				issuer = fi
			} else if fi, ok := suiteIssuersFI[issuer]; ok {
				issuer = fi
			}
		}
		months := categories[d.category].months
		if months == 0 {
			months = 12
		}
		var issue, expiry domain.Date
		if d.noExpiry {
			issue = today.AddDays(-900)
		} else {
			expiry = today.AddDays(d.expiresIn)
			issue = expiry.AddMonths(-months).AddDays(1)
		}
		// The document starts from older dates and is renewed up to the current ones.
		first, firstExpiry := issue, expiry
		for range d.renewals {
			first, firstExpiry = first.AddMonths(-months), firstExpiry.AddMonths(-months)
		}
		var renewals []store.DemoRenewal
		for k := d.renewals; k > 0; k-- {
			r := store.DemoRenewal{NewIssue: issue.AddMonths(-months * (k - 1)), NewExpiry: expiry.AddMonths(-months * (k - 1)), By: d.responsible}
			if r.By == nobody {
				r.By = caller
			}
			r.RenewedOn = r.NewIssue.AddDays(-3)
			if !r.RenewedOn.Before(today) {
				r.RenewedOn = today.AddDays(-1)
			}
			r.At = at(r.RenewedOn, 9+i%7, 5*(i%12))
			if k == 1 && d.renewedToday {
				r.RenewedOn, r.By, r.At = today, d.todayBy, todaySlots[slot%len(todaySlots)]
				slot++
			}
			renewals = append(renewals, r)
		}
		created := at(first, 8, 30)
		if limit := now.Add(-24 * time.Hour); created.After(limit) {
			created = limit
		}
		var task *store.DemoTask
		if d.sentAsTask {
			task = &store.DemoTask{App: "business-checklists", AppName: "Business Checklists",
				Title: i18n.For(lang).T("task.title", title), SentAt: at(today.AddDays(-1), 14, 10), By: d.responsible}
		}
		var source *store.DocumentSource
		if d.sourceApp != "" {
			source = &store.DocumentSource{App: d.sourceApp, Title: d.sourceEN}
			if lang == "fi" {
				source.Title = d.sourceFI
			}
		}
		data.Documents = append(data.Documents, store.DemoDocument{
			Input: store.DocumentInput{Title: title, Identifier: d.identifier, Owner: owner, Issuer: issuer, IssueDate: first,
				ExpiryDate: firstExpiry, Confidential: d.confidential},
			Category: d.category, Responsible: d.responsible, Archived: d.archived, CreatedAt: created, Renewals: renewals,
			Task: task, Source: source,
		})
	}
	return data
}
