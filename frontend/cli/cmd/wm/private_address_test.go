package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A deployment shows its private address, as its answer gives it, on a line of its own - and nothing where it has none, or an
// older API gave none.
func TestADeploymentShowsItsPrivateAddressWhenItHasOne(t *testing.T) {
	for _, c := range []struct{ field, want string }{{`,"private_address":"api.internal"`, "api.internal"}, {`,"private_address":null`, ""}, {``, ""}} {
		var d api.Deployment
		if err := json.Unmarshal([]byte(`{"object":"deployment","id":"dep_1","name":"api","state":"live","port":3000`+c.field+
			`,"created_at":"2026-11-21T12:00:00Z","updated_at":"2026-11-21T12:00:00Z"}`), &d); err != nil {
			t.Fatal(err)
		}
		var out, errs bytes.Buffer
		a := &app{stdout: &out, stderr: &errs, getenv: func(string) string { return "" },
			now: func() time.Time { return time.Date(2026, 11, 21, 12, 5, 0, 0, time.UTC) }}
		if err := a.printDeployment(&d); err != nil {
			t.Fatal(err)
		}
		if c.want == "" && strings.Contains(out.String(), "Private address") || c.want != "" && !strings.Contains(out.String(), "Private address:") || c.want != "" && !strings.Contains(out.String(), c.want) {
			t.Errorf("%s shown as:\n%s", c.field, out.String())
		}
	}
}
