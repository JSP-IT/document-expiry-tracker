// Package demo creates the default categories and, on request, example documents and people for trying the
// tracker. All names and numbers are made up.
package demo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

type category struct {
	en, fi         string
	enDesc, fiDesc string
	days           []int
	months         int
}

// Categories are the default categories created on first start.
var categories = []category{
	{"Employee qualifications", "Henkilöstön pätevyydet", "Cards, licences and training that a person needs for the job.",
		"Henkilön työssään tarvitsemat kortit, luvat ja koulutukset.", []int{60, 14}, 36},
	{"Workplace safety", "Työturvallisuus", "Safety training and site-specific permits.",
		"Turvallisuuskoulutukset ja työmaakohtaiset luvat.", []int{60, 30, 7}, 60},
	{"Equipment inspections", "Laitteiden tarkastukset", "Periodic inspections and servicing of machines and equipment.",
		"Koneiden ja laitteiden määräaikaistarkastukset ja huollot.", []int{30, 7, 0}, 12},
	{"Business permits", "Luvat ja ilmoitukset", "Permits and registrations of the business.",
		"Yrityksen luvat ja rekisteröinnit.", []int{120, 60, 30}, 0},
	{"Insurance certificates", "Vakuutustodistukset", "Certificates of insurance that customers or contracts require.",
		"Asiakkaiden tai sopimusten edellyttämät vakuutustodistukset.", []int{45, 14}, 12},
	{"Professional certifications", "Ammattisertifikaatit", "Certifications of the company and its people.",
		"Yrityksen ja henkilöstön sertifikaatit.", []int{90, 30}, 36},
}

// SeedCategories creates the default categories in lang if there are none yet.
func SeedCategories(ctx context.Context, st *store.Store, lang string) error {
	existing, err := st.Categories(ctx)
	if err != nil || len(existing) > 0 {
		return err
	}
	for _, c := range categories {
		name, desc := c.en, c.enDesc
		if lang == "fi" {
			name, desc = c.fi, c.fiDesc
		}
		if _, err := st.SaveCategory(ctx, store.Category{Name: name, Description: desc, ReminderDays: c.days, RenewalMonths: c.months}); err != nil {
			return err
		}
	}
	return nil
}

type person struct {
	en, fi string
	email  string
	role   store.Role
}

var issuersFI = map[string]string{"Training provider": "Koulutusyritys", "First aid trainer": "Ensiapukouluttaja",
	"Inspection company": "Tarkastuslaitos", "Fire safety service": "Paloturvallisuusyritys", "Municipal authority": "Kunnan elintarvikevalvonta",
	"Insurance company": "Vakuutusyhtiö", "Certification body": "Sertifiointilaitos", "Driving school": "Autokoulu", "Authority": "Viranomainen"}

var people = []person{
	{"Maria Example", "Maija Esimerkki", "maria@example.com", store.RoleEditor},
	{"Tom Sample", "Teemu Testinen", "tom@example.com", store.RoleEditor},
	{"Vera Viewer", "Veera Lukija", "vera@example.com", store.RoleViewer},
}

type doc struct {
	en, fi           string
	category         int // index in categories
	identifier       string
	ownerEN, ownerFI string
	responsible      int // index in people, -1: the administrator
	issuer           string
	expiresIn        int // days from today; 0 with noExpiry means none
	noExpiry         bool
	confidential     bool
	archived         bool
	renewals         int // earlier renewals to record
}

var docs = []doc{
	{"Hot work card", "Tulityökortti", 1, "TT-48213", "Anna Lindqvist", "Anna Lindqvist", 0, "Training provider", -12, false, false, false, 1},
	{"Occupational safety card", "Työturvallisuuskortti", 1, "TTK-90122", "Mikko Rantanen", "Mikko Rantanen", 0, "Training provider", 21, false, false, false, 0},
	{"First aid card", "Ensiapukortti", 0, "EA-55710", "Sanna Koivisto", "Sanna Koivisto", 1, "First aid trainer", 75, false, false, false, 1},
	{"Forklift 2 periodic inspection", "Trukki 2, määräaikaistarkastus", 2, "INSP-2291", "Forklift 2", "Trukki 2", 1, "Inspection company", 5, false, false, false, 2},
	{"Fire extinguishers annual service", "Käsisammuttimien vuosihuolto", 2, "", "Main office", "Pääkonttori", 0, "Fire safety service", 40, false, false, false, 1},
	{"Lifting platform inspection", "Henkilönostimen tarkastus", 2, "INSP-1177", "Lifting platform", "Henkilönostin", 1, "Inspection company", -3, false, false, false, 0},
	{"Food premises registration", "Elintarvikehuoneiston rekisteröinti", 3, "REG-2019-044", "Café", "Kahvila", -1, "Municipal authority", 0, true, false, false, 0},
	{"Liability insurance certificate", "Vastuuvakuutustodistus", 4, "POL-772001", "Company", "Yritys", -1, "Insurance company", 28, false, false, false, 1},
	{"Vehicle fleet insurance certificate", "Ajoneuvovakuutustodistus", 4, "POL-881945", "Vans 1–3", "Pakettiautot 1–3", 0, "Insurance company", 200, false, false, false, 0},
	{"Quality management certificate (ISO 9001)", "Laatujärjestelmäsertifikaatti (ISO 9001)", 5, "QMS-10442", "Company", "Yritys", -1, "Certification body", 150, false, false, false, 1},
	{"Electrical safety qualification", "Sähkötyöturvallisuuskortti", 0, "ST-33018", "Mikko Rantanen", "Mikko Rantanen", 0, "Training provider", 95, false, false, false, 0},
	{"Professional driver's qualification", "Kuljettajan ammattipätevyys", 0, "CPC-71230", "Jari Salonen", "Jari Salonen", 1, "Driving school", 55, false, false, false, 0},
	{"Security clearance", "Turvallisuusselvitys", 0, "", "Anna Lindqvist", "Anna Lindqvist", -1, "Authority", 300, false, true, false, 0},
	{"Forklift 1 periodic inspection", "Trukki 1, määräaikaistarkastus", 2, "INSP-1904", "Forklift 1 (sold)", "Trukki 1 (myyty)", 1, "Inspection company", -200, false, false, true, 0},
}

