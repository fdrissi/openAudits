package access_test

import (
	"database/sql"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

type cases struct {
	Sites      map[string]string
	Checklists []string
	Cases      []struct {
		Name   string
		Access model.Access
	}
}

func read(t *testing.T) (all cases) {
	t.Helper()
	file, err := os.ReadFile("../../testdata/access/cases.json")
	if err == nil {
		err = json.Unmarshal(file, &all)
	}
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// What the database says about a person is what the function says, for each of the shared cases.
func TestTheDatabaseAgrees(t *testing.T) {
	ctx, database, all := t.Context(), testkit.Database(t), read(t)
	run := func(query string, args ...any) {
		t.Helper()
		if _, err := database.Write.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(query, err)
		}
	}
	at := db.Time(testkit.Start)
	run(`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('one', 'One', ?1, ?1)`, at)
	for _, id := range []string{"cafes", "bakeries", "kiosks"} {
		run(`INSERT INTO departments (id, company_id, name, name_key, created_at, updated_at) VALUES (?1, 'one', ?1, ?1, ?2, ?2)`, id, at)
	}
	for id, department := range all.Sites {
		run(`INSERT INTO sites (id, company_id, name, name_key, department_id, time_zone, created_at, updated_at) VALUES (?1, 'one', ?1, ?1, nullif(?2, ''), 'UTC', ?3, ?3)`, id, department, at)
	}
	for _, id := range all.Checklists {
		run(`INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) VALUES (?1, 'one', ?1, ?1, ?2, ?2)`, id, at)
	}
	for _, c := range all.Cases {
		t.Run(c.Name, func(t *testing.T) {
			has, user, role := c.Access, testkit.NewID(), testkit.NewID()
			uses := func(part model.Part) bool { return slices.Contains(has.Parts, part) }
			run(`INSERT INTO roles (id, company_id, name, name_key, type, created_at, updated_at) VALUES (?1, 'one', ?1, ?1, 'auditor', ?2, ?2)`, role, at)
			run(`UPDATE users SET is_owner = 0`)
			run(`INSERT INTO users (id, company_id, email, first_name, time_zone, is_owner, role_id, uses_app, uses_web, uses_results, keeps_audits, created_at, updated_at)
				VALUES (?1, 'one', ?1, ?1, 'UTC', ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?8)`, user, has.Owner, role, uses(model.PartApp), uses(model.PartWeb), uses(model.PartResults), has.KeepsAudits, at)
			for _, id := range has.SiteIDs {
				run(`INSERT INTO user_places (user_id, site_id) VALUES (?, ?)`, user, id)
			}
			for _, id := range has.ChecklistIDs {
				run(`INSERT INTO user_places (user_id, checklist_id) VALUES (?, ?)`, user, id)
			}
			for _, r := range has.Rules {
				id, gives := testkit.NewID(), any(r.Permissions)
				if r.Kind == model.RuleKindParts {
					gives = r.Parts
				}
				text, _ := json.Marshal(gives)
				run(`INSERT INTO access_rules (id, company_id, name, name_key, kind, gives, created_at, updated_at) VALUES (?1, 'one', ?1, ?1, ?2, ?3, ?4, ?4)`, id, r.Kind, string(text), at)
				run(`INSERT INTO role_access_rules (role_id, rule_id) VALUES (?, ?)`, role, id)
				for column, ids := range map[string][]string{"department_id": r.DepartmentIDs, "site_id": r.SiteIDs, "checklist_id": r.ChecklistIDs} {
					for _, one := range ids {
						run(`INSERT INTO access_rule_places (rule_id, `+column+`) VALUES (?, ?)`, id, one)
					}
				}
			}
			want := access.Of(has)
			who, err := access.Now(ctx, database.Read, access.Person{CompanyID: "one", ID: user})
			if err != nil || !slices.Equal(who.List(), want.List()) {
				t.Fatalf("%v, %v, want %v", who.List(), err, want.List())
			}
			for _, one := range model.Permissions {
				var may bool
				if err := database.Read.QueryRowContext(ctx, `SELECT `+access.Has(one, "u")+` FROM users u WHERE id = ?`, user).Scan(&may); err != nil || may != want.May(one) {
					t.Errorf("%s: %v, %v", one, may, err)
				}
			}
			for _, id := range []string{"cafes", "bakeries", "kiosks"} {
				condition, args := who.CoveredDepartment(`id`)
				var covered bool
				if err := database.Read.QueryRowContext(ctx, `SELECT `+condition+` FROM (SELECT ? AS id)`, append(args, id)...).Scan(&covered); err != nil || covered != want.CoversDepartment(id) {
					t.Errorf("the department %s: %v, %v", id, covered, err)
				}
			}
			for site, department := range all.Sites {
				for _, checklist := range all.Checklists {
					for _, with := range []access.Thing{{Site: site, Department: department, Checklist: checklist}, {Site: site, Department: department}, {Checklist: checklist}} {
						if who.Covers(with) != want.Covers(with) {
							t.Errorf("%v: read as %v", with, who.Covers(with))
						}
						siteColumn, checklistColumn := "s", "c"
						if with.Site == "" {
							siteColumn = ""
						}
						if with.Checklist == "" {
							checklistColumn = ""
						}
						agrees := func(want bool) func(string, []any) {
							return func(condition string, args []any) {
								t.Helper()
								var covered bool
								if err := database.Read.QueryRowContext(ctx, `SELECT `+condition+` FROM (SELECT ? AS s, ? AS c)`, append(args, site, checklist)...).Scan(&covered); err != nil || covered != want {
									t.Errorf("%v: %v, %v in %s", with, covered, err, condition)
								}
							}
						}
						agrees(want.Can(model.MayDoAudits, with))(who.Filter(model.MayDoAudits, siteColumn, checklistColumn))
						agrees(want.Can(model.MayDoAudits, with) || want.Can(model.MaySetUp, with) || want.Can(model.MaySeeResults, with))(who.Worked(siteColumn, checklistColumn))
					}
				}
			}
		})
	}
}

func TestWithin(t *testing.T) {
	departments := map[string]string{"bridge": "cafes", "harbour": "cafes", "mill": "bakeries", "stall": ""}
	does := func(may ...model.May) model.AccessRule {
		return model.AccessRule{Kind: model.RuleKindPermissions, Permissions: may}
	}
	in := func(departments, sites, checklists []string) model.AccessRule {
		return model.AccessRule{Kind: model.RuleKindPlaces, DepartmentIDs: departments, SiteIDs: sites, ChecklistIDs: checklists}
	}
	has := func(rules ...model.AccessRule) model.Access {
		return model.Access{Parts: []model.Part{model.PartApp, model.PartWeb, model.PartResults}, Rules: rules}
	}
	picked := func(a model.Access, sites, checklists []string) model.Access {
		a.SiteIDs, a.ChecklistIDs = sites, checklists
		return a
	}
	both, audits := does(model.MayDoAudits, model.MaySetUp), does(model.MayDoAudits)
	cafes, sites := in([]string{"cafes"}, nil, nil), in(nil, []string{"bridge", "harbour"}, nil)
	// They cover no site together with a checklist, but the mill alone, or food alone.
	onlyMill := picked(has(audits, in(nil, []string{"mill"}, []string{"food"})), nil, []string{"safety"})
	onlyFood := picked(has(audits, in(nil, []string{"bridge"}, []string{"food"})), []string{"mill"}, nil)
	for _, c := range []struct {
		name string
		a, b model.Access
		want bool
	}{
		{"the same", has(both), has(both), true},
		{"less to do", has(audits), has(both), true},
		{"more to do", has(both), has(audits), false},
		{"the owner in anybody", model.Access{Owner: true}, has(does(model.Permissions...)), false},
		{"anybody in the owner", has(does(model.Permissions...)), model.Access{Owner: true}, true},
		{"a department in everything", has(audits, cafes), has(audits), true},
		{"everything in a department", has(audits), has(audits, cafes), false},
		{"a site in its department", has(audits, in(nil, []string{"bridge"}, nil)), has(audits, cafes), true},
		{"a site in another department", has(audits, in(nil, []string{"mill"}, nil)), has(audits, cafes), false},
		{"a site without a department", has(audits, in(nil, []string{"stall"}, nil)), has(audits, cafes), false},
		{"a department in all of its sites of now, since a new one would be more", has(audits, cafes), has(audits, sites), false},
		{"one checklist of a department", has(audits, in([]string{"cafes"}, nil, []string{"food"})), has(audits, cafes), true},
		{"every checklist of a department", has(audits, cafes), has(audits, in([]string{"cafes"}, nil, []string{"food"})), false},
		{"two rules in two rules", has(audits, in([]string{"cafes"}, nil, []string{"food"}), in([]string{"bakeries"}, nil, []string{"safety"})),
			has(audits, in([]string{"cafes"}, nil, []string{"food"}), in([]string{"bakeries"}, nil, []string{"safety"})), true},
		{"two rules mixed up", has(audits, in([]string{"cafes"}, nil, []string{"safety"})),
			has(audits, in([]string{"cafes"}, nil, []string{"food"}), in([]string{"bakeries"}, nil, []string{"safety"})), false},
		{"picked sites in the same ones", picked(has(audits), []string{"bridge"}, nil), picked(has(audits), []string{"bridge", "mill"}, nil), true},
		{"more picked sites", picked(has(audits), []string{"bridge", "mill"}, nil), picked(has(audits), []string{"bridge"}, nil), false},
		{"nothing picked, in picked sites", has(audits), picked(has(audits), []string{"bridge"}, nil), false},
		{"nothing picked, in a picked checklist", has(audits), picked(has(audits), nil, []string{"food"}), false},
		{"a site alone, in another department", onlyMill, has(audits, cafes), false},
		{"a site alone, in its department", onlyMill, has(audits, in([]string{"bakeries"}, nil, nil)), true},
		{"a site alone, in that site with another checklist", onlyMill, has(audits, in(nil, []string{"mill"}, []string{"fire"})), true},
		{"a site alone, in the same", onlyMill, onlyMill, true},
		{"a checklist alone, in another one", onlyFood, has(audits, in(nil, nil, []string{"safety"})), false},
		{"a checklist alone, in that one", onlyFood, has(audits, in(nil, nil, []string{"food"})), true},
		{"a checklist alone, in that one at another site", onlyFood, has(audits, in(nil, []string{"stall"}, []string{"food"})), true},
		{"a checklist alone, in the same", onlyFood, onlyFood, true},
	} {
		if got := access.Of(c.a).Within(access.Of(c.b), departments); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestSeesAllOf(t *testing.T) {
	reads := func(places ...model.AccessRule) access.Access {
		return access.OfRole(append(places, model.AccessRule{Kind: model.RuleKindPermissions, Permissions: []model.May{model.MaySeeResults}}))
	}
	in := func(departments, sites, checklists []string) model.AccessRule {
		return model.AccessRule{Kind: model.RuleKindPlaces, DepartmentIDs: departments, SiteIDs: sites, ChecklistIDs: checklists}
	}
	bridge, food := access.Thing{Site: "bridge", Department: "cafes"}, access.Thing{Checklist: "food"}
	for _, c := range []struct {
		name             string
		has              access.Access
		ofBridge, ofFood bool
	}{
		{"everything", reads(), true, true},
		{"the department", reads(in([]string{"cafes"}, nil, nil)), true, false},
		{"the site with one checklist", reads(in(nil, []string{"bridge"}, []string{"food"})), false, false},
		{"the checklist", reads(in(nil, nil, []string{"food"})), false, true},
		{"nothing to see", access.OfRole(nil), false, false},
	} {
		if site, checklist := c.has.SeesAllOf(bridge), c.has.SeesAllOf(food); site != c.ofBridge || checklist != c.ofFood {
			t.Errorf("%s: %v of the site and %v of the checklist", c.name, site, checklist)
		}
	}
}

// What somebody had is kept once for each change, for 30 days, and not when nothing changed.
func TestChange(t *testing.T) {
	ctx, database := t.Context(), testkit.Sample(t)
	var tom string
	if err := database.Read.QueryRowContext(ctx, `SELECT id FROM users WHERE first_name = 'Tom'`).Scan(&tom); err != nil {
		t.Fatal(err)
	}
	change := func(at time.Time, query string) (changed []access.Changed) {
		t.Helper()
		if err := database.Tx(ctx, func(tx *sql.Tx) (err error) {
			changed, err = access.Change(ctx, tx, at, `u.id = ?`, []any{tom}, func() error {
				_, err := tx.ExecContext(ctx, query, tom)
				return err
			})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return changed
	}
	kept := func(want int) {
		t.Helper()
		var n int
		if err := database.Read.QueryRowContext(ctx, `SELECT count(*) FROM access_before WHERE user_id = ?`, tom).Scan(&n); err != nil || n != want {
			t.Errorf("%d are kept, want %d (%v)", n, want, err)
		}
	}
	kept(0)
	change(testkit.Start, `UPDATE users SET first_name = 'Thomas' WHERE id = ?`)
	kept(0)
	got := change(testkit.Start, `UPDATE users SET uses_app = 0 WHERE id = ?`)
	if len(got) != 1 || got[0].ID != tom || !got[0].Before.May(model.MayDoAudits) || got[0].After.May(model.MayDoAudits) {
		t.Errorf("%+v", got)
	}
	kept(1)
	change(testkit.Start.AddDate(0, 0, 29), `UPDATE users SET uses_app = 1 WHERE id = ?`)
	kept(2)
	change(testkit.Start.AddDate(0, 0, 31), `UPDATE users SET job_title = 'Baker' WHERE id = ?`)
	kept(1)
}

// Work that was started before somebody lost their access is taken for 30 days.
func TestThen(t *testing.T) {
	ctx, database := t.Context(), testkit.Sample(t)
	var user, company, site, checklist string
	if err := database.Read.QueryRowContext(ctx, `SELECT u.id, u.company_id, s.id, c.id FROM users u JOIN sites s JOIN checklists c ON c.current_version_id IS NOT NULL WHERE NOT u.is_owner AND s.code = 'HS' LIMIT 1`).
		Scan(&user, &company, &site, &checklist); err != nil {
		t.Fatal(err)
	}
	run := func(query string, args ...any) {
		t.Helper()
		if _, err := database.Write.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	const all, none = `{"parts":["app"],"rules":[{"kind":"parts","parts":["app"]}]}`, `{"parts":[],"rules":[]}`
	run(`DELETE FROM access_before`)
	day := func(n int) time.Time { return testkit.Start.AddDate(0, 0, n) }
	run(`INSERT INTO access_before (user_id, access, ended_at) VALUES (?1, ?2, ?3), (?1, ?4, ?5)`, user, none, db.Time(day(5)), all, db.Time(day(10)))
	run(`UPDATE users SET role_id = NULL WHERE id = ?`, user)
	who, err := access.Now(ctx, database.Read, access.Person{CompanyID: company, ID: user})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name          string
		started, sent int
		want          bool
	}{
		{"while there was nothing yet", 4, 11, false},
		{"after it was given", 6, 11, true},
		{"at the last day that it is taken", 6, 40, true},
		{"too late", 6, 41, false},
		{"after it ended", 10, 11, false},
	} {
		before, was, err := access.Then(ctx, database.Read, who, access.Thing{Site: site, Checklist: checklist}, db.Time(day(c.started)), day(c.sent))
		if got := before.Can(model.MayDoAudits, was); err != nil || got != c.want {
			t.Errorf("%s: %v, %v", c.name, got, err)
		}
	}
}
