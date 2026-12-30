package approvals

import (
	"slices"
	"testing"

	"audit/internal/access"
	"audit/internal/model"
)

func rule(id, at string, departments, sites, checklists []string) Rule {
	return Rule{ID: id, CreatedAt: at, ApprovalRule: model.ApprovalRule{DepartmentIDs: departments, SiteIDs: sites, ChecklistIDs: checklists}}
}

func TestWins(t *testing.T) {
	bridge := access.Thing{Site: "bridge", Department: "cafes", Checklist: "food"}
	of := func(ids ...string) []string { return ids }
	everything := rule("everything", "1", nil, nil, nil)
	department := rule("department", "1", of("cafes"), nil, nil)
	site := rule("site", "1", nil, of("mill", "bridge"), nil)
	checklist := rule("checklist", "1", nil, nil, of("food", "safety"))
	departmentAndSite := rule("department and site", "1", of("cafes"), of("bridge"), nil)
	departmentAndList := rule("department and checklist", "1", of("cafes"), nil, of("food"))
	siteAndList := rule("site and checklist", "1", nil, of("bridge"), of("food"))
	all := rule("all three", "1", of("cafes"), of("bridge"), of("food"))
	for _, c := range []struct {
		name  string
		about access.Thing
		rules []Rule
		want  string
	}{
		{"no rule", bridge, nil, ""},
		{"a rule for everything", bridge, []Rule{everything}, "everything"},
		{"another checklist", bridge, []Rule{rule("x", "1", nil, nil, of("safety"))}, ""},
		{"another site", bridge, []Rule{rule("x", "1", nil, of("mill"), nil)}, ""},
		{"another department", bridge, []Rule{rule("x", "1", of("bakeries"), nil, nil)}, ""},
		{"the site fits and the checklist does not", bridge, []Rule{rule("x", "1", nil, of("bridge"), of("safety"))}, ""},
		{"a site of a department that the rule does not name, named by itself", bridge, []Rule{rule("x", "1", of("bakeries"), of("bridge"), nil)}, "x"},
		{"a site without a department", access.Thing{Site: "stall", Checklist: "food"}, []Rule{department, rule("empty", "2", of(""), nil, nil), everything}, "everything"},
		{"department before everything", bridge, []Rule{rule("newer", "9", nil, nil, nil), department}, "department"},
		{"site before department", bridge, []Rule{rule("newer", "9", of("cafes"), nil, nil), site}, "site"},
		{"checklist before site", bridge, []Rule{rule("newer", "9", nil, of("bridge"), nil), checklist}, "checklist"},
		{"two before one, whatever they are", bridge, []Rule{checklist, departmentAndSite}, "department and site"},
		{"department and checklist before department and site", bridge, []Rule{departmentAndSite, departmentAndList}, "department and checklist"},
		{"site and checklist before department and checklist", bridge, []Rule{siteAndList, departmentAndList}, "site and checklist"},
		{"three before two", bridge, []Rule{siteAndList, all, departmentAndList}, "all three"},
		{"only what it names for this audit counts", bridge, []Rule{rule("the site only", "1", of("bakeries"), of("bridge"), nil), departmentAndList}, "department and checklist"},
		{"the newest of two that are equal", bridge, []Rule{rule("old", "1", nil, nil, of("food")), rule("new", "2", nil, nil, of("food", "safety")), rule("middle", "15", nil, nil, of("food"))}, "new"},
		{"made at the same moment", bridge, []Rule{rule("b", "1", nil, nil, nil), rule("a", "1", nil, nil, nil)}, "b"},
	} {
		for range 2 { // the order they come in does not matter
			got, found := Wins(c.rules, c.about)
			if got.ID != c.want || found != (c.want != "") {
				t.Errorf("%s: %q, want %q", c.name, got.ID, c.want)
			}
			for i, j := 0, len(c.rules)-1; i < j; i, j = i+1, j-1 {
				c.rules[i], c.rules[j] = c.rules[j], c.rules[i]
			}
		}
	}
}

