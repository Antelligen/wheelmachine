package api

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The client reserves nothing (the owner, 2026-11-21: a service is paid by the hour as it runs, and nothing can be
// reserved): it has no call that reserves a deployment, reads or changes a reserved plan or lists renewals, and none of its
// types says a period, a renewal, a share off or whether reserving is open. A deployment's plan, and the plan one is made
// with, are its kind and its size alone, as the API says them. A deployment and the sizes as an API of before might answer
// them - a plan reserved, paid until a day and renewing, a quarter and a year at their discount - are read without any of it.
func TestTheClientReservesNothing(t *testing.T) {
	client := reflect.TypeOf(&Client{})
	for _, name := range []string{"ReserveDeployment", "GetDeploymentPlan", "ChangeDeploymentPlan", "DeployRenewals"} {
		if _, has := client.MethodByName(name); has {
			t.Errorf("the client has %s", name)
		}
	}
	for _, typ := range []reflect.Type{reflect.TypeOf(Deployment{}), reflect.TypeOf(DeploymentCreate{})} {
		f, has := typ.FieldByName("Plan")
		if !has {
			t.Errorf("%s has no Plan: a deployment's plan is its kind and its size", typ.Name())
			continue
		}
		plan := f.Type
		for plan.Kind() == reflect.Pointer {
			plan = plan.Elem()
		}
		var names []string
		for i := range plan.NumField() {
			names = append(names, plan.Field(i).Name)
		}
		if plan.Kind() != reflect.Struct || !slices.Equal(names, []string{"Kind", "Size"}) {
			t.Errorf("%s.Plan is %s %v: want its Kind and its Size alone", typ.Name(), plan, names)
		}
	}
	for typ, fields := range map[reflect.Type][]string{
		reflect.TypeOf(DeployPrice{}): {"Quarter", "Year", "QuarterOffPercent", "YearOffPercent"},
		reflect.TypeOf(SizeList{}):    {"DeployPlans"},
	} {
		for _, f := range fields {
			if _, has := typ.FieldByName(f); has {
				t.Errorf("%s has %s", typ.Name(), f)
			}
		}
	}
	var d Deployment
	if err := json.Unmarshal([]byte(`{"object":"deployment","id":"dep_1","name":"shop","plan":{"kind":"full","size":"2c4g","period":"quarter",`+
		`"instances":1,"renews":true,"paid_until":"2027-02-21T12:00:00Z"}}`), &d); err != nil {
		t.Fatal(err)
	}
	var sizes SizeList
	if err := json.Unmarshal([]byte(`{"object":"list","currency":"USD","data":[],"deploy":[{"size":"2c4g","vcpus":2,"memory_gb":4,"kind":"full",`+
		`"hour":0.03019,"month":22.04,"quarter":59.51,"year":211.58,"quarter_off_percent":10,"year_off_percent":20,"available":true,`+
		`"opens_later":null}],"deploy_plans":{"open":false,"opens_later":"Opens soon"}}`), &sizes); err != nil {
		t.Fatal(err)
	}
	// (a deployment made at a size asks for it by its plan; one at the size its CPUs say sends none)
	var sized DeploymentCreate
	if err := json.Unmarshal([]byte(`{"name":"shop","plan":{"size":"4c8g"}}`), &sized); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		v    any
		plan string
	}{
		{d, `{"kind":"full","size":"2c4g"}`},
		{sized, `{"size":"4c8g"}`},
		{DeploymentCreate{Name: "shop", CPUs: 4}, ""},
		{sizes, ""},
	} {
		b, err := json.Marshal(c.v)
		if err != nil {
			t.Fatal(err)
		}
		var said map[string]json.RawMessage
		if err := json.Unmarshal(b, &said); err != nil {
			t.Fatal(err)
		}
		if plan, has := said["plan"]; string(plan) != c.plan && (has || c.plan != "") {
			t.Errorf("%T says its plan as %s: want %q", c.v, plan, c.plan)
		}
		for _, w := range []string{`"period"`, `"renews"`, `"paid_until"`, `"quarter`, `"year`, `off_percent"`, `"deploy_plans"`} {
			if strings.Contains(string(b), w) {
				t.Errorf("%T says %s: %s", c.v, w, b)
			}
		}
	}
}
