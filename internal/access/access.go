// Package access decides what a person may do, and with which sites and checklists. Nothing else does.
package access

import (
	"slices"

	"audit/internal/model"
)

// Access is what a person may do and where, worked out from what they have.
type Access struct {
	may   []model.May
	owner bool
	// Without a rule in places every site and checklist is covered. sites and checklists narrow that, unless they are empty.
	places            []model.AccessRule
	sites, checklists []string
}

// partOf says which part of the app a permission belongs to. Approving belongs to none.
var partOf = map[model.May]model.Part{
	model.MayDoAudits: model.PartApp, model.MayRemoveAudits: model.PartApp,
	model.MaySetUp: model.PartWeb, model.MayManagePeople: model.PartWeb,
	model.MaySeeResults: model.PartResults, model.MaySeeAllActions: model.PartResults,
}

// withPart are the permissions that a rule about parts gives. The other ones have to be named.
var withPart = []model.May{model.MayDoAudits, model.MaySetUp, model.MaySeeResults, model.MaySeeAllActions}

// Of works out what a person may do. It is the same function as accessOf in web/src/access.ts, with the cases in
// testdata/access.
func Of(has model.Access) Access {
	if has.Owner {
		return Access{may: model.Permissions, owner: true}
	}
	a := Access{sites: has.SiteIDs, checklists: has.ChecklistIDs}
	for _, one := range model.Permissions {
		part := partOf[one]
		if part != "" && !slices.Contains(has.Parts, part) || one == model.MayRemoveAudits && has.KeepsAudits {
			continue
		}
		if slices.ContainsFunc(has.Rules, func(r model.AccessRule) bool {
			return slices.Contains(r.Permissions, one) || slices.Contains(r.Parts, part) && slices.Contains(withPart, one)
		}) {
			a.may = append(a.may, one)
		}
	}
	for _, r := range has.Rules {
		if r.Kind == model.RuleKindPlaces {
			a.places = append(a.places, r)
		}
	}
	return a
}

// Thing is something that a permission is about. A field that is empty does not matter, apart from Department: a site
// has one or none.
type Thing struct {
	Site, Department, Checklist string
}

// another stands for a site, department or checklist that nobody picked.
const another = "another"

func (a Access) IsOwner() bool { return a.owner }

func (a Access) May(what model.May) bool {
	switch what {
	case model.MayEverywhere:
		return a.Covers(Thing{another, another, another})
	case model.MayAddSites:
		return a.Covers(Thing{Site: another})
	case model.MayAddChecklists:
		return a.Covers(Thing{Checklist: another})
	}
	return slices.Contains(a.may, what)
}

// List is everything that is true for May, for the client.
func (a Access) List() []model.May {
	all := slices.Concat(model.Permissions, []model.May{model.MayEverywhere, model.MayAddSites, model.MayAddChecklists})
	return slices.DeleteFunc(all, func(one model.May) bool { return !a.May(one) })
}

func (a Access) Can(what model.May, with Thing) bool { return a.May(what) && a.Covers(with) }

// Covers says whether a site, a checklist, or the two together are covered.
func (a Access) Covers(t Thing) bool {
	if t.Site != "" && len(a.sites) > 0 && !slices.Contains(a.sites, t.Site) || t.Checklist != "" && len(a.checklists) > 0 && !slices.Contains(a.checklists, t.Checklist) {
		return false
	}
	return len(a.places) == 0 || slices.ContainsFunc(a.places, func(r model.AccessRule) bool {
		return (t.Site == "" || len(r.DepartmentIDs)+len(r.SiteIDs) == 0 || slices.Contains(r.DepartmentIDs, t.Department) || slices.Contains(r.SiteIDs, t.Site)) &&
			(t.Checklist == "" || len(r.ChecklistIDs) == 0 || slices.Contains(r.ChecklistIDs, t.Checklist))
	})
}

// SeesAllOf says whether somebody may see every report of a site or of a checklist, also of what is new.
func (a Access) SeesAllOf(t Thing) bool {
	if t.Site == "" {
		t.Site, t.Department = another, another
	}
	if t.Checklist == "" {
		t.Checklist = another
	}
	return a.Can(model.MaySeeResults, t)
}

// CoversDepartment says whether every site of a department is covered, also one that is new in it.
func (a Access) CoversDepartment(id string) bool {
	return a.Covers(Thing{Site: another, Department: id})
}

// Sites are the ones that are picked by themselves, for Within to know their departments.
func (a Access) Sites() []string {
	all := slices.Clone(a.sites)
	for _, r := range a.places {
		all = append(all, r.SiteIDs...)
	}
	return all
}

// Within says whether everything that a person may do is also there for somebody else. departments has the department of
// every site that one of the two names. What neither of them names is the same for both, so one of each kind will do.
// Covers is also asked about a site or a checklist alone, and that can be true where no two together are covered.
func (a Access) Within(b Access, departments map[string]string) bool {
	if b.owner {
		return true
	}
	if a.owner || slices.ContainsFunc(a.may, func(one model.May) bool { return !slices.Contains(b.may, one) }) {
		return false
	}
	if len(a.may) == 0 { // the places of somebody who may do nothing give nothing
		return true
	}
	places, checklists := []Thing{{}, {Site: another, Department: another}}, []string{"", another}
	for _, one := range []Access{a, b} {
		for _, id := range one.Sites() {
			places = append(places, Thing{Site: id, Department: departments[id]})
		}
		checklists = append(checklists, one.checklists...)
		for _, r := range one.places {
			checklists = append(checklists, r.ChecklistIDs...)
			for _, id := range r.DepartmentIDs {
				places = append(places, Thing{Site: another, Department: id})
			}
		}
	}
	for _, t := range places {
		for _, t.Checklist = range checklists {
			if a.Covers(t) && !b.Covers(t) {
				return false
			}
		}
	}
	return true
}
