package main

import (
	"encoding/json"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm sizes says the price list of 2026-11-20: a machine's sizes, then those of Wheelflow's own CI machines, then a deployment's,
// each by its ID, with its kind - Standard or Ultra - its CPU as a multiple, its memory, in MB under a GB, an hour of it to four
// places and a month, and whether it can be made now - or, in the API's own words, why it opens later. -q prints the machine
// sizes' IDs, and --json what the API said, a Standard size's CPU 1 and 256 MB a quarter of a GB.
func TestWmSizesSayTheNewPriceList(t *testing.T) {
	h := newHarness(t)
	r := h.wm("", "sizes").must(t, 0)
	var tables [][]string
	for _, l := range lines(r.stdout) {
		row := strings.Join(strings.Fields(l), " ")
		switch {
		case row == "":
		case strings.HasPrefix(row, "SIZE ") || strings.HasPrefix(row, "DEPLOY ") || strings.HasPrefix(row, "CI "):
			tables = append(tables, []string{row})
		case len(tables) > 0:
			tables[len(tables)-1] = append(tables[len(tables)-1], row)
		}
	}
	want := [][]string{{
		"SIZE KIND CPU MEMORY HOUR MONTH AVAILABLE",
		"ultra-1x-2gb Ultra 1X 2 GB $0.0250/h $18.25 Ultra CPU 1X · 2 GB opens later.",
		"ultra-2x-4gb Ultra 2X 4 GB $0.0500/h $36.50 yes",
		"ultra-4x-8gb Ultra 4X 8 GB $0.1000/h $73.00 yes",
		"ultra-8x-16gb Ultra 8X 16 GB $0.2000/h $146.00 yes",
		"standard-8x-2gb Standard 8X 2 GB $0.0230/h $16.80 Standard opens later.",
		"standard-8x-4gb Standard 8X 4 GB $0.0395/h $28.80 Standard opens later.",
	}, {
		"CI KIND CPU MEMORY HOUR MONTH AVAILABLE",
		"ultra-2x-8gb Ultra 2X 8 GB $0.1000/h $73.00 yes",
		"ultra-4x-16gb Ultra 4X 16 GB $0.2000/h $146.00 CI's 4 CPUs and 16 GB opens later.",
		"ultra-8x-32gb Ultra 8X 32 GB $0.4000/h $292.00 CI's 8 CPUs and 32 GB opens later.",
	}, {
		"DEPLOY KIND CPU MEMORY HOUR MONTH AVAILABLE",
		"standard-1x-256mb Standard 1X 256 MB $0.0029/h $2.10 Opens later",
		"standard-2x-512mb Standard 2X 512 MB $0.0058/h $4.20 yes",
		"standard-4x-1gb Standard 4X 1 GB $0.0115/h $8.40 yes",
		"standard-6x-1.5gb Standard 6X 1.5 GB $0.0173/h $12.60 yes",
		"standard-8x-2gb Standard 8X 2 GB $0.0230/h $16.80 yes",
		"ultra-1x-2gb Ultra 1X 2 GB $0.0250/h $18.25 yes",
		"ultra-2x-4gb Ultra 2X 4 GB $0.0500/h $36.50 yes",
		"ultra-4x-8gb Ultra 4X 8 GB $0.1000/h $73.00 yes",
		"ultra-6x-12gb Ultra 6X 12 GB $0.1500/h $109.50 yes",
		"ultra-8x-16gb Ultra 8X 16 GB $0.2000/h $146.00 yes",
	}}
	if len(tables) != len(want) {
		t.Fatalf("wm sizes prints %d tables, not a machine's sizes, CI's and a deployment's:\n%s", len(tables), r.stdout)
	}
	for i := range want {
		if strings.Join(tables[i], "\n") != strings.Join(want[i], "\n") {
			t.Errorf("wm sizes, table %d:\n%s\nwant:\n%s", i+1, strings.Join(tables[i], "\n"), strings.Join(want[i], "\n"))
		}
	}
	for _, before := range []string{"Full", "Shared", "Lite", "vCPU", "cores", "capped", "2c8g", " 2c4g", "$22.04", "$0.0302"} {
		if strings.Contains(r.stdout, before) {
			t.Errorf("wm sizes says %q, of the list before:\n%s", before, r.stdout)
		}
	}
	if q := h.wm("", "sizes", "-q").must(t, 0); q.stdout != "ultra-1x-2gb\nultra-2x-4gb\nultra-4x-8gb\nultra-8x-16gb\nstandard-8x-2gb\nstandard-8x-4gb\n" {
		t.Errorf("wm sizes -q:\n%s", q.stdout)
	}
	var said struct {
		Data   []map[string]any `json:"data"`
		Deploy []map[string]any `json:"deploy"`
		CI     []map[string]any `json:"ci"`
	}
	j := h.wm("", "sizes", "--json").must(t, 0)
	if err := json.Unmarshal([]byte(j.stdout), &said); err != nil || len(said.Data) != 6 || len(said.Deploy) != 10 || len(said.CI) != 3 {
		t.Fatalf("wm sizes --json: %v\n%s", err, j.stdout)
	}
	standard, ultra, small := said.Data[4], said.Data[1], said.Deploy[0]
	if standard["cpus"] != 8.0 || standard["kind"] != "standard" || standard["available"] != false || standard["opens_later"] != "Standard opens later." {
		t.Errorf("a Standard machine size, as JSON: %v", standard)
	}
	if opens, has := ultra["opens_later"]; !has || opens != nil || ultra["cpus"] != 2.0 || ultra["size"] != "ultra-2x-4gb" || ultra["available"] != true {
		t.Errorf("an Ultra machine size, as JSON: %v", ultra)
	}
	if small["vcpus"] != 1.0 || small["memory_gb"] != 0.25 || small["size"] != "standard-1x-256mb" || small["available"] != false ||
		small["opens_later"] != "Opens later" {
		t.Errorf("a Standard deployment size, as JSON: %v", small)
	}
	// its help names the sizes as they are named now
	if help := h.wm("", "sizes", "-h"); !strings.Contains(help.stdout+help.stderr, "ultra-2x-4gb") || strings.Contains(help.stdout+help.stderr, "kind and size") {
		t.Errorf("wm sizes -h:\n%s%s", help.stdout, help.stderr)
	}
}

// A deployment wm made says its plan by the new names: its kind ultra, its size as ultra-4x-8gb - and one of no size its kind
// standard, its size standard-2x-512mb.
func TestADeploymentSaysItsPlanByTheNewNames(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--cpus", "4").must(t, 0)
	r := h.wm("", "deployments", "get", "shop", "--json").must(t, 0)
	if plan := planSaid(t, r.stdout); plan != `{"kind":"ultra","size":"ultra-4x-8gb"}` {
		t.Errorf("wm deployments get --json says its plan as %s:\n%s", plan, r.stdout)
	}
	h.wm("", "deploy", "https://github.com/acme/blog", "--name", "blog").must(t, 0)
	r = h.wm("", "deployments", "get", "blog", "--json").must(t, 0)
	if plan := planSaid(t, r.stdout); plan != `{"kind":"standard","size":"standard-2x-512mb"}` {
		t.Errorf("one of no size said: its plan is %s:\n%s", plan, r.stdout)
	}
}

// wm deploy makes what names no size at the smallest size that fits what it is, as detect says it of its code: a Next.js app at
// Standard CPU 4X with 1 GB, which its build needs, sent as its plan - and a service added with --into too; a size said by
// --size or --cpus is the one sent.
func TestWmDeployMakesItAtTheSizeThatFitsWhatItIs(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.Guess = api.DeployGuess{Object: "deploy_guess", Runtime: "node", Framework: api.Ptr("next"), Build: "npm ci && npm run build",
		Start: "npm start", Port: 3000}
	h.wm("", "deploy", "https://github.com/acme/web", "--name", "web").must(t, 0)
	if plan := planSaid(t, h.wm("", "deployments", "get", "web", "--json").must(t, 0).stdout); plan != `{"kind":"standard","size":"standard-4x-1gb"}` {
		t.Errorf("a Next.js app: its plan is %s", plan)
	}
	h.wm("", "deploy", "https://github.com/acme/big", "--name", "big", "--size", "standard-8x-2gb").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/wide", "--name", "wide", "--cpus", "4").must(t, 0)
	if asked := h.api.DeployAsked(); len(asked) != 3 || asked[0].Plan == nil || asked[0].Plan.Size != "standard-4x-1gb" ||
		asked[1].Plan == nil || asked[1].Plan.Size != "standard-8x-2gb" || asked[2].Plan != nil || asked[2].CPUs != 4 {
		t.Fatalf("%+v", asked)
	}
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/site", "--into", "stack").must(t, 0)
	if added := h.api.DeployAdded(); len(added) != 1 || added[0].Plan == nil || added[0].Plan.Size != "standard-4x-1gb" {
		t.Fatalf("a service: %+v", added)
	}
}

// wm deploy --size deploys at any size of Deploy's list by its ID - Standard CPU 2X with 512 MB - and a service added with
// --into too; --cpus takes Ultra's 1 to 8; a size said twice, by --size and by --cpus or --type, is refused before anything is
// asked.
func TestWmDeployTakesAnySizeOfDeploysList(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/small", "--name", "small", "--size", "standard-2x-512mb").must(t, 0)
	if plan := planSaid(t, h.wm("", "deployments", "get", "small", "--json").must(t, 0).stdout); plan != `{"kind":"standard","size":"standard-2x-512mb"}` {
		t.Errorf("its plan: %s", plan)
	}
	h.wm("", "deploy", "https://github.com/acme/wide", "--name", "wide", "--cpus", "6").must(t, 0)
	if plan := planSaid(t, h.wm("", "deployments", "get", "wide", "--json").must(t, 0).stdout); plan != `{"kind":"ultra","size":"ultra-6x-12gb"}` {
		t.Errorf("its plan: %s", plan)
	}
	if asked := h.api.DeployAsked(); len(asked) != 2 || asked[0].Plan == nil || asked[0].Plan.Size != "standard-2x-512mb" || asked[0].CPUs != 0 ||
		asked[1].Plan != nil || asked[1].CPUs != 6 {
		t.Fatalf("%+v", asked)
	}
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/api", "--into", "stack", "--start", "./app", "--port", "8080", "--size", "ultra-1x-2gb").must(t, 0)
	if added := h.api.DeployAdded(); len(added) != 1 || added[0].Plan == nil || added[0].Plan.Size != "ultra-1x-2gb" || added[0].CPUs != 0 {
		t.Fatalf("%+v", added)
	}
	for _, both := range [][]string{{"--cpus", "2"}, {"--type", "big"}} {
		r := h.wm("", append([]string{"deploy", "https://github.com/acme/both", "--name", "both", "--size", "ultra-1x-2gb"}, both...)...).must(t, 2)
		if !strings.Contains(r.stderr, "give one of --size, --cpus or --type") || len(h.api.DeployAsked()) != 2 {
			t.Fatalf("%v: %s", both, r.stderr)
		}
	}
	if help := h.wm("", "deploy", "-h"); !strings.Contains(help.stdout+help.stderr, "-size ID") {
		t.Errorf("wm deploy -h:\n%s%s", help.stdout, help.stderr)
	}
}
