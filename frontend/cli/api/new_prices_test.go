package api

import (
	"encoding/json"
	"reflect"
	"testing"
)

// The price list of 2026-11-20, as the client reads it: GET /v1/sizes names a machine's sizes, Wheelflow's own CI machines' and a
// deployment's by their
// IDs (ultra-2x-4gb, standard-2x-512mb) and kinds (ultra, standard), each with whether it can be made now and why not; each
// has its CPU as a multiple, and a size's memory may be under a GB. Read and said again (wm sizes --json), it is what the API said - a null
// stays a null, a quarter of a GB a quarter.
func TestTheSizesAreReadAndSaidAgainAsTheAPISaysThem(t *testing.T) {
	said := `{"object":"list","currency":"USD","data":[` +
		`{"cpus":2,"memory_gb":4,"size":"ultra-2x-4gb","kind":"ultra","currency":"USD","price_per_hour":0.05,"price_per_hour_usd":0.05,` +
		`"price_per_month":36.5,"price_per_month_usd":36.5,"available":true,"opens_later":null},` +
		`{"cpus":8,"memory_gb":2,"size":"standard-8x-2gb","kind":"standard","currency":"USD","price_per_hour":0.023,"price_per_hour_usd":0.023,` +
		`"price_per_month":16.8,"price_per_month_usd":16.8,"available":false,"opens_later":"Standard opens later."}],` +
		`"ci":[{"cpus":2,"memory_gb":8,"size":"ultra-2x-8gb","kind":"ultra","currency":"USD","price_per_hour":0.1,"price_per_hour_usd":0.1,` +
		`"price_per_month":73,"price_per_month_usd":73,"available":true,"opens_later":null},` +
		`{"cpus":4,"memory_gb":16,"size":"ultra-4x-16gb","kind":"ultra","currency":"USD","price_per_hour":0.2,"price_per_hour_usd":0.2,` +
		`"price_per_month":146,"price_per_month_usd":146,"available":false,"opens_later":"CI's 4 CPUs and 16 GB opens later."}],` +
		`"deploy":[{"size":"standard-1x-256mb","vcpus":1,"memory_gb":0.25,"kind":"standard","hour":0.0029,"month":2.1,"available":false,` +
		`"opens_later":"Standard opens later."},` +
		`{"size":"ultra-2x-4gb","vcpus":2,"memory_gb":4,"kind":"ultra","hour":0.05,"month":36.5,"available":true,"opens_later":null}],` +
		`"deploy_images":{"open":false,"opens_later":"Opens later"},"deploy_github":{"open":false,"opens_later":"Opens later"},` +
		`"deploy_tcp":{"open":false,"opens_later":"Opens later"}}`
	var list SizeList
	if err := json.Unmarshal([]byte(said), &list); err != nil {
		t.Fatalf("the sizes could not be read: %v", err)
	}
	again, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := json.Unmarshal([]byte(said), &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(again, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read and said again:\n%s\nthe API said:\n%s", again, said)
	}
	// and a deployment's plan by the same names
	var d Deployment
	if err := json.Unmarshal([]byte(`{"object":"deployment","id":"dep_1","name":"shop","plan":{"kind":"ultra","size":"ultra-4x-8gb"}}`), &d); err != nil {
		t.Fatal(err)
	}
	if d.Plan == nil || d.Plan.Kind != "ultra" || d.Plan.Size != "ultra-4x-8gb" {
		t.Fatalf("its plan: %+v", d.Plan)
	}
}
