// Package photos finds the photos of the reports, and makes them ready to download with what is drawn on them.
//
// They are the ones of the answers in reports that are finished or wait for approval and are not in the archive, at a
// site and of a checklist whose results the person may see. A photo of a question that was not asked in the end is not
// among them, as it is not in the report.
package photos

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/files"
	"audit/internal/model"
	"audit/internal/pdf"
	"audit/internal/pictures"
)

const (
	// PageSize is how many photos a list gives at a time.
	PageSize = 60
	// longestSide is the largest window that Chrome draws in as it is told to.
	longestSide = 8192
	// longest is how long the drawing on one photo may take, with the start of Chrome.
	longest = time.Minute
)

var (
	// ErrNoChrome means that nothing can draw on the photos.
	ErrNoChrome = errors.New("there is no Chrome to draw on the photo with")
	ErrFailed   = errors.New("what is drawn on the photo could not be put on it")
	// ErrUnread means that its storage did not give it.
	ErrUnread = errors.New("the photo could not be read")
)

// Reason says in plain words why there is no photo to download. It is empty for any other error.
func Reason(err error) string {
	switch {
	case errors.Is(err, ErrNoChrome):
		return "Google Chrome puts what is drawn on a photo on it, and it is not on the server."
	case errors.Is(err, ErrFailed):
		return "What is drawn on it could not be put on it. Try it again later."
	case errors.Is(err, ErrUnread):
		return "It could not be read from the photo storage. Try it again later."
	}
	return ""
}

// Draw turns a page of the app into a PNG of a size.
type Draw func(ctx context.Context, address string, width, height int) ([]byte, error)

type Service struct {
	db    *db.DB
	files *files.Service
	draw  Draw
	base  string
	now   func() time.Time
	// One photo at a time: a large one takes much memory while it is open.
	turn chan struct{}
}

type Options struct {
	DB    *db.DB
	Files *files.Service
	// Draw is nil when there is no Chrome.
	Draw Draw
	// Base is the address where our own Chrome reaches the app.
	Base string
	Now  func() time.Time
}

func New(o Options) *Service {
	return &Service{db: o.DB, files: o.Files, draw: o.Draw, base: o.Base, now: o.Now, turn: make(chan struct{}, 1)}
}

// Asked says which photos a list is of. Of the filter the status, the search and the archive do not count here.
type Asked struct {
	Filter model.AuditFilter
	// Failed is for the ones whose question failed.
	Failed bool
}

const (
	audited = ` FROM audits a
	JOIN checklist_versions v ON v.id = a.checklist_version_id
	JOIN sites s ON s.id = a.site_id`
	// photo has a photo with the result of its question, and inReport is the condition for the ones in the report of an
	// audit a.
	photo    = `files f JOIN answer_results r ON r.audit_id = f.audit_id AND r.question_id = f.question_id`
	inReport = `f.audit_id = a.id AND f.kind = 'photo' AND f.action_id IS NULL AND f.archived_at IS NULL AND f.stored_at IS NOT NULL`
	// inOrder is for the photos of audits j that come in their order.
	inOrder = ` ORDER BY j.key, r.place, f.taken_at, f.id LIMIT ? OFFSET ?`
)

// wanted is the condition for the photos of an audit a that a list has.
func (a Asked) wanted() string {
	if a.Failed {
		return inReport + ` AND r.failed = 1`
	}
	return inReport
}

// scope is a condition for the audits a whose photos somebody may see.
func scope(who access.Person) (string, []any) {
	covered, args := who.Filter(model.MaySeeResults, `a.site_id`, `v.checklist_id`)
	return `a.company_id = ? AND a.archived_at IS NULL AND a.status IN ('finished', 'waiting') AND ` + covered, append([]any{who.CompanyID}, args...)
}

// some are photos of one audit that come one after the other in a list.
type some struct {
	auditID, date, site, siteID, started string
	count                                int
}

