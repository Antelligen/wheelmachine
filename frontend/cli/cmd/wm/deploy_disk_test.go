package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// A deployment's disk from wm: none until it is added - at /data, of 5 GB, but for what is said, and only what is said sent -
// changed, and shown with how much is on it once it was measured, in what is said of the deployment too; what the API refuses
// is said as it said it, and what cannot be asked is refused before anything is; and its removal - of the disk, of its
// deployment, now or at the next Deploy, and of its project - is asked first and confirmed to the API by its name.
func TestADeploymentsDiskIsAddedChangedShownAndRemoved(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	dep := strings.TrimSpace(h.wm("", "deployments", "ls", "-q").must(t, 0).stdout)
	p := strings.TrimSpace(h.wm("", "deployments", "projects", "ls", "-q").must(t, 0).stdout)
	route := "/v1/deploy/projects/" + p + "/services/" + dep + "/disk"
	if r := h.wm("", "deployments", "disk", "shop").must(t, 1); !strings.Contains(r.stderr, "It has no disk.") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "disk", "shop", "--add").must(t, 0); r.stdout != "/data: 5 GB, nothing measured yet\n" {
		t.Fatalf("%q", r.stdout)
	}
	if seen, ok := h.api.Last(http.MethodPut, route); !ok || strings.TrimSpace(string(seen.Body)) != `{}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "disk", dep, "--path", "/var/lib/mysql/", "--size-gb", "2").must(t, 0); r.stdout != "/var/lib/mysql: 2 GB, nothing measured yet\n" {
		t.Fatalf("%q", r.stdout)
	}
	if seen, _ := h.api.Last(http.MethodPut, route); strings.TrimSpace(string(seen.Body)) != `{"path":"/var/lib/mysql/","size_gb":2}` {
		t.Fatalf("%q", seen.Body)
	}
	h.wm("", "deployments", "disk", "shop", "--size-gb", "3").must(t, 0)
	if seen, _ := h.api.Last(http.MethodPut, route); strings.TrimSpace(string(seen.Body)) != `{"size_gb":3}` {
		t.Fatalf("%q", seen.Body)
	}

	// once it was measured: how much is on it, in words, in --json and in what is said of the deployment
	h.api.DiskHolds(1_500_000_000)
	if r := h.wm("", "deployments", "disk", "shop").must(t, 0); r.stdout != "/var/lib/mysql: 1.5 GB used of 3 GB\n" {
		t.Fatalf("%q", r.stdout)
	}
	var k api.DeployDisk
	if r := h.wm("", "deployments", "disk", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &k) != nil || k.Path != "/var/lib/mysql" ||
		k.SizeGB != 3 || k.UsedBytes == nil || *k.UsedBytes != 1_500_000_000 || k.MeasuredAt == nil || k.Full {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); !strings.Contains(r.stdout, "Disk") || !strings.Contains(r.stdout, "/var/lib/mysql: 1.5 GB used of 3 GB") ||
		machineWord.MatchString(r.stdout) {
		t.Fatalf("%s", r.stdout)
	}
	h.api.DiskHolds(3_200_000_000)
	if r := h.wm("", "deployments", "disk", "shop").must(t, 0); r.stdout != "/var/lib/mysql: 3.2 GB used of 3 GB, past its size\n" {
		t.Fatalf("%q", r.stdout)
	}

	// what the API refuses, as it says it - a size of 0 and an empty path sent as said, for it to refuse
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--size-gb", "11"}, "from 1 to 10"},
		{[]string{"--size-gb", "0"}, "from 1 to 10"},
		{[]string{"--path", "/etc/db"}, "a folder of its own"},
		{[]string{"--path", "/srv/../etc"}, "a folder of its own"},
		{[]string{"--path", ""}, "a folder of its own"},
		{[]string{"--path", "/proc/x"}, "a folder of its own"},
	} {
		if r := h.wm("", append([]string{"deployments", "disk", "shop"}, c.args...)...).must(t, 1); !strings.Contains(r.stderr, c.want) {
			t.Fatalf("%v: %s", c.args, r.stderr)
		}
	}
	if r := h.wm("", "deployments", "disk", "shop").must(t, 0); !strings.HasPrefix(r.stdout, "/var/lib/mysql: 3.2 GB used of 3 GB") {
		t.Fatalf("nothing changed by what was refused: %q", r.stdout)
	}
	asked := len(h.api.Requests())
	for _, args := range [][]string{
		{"deployments", "disk"},
		{"deployments", "disk", "shop", "lab"},
		{"deployments", "disk", "shop", "--remove", "--path", "/data"},
		{"deployments", "disk", "shop", "--remove", "--add"},
		{"deployments", "disk", "shop", "--size-gb", "two"},
	} {
		h.wm("", args...).must(t, 2)
	}
	if n := len(h.api.Requests()); n != asked {
		t.Fatalf("%d asked", n-asked)
	}

	// removed only when asked first - here, with nobody to ask, refused until --yes - and confirmed by its name
	if r := h.wm("", "deployments", "disk", "shop", "--remove").must(t, 2); !strings.Contains(r.stderr, "--yes") {
		t.Fatalf("%s", r.stderr)
	}
	if _, ok := h.api.Last(http.MethodDelete, route); ok {
		t.Fatal("removed without being asked")
	}
	if r := h.wm("", "deployments", "disk", "shop", "--remove", "--yes").must(t, 0); !strings.Contains(r.stderr, "Its disk was removed, with every file on it.") {
		t.Fatalf("%s", r.stderr)
	}
	if seen, ok := h.api.Last(http.MethodDelete, route); !ok || seen.Query.Get("confirm") != "shop" {
		t.Fatalf("%v %v", ok, seen.Query)
	}
	if r := h.wm("", "deployments", "disk", "shop").must(t, 1); !strings.Contains(r.stderr, "It has no disk.") {
		t.Fatalf("%s", r.stderr)
	}

	// its deployment, with one again: removed at the next Deploy, and deleted now, each with its name
	h.wm("", "deployments", "disk", "shop", "--add").must(t, 0)
	h.wm("", "deployments", "rm", "--stage", "shop").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deploy/projects/"+p+"/services/"+dep); !ok || seen.Query.Get("confirm") != "shop" ||
		!strings.Contains(string(seen.Body), `"remove":true`) || strings.Contains(string(seen.Body), "confirm") {
		t.Fatalf("%v %v %q", ok, seen.Query, seen.Body)
	}
	if r := h.wm("", "deployments", "rm", "shop").must(t, 2); !strings.Contains(r.stderr, "--yes") {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deployments", "rm", "--yes", "shop").must(t, 0)
	if seen, ok := h.api.Last(http.MethodDelete, "/v1/deployments/"+dep); !ok || seen.Query.Get("confirm") != "shop" {
		t.Fatalf("%v %v", ok, seen.Query)
	}

	// a project with a deployment that has one: deleted with its name
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "lab").must(t, 0)
	h.wm("", "deployments", "disk", "lab", "--add").must(t, 0)
	var lab api.Deployment
	if r := h.wm("", "deployments", "get", "lab", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &lab) != nil || lab.DeployProject == nil ||
		lab.Disk == nil || lab.Disk.Path != "/data" {
		t.Fatalf("%s", r.stdout)
	}
	h.wm("", "deployments", "projects", "rm", "--yes", "lab").must(t, 0)
	if seen, ok := h.api.Last(http.MethodDelete, "/v1/deploy/projects/"+*lab.DeployProject); !ok || seen.Query.Get("confirm") != "lab" {
		t.Fatalf("%v %v", ok, seen.Query)
	}
	if r := h.wm("", "deployments", "ls", "-q").must(t, 0); strings.TrimSpace(r.stdout) != "" {
		t.Fatalf("%q", r.stdout)
	}
}
