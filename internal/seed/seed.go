// Package seed fills an empty database with the sample company.
package seed

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"audit/internal/auth"
	"audit/internal/checklists"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/files"
	"audit/internal/mail"
	"audit/internal/model"
)

// OwnerEmail signs in with SEED_PASSWORD, as everybody else of the sample company does.
const OwnerEmail = "owner@northside.example"

// The sample company always has this id, which is how a second run knows it is already there.
const companyID = "019b6700-0000-7000-8000-000000000001"

const timeZone = "Europe/London"

// ErrNotEmpty means there is data of someone's own, which the sample must not be mixed with.
var ErrNotEmpty = errors.New("there is already data here, so the sample data was not added")

// Run adds the sample data. added is false when it was already there.
func Run(ctx context.Context, database *db.DB, kept *files.Service, password string, now time.Time) (added bool, err error) {
	if err := auth.CheckNewPassword(password); err != nil {
		return false, fmt.Errorf("SEED_PASSWORD: %w", err)
	}
	hash, err := auth.HashPassword(ctx, password)
	if err != nil {
		return false, err
	}
	err = database.Tx(ctx, func(tx *sql.Tx) error {
		var all, sample int
		if err := tx.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE id = ?) FROM companies`, companyID).Scan(&all, &sample); err != nil {
			return err
		}
		if sample == 1 {
			return nil
		}
		if all > 0 {
			return ErrNotEmpty
		}
		added = true
		return add(ctx, tx, kept, hash, now)
	})
	return added && err == nil, err
}

// siteManagers get the reports of their site, by its code.
var siteManagers = map[string]string{"HS": "tom@northside.example", "MR": "priya@northside.example", "SK": "joel@northside.example"}

func add(ctx context.Context, tx *sql.Tx, kept *files.Service, passwordHash string, now time.Time) error {
	company := model.Company{ID: companyID, Name: "Northside", ShortName: "NS", UsualStart: "07:00", UsualFinish: "17:00", BrandColour: "#1F3A5F"}
	if err := companies.Add(ctx, tx, company, now); err != nil {
		return err
	}
	for _, site := range []model.Site{
		{Name: "Harbour Street", Code: "HS", Address: "12 Harbour Street", Postcode: "NT1 4HS", Latitude: new(55.0100), Longitude: new(-1.4460), TimeZone: timeZone},
		{Name: "Mill Road", Code: "MR", Address: "87 Mill Road", Postcode: "NT3 7MR", Latitude: new(55.0230), Longitude: new(-1.4720), TimeZone: timeZone},
		{Name: "Station Kiosk", Code: "SK", Address: "Platform 2, Central Station", Postcode: "NT1 1CS", Latitude: new(55.0060), Longitude: new(-1.4590), TimeZone: timeZone},
	} {
		site.ID = newID()
		if err := companies.AddSite(ctx, tx, companyID, site, now); err != nil {
			return err
		}
		for _, r := range []model.Recipient{{Kind: model.RecipientTo, Email: siteManagers[site.Code]}, {Kind: model.RecipientCc, Email: "office@northside.example"}} {
			if err := mail.AddSiteRecipient(ctx, tx, companyID, site.ID, r); err != nil {
				return err
			}
		}
	}
	ownerID := newID()
	if err := auth.AddUser(ctx, tx, companyID, model.Me{ID: ownerID, Email: OwnerEmail, FirstName: "Amara", LastName: "Osei", JobTitle: "Area manager", ShortName: "AO", TimeZone: timeZone, IsOwner: true}, passwordHash, now); err != nil {
		return err
	}
	for _, person := range []model.Me{
		{Email: "tom@northside.example", FirstName: "Tom", LastName: "Lindqvist", JobTitle: "Site manager, fire warden", ShortName: "TL", TimeZone: timeZone},
		{Email: "priya@northside.example", FirstName: "Priya", LastName: "Nair", JobTitle: "Site manager", ShortName: "PN", TimeZone: timeZone},
		{Email: "joel@northside.example", FirstName: "Joel", LastName: "Marsh", JobTitle: "Kiosk manager", ShortName: "JM", TimeZone: timeZone},
	} {
		if err := auth.AddUser(ctx, tx, companyID, person, passwordHash, now); err != nil {
			return err
		}
	}
	for _, list := range sampleChecklists {
		content := list.content()
		if err := list.addPictures(ctx, tx, kept, ownerID, content); err != nil {
			return err
		}
		if err := checklists.Add(ctx, tx, companyID, list.name, content, now); err != nil {
			return err
		}
	}
	return nil
}

type checklist struct {
	name     string
	sections []section
}

type section struct {
	name      string
	questions []question
	groups    []group
}

type group struct {
	name      string
	questions []question
}

type question struct {
	text string
	// critical: a Fail fails the whole audit.
	critical bool
	// photo: a Fail needs a photo.
	photo   bool
	tag     string
	help    string
	picture func() ([]byte, error)
	// action is what needs doing after a Fail, filled in for the auditor.
	action string
}

func (c checklist) content() model.Content {
	content := model.Content{Sections: []model.Section{}}
	for _, s := range c.sections {
		out := model.Section{ID: newID(), Name: s.name, Groups: []model.Group{questions("", s.questions)}}
		for _, g := range s.groups {
			out.Groups = append(out.Groups, questions(g.name, g.questions))
		}
		content.Sections = append(content.Sections, out)
	}
	return content
}

// addPictures keeps the example pictures of a checklist and puts their ids in its questions.
func (c checklist) addPictures(ctx context.Context, tx *sql.Tx, kept *files.Service, ownerID string, content model.Content) error {
	draw := map[string]func() ([]byte, error){}
	for _, s := range c.sections {
		for _, g := range append(s.groups, group{questions: s.questions}) {
			for _, q := range g.questions {
				draw[q.text] = q.picture
			}
		}
	}
	for _, s := range content.Sections {
		for _, g := range s.Groups {
			for i := range g.Questions {
				q := &g.Questions[i]
				if draw[q.Text] == nil {
					continue
				}
				picture, err := draw[q.Text]()
				if err != nil {
					return err
				}
				q.Picture = newID()
				if err := kept.AddPicture(ctx, tx, companyID, ownerID, q.ID, q.Picture, "Example picture.png", picture); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func questions(groupName string, list []question) model.Group {
	out := model.Group{ID: newID(), Name: groupName, Questions: []model.Question{}}
	for _, q := range list {
		tags := []string{}
		if q.tag != "" {
			tags = append(tags, q.tag)
		}
		pass := model.Answer{ID: newID(), Name: "Pass", Score: new(100), Colour: "#2E6B4F"}
		fail := model.Answer{ID: newID(), Name: "Fail", Score: new(0), Colour: "#A8322A", CountsAsFailed: true, PhotoRequired: q.photo, FailsAudit: q.critical}
		na := model.Answer{ID: newID(), Name: "N/A", Colour: "#56606E"}
		out.Questions = append(out.Questions, model.Question{
			ID: newID(), Text: q.text, Type: model.QuestionTypeButtons, Required: true, Active: true, Weight: 1,
			Help:    q.help,
			Answers: []model.Answer{pass, fail, na},
			Action:  model.Action{On: q.action != "", AnswerIDs: []string{fail.ID}, DefaultText: q.action},
			Tags:    tags, Links: []string{},
		})
	}
	return out
}

func newID() string {
	return uuid.Must(uuid.NewV7()).String()
}