func TestBefore(t *testing.T) {
	of := func(ids ...string) []string { return ids }
	var sites []access.Thing
	for i, id := range of("bridge", "mill", "quay", "stall", "park") {
		sites = append(sites, access.Thing{Site: id, Department: of("cafes", "cafes", "bakeries", "", "")[i]})
	}
	lists := of("food", "safety", "fire")
	mine := func(departments, sites, checklists []string) Rule {
		return rule("mine", "5", departments, sites, checklists)
	}
	for _, c := range []struct {
		name   string
		rules  []Rule
		others []string
		counts bool
	}{
		{"alone", []Rule{mine(nil, nil, nil)}, nil, true},
		{"the other one is less exact", []Rule{rule("everything", "9", nil, nil, nil), mine(nil, of("mill"), nil)}, nil, true},
		{"the other one is for something else", []Rule{rule("quay", "9", nil, of("quay"), nil), mine(nil, of("mill"), nil)}, nil, true},
		{"the other one is more exact at one site", []Rule{rule("mill", "1", nil, of("mill"), nil), mine(nil, nil, nil)}, of("mill"), true},
		{"the other one is newer and for the same", []Rule{rule("newer", "9", nil, nil, of("food")), mine(nil, nil, of("food"))}, of("newer"), false},
		{"the other one is older and for the same", []Rule{rule("older", "1", nil, nil, of("food")), mine(nil, nil, of("food"))}, nil, true},
		{"newer, for one of two checklists", []Rule{rule("newer", "9", nil, nil, of("food")), mine(nil, nil, of("food", "fire"))}, of("newer"), true},
		{"two others share all that is mine", []Rule{rule("a", "9", nil, of("bridge"), nil), rule("b", "9", nil, of("mill"), nil), mine(of("cafes"), nil, nil)}, of("a", "b"), false},
		{"one site of the department is left", []Rule{rule("a", "9", nil, of("bridge"), nil), mine(of("cafes"), nil, nil)}, of("a"), true},
		{"one that loses to a third is not named", []Rule{rule("newer", "9", nil, nil, nil), rule("food", "1", nil, nil, of("food")), mine(nil, nil, nil)}, of("food", "newer"), false},
		{"a department without sites", []Rule{rule("everything", "9", nil, nil, nil), mine(of("empty"), nil, nil)}, nil, true},
	} {
		others, counts := Before(c.rules, "mine", sites, lists)
		slices.Sort(others)
		if !slices.Equal(others, c.others) || counts != c.counts {
			t.Errorf("%s: %q and %v, want %q and %v", c.name, others, counts, c.others, c.counts)
		}
	}
}

func TestAsked(t *testing.T) {
	who := func(id string, has model.Access) Person {
		return Person{Person: access.Person{ID: id, Access: access.Of(has)}}
	}
	may := func(sites ...string) model.Access {
		return model.Access{SiteIDs: sites, Rules: []model.AccessRule{{Kind: model.RuleKindPermissions, Permissions: []model.May{model.MayApproveAudits}}}}
	}
	owner, tom, priya, mill := who("owner", model.Access{Owner: true}), who("tom", may()), who("priya", may()), who("mill", may("mill"))
	nothing := who("nothing", model.Access{})
	of := func(ids ...string) []string { return ids }
	for _, c := range []struct {
		name       string
		people     []Person
		first, not []string
		want       string
	}{
		{"the approver", []Person{owner, priya, tom}, of("tom", "priya"), of("joel"), "tom"},
		{"the stand-in, when the approver did it", []Person{owner, priya, tom}, of("tom", "priya"), of("tom"), "priya"},
		{"the owner, when there is no stand-in", []Person{owner, priya, tom}, of("tom", ""), of("tom"), "owner"},
		{"the owner, when both did it", []Person{owner, priya, tom}, of("tom", "priya"), of("tom", "priya"), "owner"},
		{"the stand-in, when the approver is disabled", []Person{owner, priya}, of("tom", "priya"), nil, "priya"},
		{"the stand-in, when the approver may not approve there", []Person{owner, mill, priya}, of("mill", "priya"), nil, "priya"},
		{"the stand-in, when the approver may not approve any more", []Person{owner, nothing, priya}, of("nothing", "priya"), nil, "priya"},
		{"somebody else, when the owner did it and is the approver", []Person{owner, mill, tom}, of("owner"), of("owner"), "tom"},
		{"nobody, when the owner is alone", []Person{owner}, of("owner"), of("owner"), ""},
		{"nobody at all", nil, of("tom"), nil, ""},
	} {
		got := ""
		if p := Asked(c.people, model.MayApproveAudits, access.Thing{Site: "bridge", Checklist: "food"}, c.first, c.not); p != nil {
			got = p.ID
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