// found returns the audits that have photos for a list, in the order of the list.
func (s *Service) found(ctx context.Context, tx *sql.Tx, who access.Person, asked Asked) ([]some, error) {
	where, args := scope(who)
	days, more, err := audits.Within(ctx, tx, who.CompanyID, s.now(), asked.Filter)
	if err != nil {
		return nil, err
	}
	narrow, others := audits.Narrow(asked.Filter)
	// Counting them audit by audit is quicker than one large sum.
	rows, err := tx.QueryContext(ctx, `SELECT a.id, a.audit_date, s.name, a.site_id, a.started_at, (SELECT count(*) FROM `+photo+` WHERE `+asked.wanted()+`)`+audited+` WHERE `+where+days+narrow, slices.Concat(args, more, others)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []some
	for rows.Next() {
		var one some
		if err := rows.Scan(&one.auditID, &one.date, &one.site, &one.siteID, &one.started, &one.count); err != nil {
			return nil, err
		}
		one.site = strings.ToLower(one.site)
		if one.count > 0 {
			out = append(out, one)
		}
	}
	slices.SortFunc(out, func(a, b some) int {
		return cmp.Or(cmp.Compare(b.date, a.date), cmp.Compare(a.site, b.site), cmp.Compare(a.siteID, b.siteID), cmp.Compare(b.started, a.started), cmp.Compare(a.auditID, b.auditID))
	})
	return out, rows.Err()
}

// List returns one page of the photos, newest day first, and on a day by site, audit and question.
func (s *Service) List(ctx context.Context, who access.Person, asked Asked, page int) (model.PhotoList, error) {
	out := model.PhotoList{Photos: []model.PhotoRow{}, Questions: map[string]model.Question{}, Limited: !who.SeesAllOf(access.Thing{})}
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true}) // so that the total and the page are of one moment
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	all, err := s.found(ctx, tx, who, asked)
	if err != nil {
		return out, err
	}
	for _, one := range all {
		out.Total += one.count
	}
	return out, s.fill(ctx, tx, &out, all, asked, page*PageSize)
}

// part finds the audits that have the photos from a number on, up to a size, and how many photos of the first are
// before that.
func part(all []some, from, size int) (ids string, skip int) {
	var in []string
	before := 0
	for _, one := range all {
		if before+one.count > from && before < from+size {
			if in == nil {
				skip = from - before
			}
			in = append(in, one.auditID)
		}
		before += one.count
	}
	return db.List(in), skip
}

// fill reads the photos of a page, and the questions that they are of.
func (s *Service) fill(ctx context.Context, tx *sql.Tx, out *model.PhotoList, all []some, asked Asked, from int) error {
	ids, skip := part(all, from, PageSize)
	rows, err := tx.QueryContext(ctx,
		`SELECT f.id, a.id, a.status, a.audit_date, a.site_id, s.name, c.name, trim(u.first_name || ' ' || u.last_name), v.id, f.question_id, n.value, coalesce(n.comment, ''),
		   CASE WHEN r.passed THEN 'passed' WHEN r.failed THEN 'failed' WHEN r.not_applicable THEN 'not_applicable' ELSE 'none' END, f.width, f.height, f.marks
		 FROM json_each(?) j CROSS JOIN audits a ON a.id = j.value
		 JOIN checklist_versions v ON v.id = a.checklist_version_id JOIN sites s ON s.id = a.site_id JOIN checklists c ON c.id = v.checklist_id JOIN users u ON u.id = a.auditor_id,
		 `+photo+` LEFT JOIN answers n ON n.audit_id = f.audit_id AND n.question_id = f.question_id WHERE `+asked.wanted()+inOrder, ids, PageSize, skip)
	if err != nil {
		return err
	}
	defer rows.Close()
	questions := map[string][]string{}
	for rows.Next() {
		var p model.PhotoRow
		var version, question, marks string
		var value sql.NullString
		if err := rows.Scan(&p.ID, &p.AuditID, &p.Status, &p.Date, &p.SiteID, &p.SiteName, &p.ChecklistName, &p.AuditorName, &version, &question, &value, &p.Comment, &p.How, &p.Width, &p.Height, &marks); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(marks), &p.Marks); err != nil {
			return err
		}
		if value.Valid {
			if err := json.Unmarshal([]byte(value.String), &p.Value); err != nil {
				return err
			}
		}
		p.Question = version + " " + question
		questions[version] = append(questions[version], question)
		out.Photos = append(out.Photos, p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for version, ids := range questions {
		content, err := audits.ContentOf(ctx, tx, version)
		if err != nil {
			return err
		}
		for _, section := range content.Sections {
			for _, group := range section.Groups {
				for _, q := range group.Questions {
					if slices.Contains(ids, q.ID) {
						out.Questions[version+" "+q.ID] = q
					}
				}
			}
		}
	}
	return nil
}

// IDs returns the photos of a list from its beginning, up to as many as can be downloaded at once.
func (s *Service) IDs(ctx context.Context, who access.Person, asked Asked) (model.PhotoIDs, error) {
	out := model.PhotoIDs{IDs: []string{}}
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	all, err := s.found(ctx, tx, who, asked)
	if err != nil {
		return out, err
	}
	ids, _ := part(all, 0, audits.MaxTogether)
	rows, err := tx.QueryContext(ctx, `SELECT f.id FROM json_each(?) j CROSS JOIN audits a ON a.id = j.value, `+photo+` WHERE `+asked.wanted()+inOrder, ids, audits.MaxTogether, 0)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return out, err
		}
		out.IDs = append(out.IDs, id)
	}
	return out, rows.Err()
}