// ErrNotEmpty is returned when the database already has documents.
var ErrNotEmpty = errors.New("the database already has documents; demo data is added only to an empty database")

// Seed adds example people and documents in lang. The administrator (adminID) is responsible for some of them.
// Seed refuses to run when there are documents already.
func Seed(ctx context.Context, st *store.Store, lang string, today domain.Date, adminID int64) error {
	existing, err := st.Documents(ctx, store.Filter{Today: today}, store.Viewer{UserID: adminID, Admin: true})
	if err != nil {
		return err
	}
	archived, err := st.Documents(ctx, store.Filter{Today: today, Archived: true}, store.Viewer{UserID: adminID, Admin: true})
	if err != nil {
		return err
	}
	if len(existing)+len(archived) > 0 {
		return ErrNotEmpty
	}
	if err := SeedCategories(ctx, st, lang); err != nil {
		return err
	}
	cats, err := st.Categories(ctx)
	if err != nil {
		return err
	}
	catID := map[string]int64{}
	for _, c := range cats {
		catID[c.Name] = c.ID
	}

	var userIDs []int64
	for _, p := range people {
		name := p.en
		if lang == "fi" {
			name = p.fi
		}
		u, err := st.UserByEmail(ctx, p.email)
		if err == nil {
			userIDs = append(userIDs, u.ID)
			continue
		}
		if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		// Demo people cannot sign in until an administrator sets a password for them.
		hash, err := auth.HashPassword(randomPassword())
		if err != nil {
			return err
		}
		id, err := st.CreateUser(ctx, store.User{Email: p.email, Name: name, Role: p.role, Language: lang, Active: true, PasswordHash: hash})
		if err != nil {
			return err
		}
		userIDs = append(userIDs, id)
	}

	for _, d := range docs {
		c := categories[d.category]
		catName, title, owner, issuer := c.en, d.en, d.ownerEN, d.issuer
		if lang == "fi" {
			catName, title, owner, issuer = c.fi, d.fi, d.ownerFI, issuersFI[d.issuer]
		}
		responsible := adminID
		if d.responsible >= 0 {
			responsible = userIDs[d.responsible]
		}
		months := c.months
		if months == 0 {
			months = 12
		}
		var expiry, issue domain.Date
		if !d.noExpiry {
			expiry = today.AddDays(d.expiresIn)
			issue = expiry.AddMonths(-months).AddDays(1)
		} else {
			issue = today.AddDays(-900)
		}
		// Documents with earlier renewals start from older dates and are renewed up to the current ones.
		firstIssue, firstExpiry := issue, expiry
		for i := 0; i < d.renewals; i++ {
			firstIssue, firstExpiry = firstIssue.AddMonths(-months), firstExpiry.AddMonths(-months)
		}
		in := store.DocumentInput{Title: title, CategoryID: catID[catName], Identifier: d.identifier, Owner: owner,
			ResponsibleID: responsible, Issuer: issuer, IssueDate: firstIssue, ExpiryDate: firstExpiry, Confidential: d.confidential}
		id, err := st.CreateDocument(ctx, in, adminID)
		if err != nil {
			return fmt.Errorf("demo document %q: %w", title, err)
		}
		for i := d.renewals; i > 0; i-- {
			newIssue, newExpiry := issue.AddMonths(-months*(i-1)), expiry.AddMonths(-months*(i-1))
			renewedOn := newIssue.AddDays(-3)
			if renewedOn.After(today) {
				renewedOn = today
			}
			if err := st.Renew(ctx, id, renewedOn, newIssue, newExpiry, "", responsible); err != nil {
				return err
			}
		}
		if d.archived {
			if err := st.SetArchived(ctx, id, true, adminID); err != nil {
				return err
			}
		}
	}
	return nil
}

func randomPassword() string {
	b := make([]byte, 24)
	rand.Read(b)
	return hex.EncodeToString(b)
}
