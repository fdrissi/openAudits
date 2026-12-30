package setup_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/setup"
	"audit/internal/testkit"
)

type kit struct {
	*testing.T
	db      *db.DB
	setup   *setup.Service
	company string
	other   testkit.Other
	// owner and person are people of the sample company, and site is Harbour Street.
	owner, person, site string
}

func newKit(t *testing.T) *kit {
	t.Helper()
	k := &kit{T: t, db: testkit.Sample(t)}
	k.get(`SELECT id FROM companies`, &k.company)
	k.get(`SELECT id FROM users WHERE is_owner = 1`, &k.owner)
	k.get(`SELECT id FROM users WHERE first_name = 'Tom'`, &k.person)
	k.get(`SELECT id FROM sites WHERE code = 'HS'`, &k.site)
	k.other = testkit.Elsewhere(t, k.db)
	k.setup = setup.New(k.db, func() time.Time { return testkit.Start })
	return k
}

func (k *kit) get(query string, into any, args ...any) {
	k.Helper()
	if err := k.db.Read.QueryRowContext(k.Context(), query, args...).Scan(into); err != nil {
		k.Fatal(err)
	}
}

// me is the owner, as they ask for something.
func (k *kit) me() access.Person { return testkit.Who(k.T, k.db, k.owner) }

func (k *kit) count(query string, args ...any) (n int) {
	k.Helper()
	k.get(query, &n, args...)
	return n
}

// everything is all that is set up here and elsewhere, to see that nothing changed.
func (k *kit) everything() string {
	k.Helper()
	out := ""
	for _, table := range []string{"companies", "departments", "fixers", "tag_categories", "tags", "site_tags", "sites", "site_recipients", "priorities", "extra_fields", "extra_field_versions", "report_tags"} {
		rows, err := k.db.Read.QueryContext(k.Context(), `SELECT * FROM `+table+` ORDER BY 1, 2`)
		if err != nil {
			k.Fatal(err)
		}
		names, err := rows.Columns()
		if err != nil {
			k.Fatal(err)
		}
		for rows.Next() {
			values, into := make([]any, len(names)), make([]any, len(names))
			for i := range values {
				into[i] = &values[i]
			}
			if err := rows.Scan(into...); err != nil {
				k.Fatal(err)
			}
			line, err := json.Marshal(values)
			if err != nil {
				k.Fatal(err)
			}
			out += table + " " + string(line) + "\n"
		}
		if err := rows.Err(); err != nil {
			k.Fatal(err)
		}
		rows.Close()
	}
	return out
}

func (k *kit) department(name string) string {
	k.Helper()
	id := testkit.NewID()
	k.saveDepartment(id, model.DepartmentDetails{Name: name, ExtraTimeBy: model.ExtraTimeByAdmin})
	return id
}

func (k *kit) saveDepartment(id string, d model.DepartmentDetails) model.SetUp {
	k.Helper()
	out, err := k.setup.SaveDepartment(k.Context(), k.me(), id, d)
	if err != nil {
		k.Fatal(err)
	}
	return out
}

func (k *kit) fixer(f model.FixerDetails) string {
	k.Helper()
	id := testkit.NewID()
	k.saveFixer(id, f)
	return id
}

func (k *kit) saveFixer(id string, f model.FixerDetails) model.SetUp {
	k.Helper()
	out, err := k.setup.SaveFixer(k.Context(), k.me(), id, f)
	if err != nil {
		k.Fatal(err)
	}
	return out
}

func (k *kit) priority(p model.PriorityDetails) string {
	k.Helper()
	id := testkit.NewID()
	if _, err := k.setup.SavePriority(k.Context(), k.me(), id, p); err != nil {
		k.Fatal(err)
	}
	return id
}

func (k *kit) tags(name string, use model.TagUse, names ...string) (category string, tags []model.Tag) {
	k.Helper()
	category = testkit.NewID()
	for _, name := range names {
		tags = append(tags, model.Tag{ID: testkit.NewID(), Name: name})
	}
	if _, err := k.setup.SaveTagCategory(k.Context(), k.me(), category, model.TagCategoryDetails{Name: name, ShownOn: use, Active: true, Tags: tags}); err != nil {
		k.Fatal(err)
	}
	return category, tags
}

func details(name string) model.SiteDetails {
	return model.SiteDetails{Name: name, TimeZone: "Europe/London"}
}

func (k *kit) saveSite(id string, d model.SiteDetails) model.SiteRow {
	k.Helper()
	out, err := k.setup.SaveSite(k.Context(), k.me(), id, d)
	if err != nil {
		k.Fatal(err)
	}
	return out
}

// find returns the row of a site as the list has it.
func (k *kit) find(id string, archived bool) model.SiteRow {
	k.Helper()
	list, err := k.setup.Sites(k.Context(), k.me(), setup.SiteFilter{Archived: archived})
	if err != nil {
		k.Fatal(err)
	}
	for _, site := range list.Sites {
		if site.ID == id {
			return site
		}
	}
	k.Fatalf("site %s is not in the list", id)
	return model.SiteRow{}
}

// refused checks that a field is refused with this message.
func (k *kit) refused(err error, field, message string) {
	k.Helper()
	r, ok := errors.AsType[*audits.Refusal](err)
	if !ok {
		k.Errorf("got %v, want %q for %s", err, message, field)
	} else if r.Fields[field] != message {
		k.Errorf("got %q, want %q for %s", r.Fields, message, field)
	}
}

func (k *kit) notFound(what string, err error) {
	k.Helper()
	if !errors.Is(err, audits.ErrNotFound) {
		k.Errorf("%s: got %v, want not found", what, err)
	}
}

func sum(data []byte) string {
	out := sha256.Sum256(data)
	return hex.EncodeToString(out[:])
}