// one is a photo that somebody may download.
type one struct {
	marks, date, site, checklist, question string
	width, height                          int
}

func (s *Service) one(ctx context.Context, who access.Person, id string) (one, error) {
	var p one
	where, args := scope(who)
	err := s.db.Read.QueryRowContext(ctx,
		`SELECT f.marks, f.width, f.height, a.audit_date, s.name, (SELECT name FROM checklists WHERE id = v.checklist_id),
		   coalesce((SELECT q.value ->> 'text' FROM json_each(v.content, '$.sections') t, json_each(t.value, '$.groups') g, json_each(g.value, '$.questions') q WHERE q.value ->> 'id' = f.question_id), '')`+
			audited+`, `+photo+` WHERE `+inReport+` AND `+where+` AND f.id = ?`, append(args, id)...).
		Scan(&p.marks, &p.width, &p.height, &p.date, &p.site, &p.checklist, &p.question)
	if errors.Is(err, sql.ErrNoRows) {
		return p, audits.ErrNotFound
	}
	return p, err
}

// NameFor names a photo for a list with its question, checklist, site and date, or gives nothing for one that this
// person does not see.
func (s *Service) NameFor(ctx context.Context, who access.Person, id string) (string, error) {
	p, err := s.one(ctx, who, id)
	if errors.Is(err, audits.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	day, err := time.Parse(time.DateOnly, p.date)
	return strings.Join([]string{p.question, p.checklist, p.site, day.Format("2 Jan 2006")}, ", "), err
}

// Open returns a photo as large as it is, as a JPEG with what is drawn on it. Its name has no ending, and puts several
// of them in the order of their dates.
func (s *Service) Open(ctx context.Context, who access.Person, id string) ([]byte, string, error) {
	p, err := s.one(ctx, who, id)
	if err != nil {
		return nil, "", err
	}
	name := p.date + ", " + pdf.SafeName(p.site) + ", " + pdf.SafeName(p.checklist)
	if p.marks != "[]" {
		if s.draw == nil {
			return nil, "", ErrNoChrome
		}
		select {
		case s.turn <- struct{}{}:
			defer func() { <-s.turn }()
		case <-ctx.Done():
			return nil, "", ctx.Err()
		}
	}
	photo, err := s.read(ctx, who, id)
	if err == nil && p.marks != "[]" {
		if photo, err = s.marked(ctx, p, photo); err != nil {
			err = errors.Join(ErrFailed, err)
		}
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	return photo, name, err
}

func (s *Service) read(ctx context.Context, who access.Person, id string) ([]byte, error) {
	file, err := s.files.Open(ctx, who.CompanyID, id, pictures.Full)
	if errors.Is(err, audits.ErrNotFound) {
		return nil, err
	}
	if err != nil {
		return nil, errors.Join(ErrUnread, err)
	}
	defer file.Close()
	photo, err := io.ReadAll(file)
	if err != nil {
		return nil, errors.Join(ErrUnread, err)
	}
	return photo, nil
}

// marked has the marks drawn by the same page that draws them on every screen.
func (s *Service) marked(ctx context.Context, p one, photo []byte) ([]byte, error) {
	inTime, cancel := context.WithTimeout(ctx, longest)
	defer cancel()
	// Behind the # nothing of it goes over the line.
	address := fmt.Sprintf(`%s/print/marks#%s`, s.base, url.PathEscape(fmt.Sprintf(`{"width":%d,"height":%d,"marks":%s}`, p.width, p.height, p.marks)))
	size := min(1, float64(longestSide)/float64(max(p.width, p.height, 1)))
	drawn, err := s.draw(inTime, address, max(1, int(float64(p.width)*size)), max(1, int(float64(p.height)*size)))
	if err != nil {
		return nil, err
	}
	return pictures.Marked(photo, drawn)
}
