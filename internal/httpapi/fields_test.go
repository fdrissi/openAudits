package httpapi_test

import (
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"audit/internal/model"
	"audit/internal/testkit"
)

func TestExtraFieldFromRulesToTheList(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	field := testkit.NewID()
	path := "/api/setup/fields/" + field
	in := model.ExtraFieldDetails{Name: "shift", Label: "Shift", Type: model.FieldTypeList, Choices: []string{"Early", "Late, or night"}, InList: true, Required: true}
	for range 2 {
		var all model.SetUp
		if r := a.send(owner, "PUT", path, in, &all); r.StatusCode != http.StatusOK || len(all.ExtraFields) != 1 || all.ExtraFields[0].Version != 1 || !reflect.DeepEqual(all.ExtraFields[0].ExtraFieldDetails, in) {
			t.Fatalf("%d %+v", r.StatusCode, all.ExtraFields)
		}
	}
	refused(t, a.send("", "PUT", path, in, nil), http.StatusUnauthorized, "not_signed_in")

	var boot model.Bootstrap
	a.send(owner, "GET", "/api/bootstrap", nil, &boot)
	if len(boot.ExtraFields) != 1 || boot.ExtraFields[0].ID != field || !reflect.DeepEqual(boot.ExtraFields[0].Choices, in.Choices) {
		t.Fatalf("the phone gets %+v", boot.ExtraFields)
	}

	mine := a.started(owner)
	d := mine.details
	d.Rev = 2
	d.Fields = []model.FieldValue{{ID: field, Version: 1, Value: "Late"}}
	var saved model.AuditSaved
	if r := a.send(owner, "PUT", "/api/audits/"+mine.id, d, &saved); r.StatusCode != http.StatusOK || len(saved.Fields) != 1 || saved.Fields[0].Value != "" || saved.Fields[0].Refused == "" {
		t.Fatalf("%d %+v", r.StatusCode, saved.Fields)
	}
	d.Rev, d.Fields[0].Value, saved = 3, "Late, or night", model.AuditSaved{}
	if r := a.send(owner, "PUT", "/api/audits/"+mine.id, d, &saved); r.StatusCode != http.StatusOK || saved.Fields[0].Value != "Late, or night" || saved.Fields[0].Refused != "" {
		t.Fatalf("%d %+v", r.StatusCode, saved.Fields)
	}
	for says, want := range map[string]int{"Late, or night": 1, "Early": 0} {
		var list model.AuditList
		if a.send(owner, "GET", "/api/audits?f."+field+"="+url.QueryEscape(says), nil, &list); list.All != want {
			t.Errorf("%d with %q", list.All, says)
		}
	}
	for _, query := range []string{"f.=x", "f.x=Early", "f." + field + "=" + strings.Repeat("a", 201)} {
		refused(t, a.do(call{method: "GET", path: "/api/audits?" + query, cookie: owner}), http.StatusBadRequest, "bad_request")
	}

	for range 2 {
		if r := a.send(owner, "PUT", path+"/archived", model.Archive{Archived: true}, &model.SetUp{}); r.StatusCode != http.StatusOK {
			t.Fatal(r.StatusCode)
		}
	}
	if a.send(owner, "GET", "/api/bootstrap", nil, &boot); len(boot.ExtraFields) != 0 {
		t.Errorf("an archived one is still asked: %+v", boot.ExtraFields)
	}
}
