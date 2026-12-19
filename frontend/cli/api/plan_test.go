package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The account's plan is read by a GET and its spending limit set by a PUT of the amount - or of null, for the plan's
// own again; an answer of an account with no plan is read with every field of the plan nil; the plan in short is read
// from /v1/me, /v1/credit and /v1/usage/limits where they say it, and is nil where they do not, as before plans; and
// until plans are open the API's refusal is the one the client names (CodeNotOpen).
func TestThePlanIsReadAndItsLimitSet(t *testing.T) {
	var asked, body string
	open, planned := true, true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		asked, body = r.Method+" "+r.URL.Path, string(raw)
		brief := `"plan":{"id":"pro","name":"Pro","state":"active","period_end":"2026-12-21T10:00:00Z","included_left":8,"extra_used":0,"extra_limit":20}`
		switch {
		case !open:
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(501)
			_, _ = w.Write([]byte(`{"status":501,"code":"not_open","title":"Not available","detail":"Plans are not open yet"}`))
		case r.URL.Path == "/v1/billing/plan" && !planned:
			_, _ = w.Write([]byte(`{"object":"billing_plan","account":"acct_1","plan":null,"name":null,"state":null,"currency":"USD","price":null,` +
				`"period":null,"included":null,"credit_used":null,"extra":null,"pays_by_invoice":false,"waits":null,"over":null,"reason":null,` +
				`"plans":[{"id":"pro","name":"Pro","price":20,"included":20}]}`))
		case r.URL.Path == "/v1/billing/plan" || r.URL.Path == "/v1/billing/plan/limit":
			_, _ = w.Write([]byte(`{"object":"billing_plan","account":"acct_1","plan":"pro","name":"Pro","state":"active","currency":"GBP","price":16,` +
				`"period":{"start":"2026-11-21T10:00:00Z","end":"2026-12-21T10:00:00Z"},"included":{"amount":16,"used":6.4,"left":9.6},"credit_used":1.5,` +
				`"extra":{"used":2,"limit":40,"left":38,"limit_set":true},"pays_by_invoice":true,"waits":null,"over":null,"reason":null,` +
				`"allows":{"largest":{"cpus":8,"memory_gb":16},"apps":null,"custom_domains":true,"previews":true,"folders_gb":100,"logs_days":7},` +
				`"plans":[{"id":"pro","name":"Pro","price":16,"included":16,"allows":{"largest":{"cpus":8,"memory_gb":16},"apps":null,"custom_domains":true,` +
				`"previews":true,"folders_gb":100,"logs_days":7}},{"id":"team","name":"Team","price":79.2,"included":79.2,"allows":{"largest":` +
				`{"cpus":8,"memory_gb":16},"apps":null,"custom_domains":true,"previews":true,"folders_gb":500,"logs_days":30}}]}`))
		case r.URL.Path == "/v1/me":
			_, _ = w.Write([]byte(`{"object":"me","account":{"id":"acct_1"},"standing":{"can_spend":true},` + brief + `}`))
		case r.URL.Path == "/v1/credit" && planned:
			_, _ = w.Write([]byte(`{"object":"credit","currency":"USD","balance":3,"data":[],` + brief + `}`))
		case r.URL.Path == "/v1/usage/limits":
			_, _ = w.Write([]byte(`{"object":"usage_limits","account":{},` + brief + `}`))
		default:
			_, _ = w.Write([]byte(`{"object":"credit","currency":"USD","balance":3,"data":[]}`))
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	p, err := c.Plan(ctx)
	if err != nil || asked != "GET /v1/billing/plan" || p.Plan == nil || *p.Plan != PlanPro || *p.State != PlanActive || p.Currency != CurrencyGBP ||
		*p.Price != 16 || p.Included.Left != 9.6 || *p.CreditUsed != 1.5 || *p.Extra.Limit != 40 || !p.Extra.LimitSet || !p.PaysByInvoice ||
		p.Period.End.Format("2006-01-02") != "2026-12-21" || len(p.Plans) != 2 || p.Plans[1].ID != PlanTeam {
		t.Fatalf("%s: %+v %v", asked, p, err)
	}
	// what it allows, and what each plan offered does
	if a := p.Allows; a == nil || a.Largest == nil || a.Largest.CPUs != 8 || a.Largest.MemoryGB != 16 || a.Apps != nil || !a.CustomDomains ||
		!a.Previews || a.FoldersGB != 100 || a.LogsDays != 7 || p.Plans[1].Allows.FoldersGB != 500 || p.Plans[1].Allows.LogsDays != 30 {
		t.Fatalf("what it allows: %+v %+v", p.Allows, p.Plans[1].Allows)
	}
	limit := 40.0
	if _, err := c.SetPlanLimit(ctx, &limit); err != nil || asked != "PUT /v1/billing/plan/limit" || body != `{"limit":40}` {
		t.Fatalf("%s %s: %v", asked, body, err)
	}
	if _, err := c.SetPlanLimit(ctx, nil); err != nil || body != `{"limit":null}` {
		t.Fatalf("%s: %v", body, err)
	}
	// the plan in short, where an answer says it
	me, err := c.Me(ctx)
	if err != nil || me.Plan == nil || me.Plan.ID != PlanPro || *me.Plan.IncludedLeft != 8 || *me.Plan.ExtraLimit != 20 {
		t.Fatalf("me: %+v %v", me, err)
	}
	credit, err := c.Credit(ctx, ListParams{})
	if err != nil || credit.Plan == nil || credit.Plan.State != PlanActive {
		t.Fatalf("credit: %+v %v", credit, err)
	}
	limits, err := c.Limits(ctx)
	if err != nil || limits.Plan == nil || limits.Plan.Name != "Pro" {
		t.Fatalf("limits: %+v %v", limits, err)
	}
	// an account with no plan, and an API that says nothing of plans
	planned = false
	if p, err := c.Plan(ctx); err != nil || p.Plan != nil || p.State != nil || p.Included != nil || p.Extra != nil || len(p.Plans) != 1 {
		t.Fatalf("no plan: %+v %v", p, err)
	}
	if credit, err := c.Credit(ctx, ListParams{}); err != nil || credit.Plan != nil {
		t.Fatalf("a credit that names no plan: %+v %v", credit, err)
	}
	// not open yet
	open = false
	var refused *Error
	if _, err := c.Plan(ctx); !errors.As(err, &refused) || refused.Code != CodeNotOpen || refused.Status != 501 {
		t.Fatalf("not open: %v", err)
	}
}

// Until plans are open the clients keep them out of sight: the switch is one constant, off.
func TestPlansAreNotOpenYet(t *testing.T) {
	if PlansOpen {
		t.Fatal("PlansOpen is on: it goes on with the marks of what is not open taken from the contract (RELEASING.md)")
	}
}

// An organisation's plan says its people - those its plan includes (nil for no number of its own), those it has, how
// many are beyond, and what each beyond comes to a month - and, while it has not started, what it waits for: its first
// month paid, or Enterprise's set up by Wheelmachine. A person's own plan says no people.
func TestAnOrganisationsPlanSaysItsPeopleAndWhatItWaitsFor(t *testing.T) {
	org := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !org {
			_, _ = w.Write([]byte(`{"object":"billing_plan","account":"acct_1","plan":"pro","name":"Pro","state":"active","currency":"USD","people":null,` +
				`"waits":null,"plans":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"object":"billing_plan","account":"acct_2","plan":"team","name":"Team","state":"waiting","currency":"USD","price":99,` +
			`"period":null,"waits":{"needs":"payment","github_min_days":null,"too_new_until":null},` +
			`"reason":"This organisation's plan starts once its first month is paid.","people":{"included":10,"members":12,"extra":2,"each":10},"plans":[]}`))
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	p, err := c.Plan(context.Background())
	if err != nil || p.People == nil || p.People.Included == nil || *p.People.Included != 10 || p.People.Members != 12 || p.People.Extra != 2 ||
		p.People.Each != 10 || p.Waits == nil || p.Waits.Needs != PlanNeedsPayment || p.Waits.GitHubMinDays != nil {
		t.Fatalf("an organisation's plan: %+v %v", p, err)
	}
	org = false
	if p, err := c.Plan(context.Background()); err != nil || p.People != nil {
		t.Fatalf("a person's own plan: %+v %v", p, err)
	}
}

// A plan paid for through Paddle says how it stands - Paddle's word for it, when a cancelled plan ends, and the plan a
// change down makes it when the period ends - and one that is over for its cancel says so; any other plan says no
// billing.
func TestAPlanPaidForThroughPaddleSaysHowItStands(t *testing.T) {
	answer := `"billing":{"by":"paddle","status":"past_due","cancels_at":"2026-12-21T10:00:00Z","changes_to":"team"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"object":"billing_plan","account":"acct_2","plan":"business","name":"Business","state":"active","currency":"USD",` +
			answer + `,"plans":[]}`))
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	p, err := c.Plan(context.Background())
	if err != nil || p.Billing == nil || p.Billing.By != "paddle" || p.Billing.Status != PlanPaymentPastDue || p.Billing.CancelsAt == nil ||
		p.Billing.CancelsAt.Format("2006-01-02") != "2026-12-21" || p.Billing.ChangesTo == nil || *p.Billing.ChangesTo != PlanTeam {
		t.Fatalf("billed through Paddle: %+v %v", p, err)
	}
	answer = `"billing":null,"over":{"at":"2026-12-21T10:00:00Z","why":"cancelled","kept_until":"2027-01-20T10:00:00Z"}`
	if p, err := c.Plan(context.Background()); err != nil || p.Billing != nil || p.Over == nil || p.Over.Why != "cancelled" {
		t.Fatalf("over for its cancel: %+v %v", p, err)
	}
}

// An account that pays by invoice reads its bills by a GET, the newest first: each one's plan, its period, its lines -
// the plan's month, the people beyond the plan, the extra usage - its total, whether it is paid, when it is due, and
// where it is read (nil while it has no page); an account with none reads an empty list; and until plans are open the
// API's refusal is the one the client names (CodeNotOpen).
func TestAPlansBillsAreRead(t *testing.T) {
	var asked string
	open, billed := true, true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.Method + " " + r.URL.Path
		switch {
		case !open:
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(501)
			_, _ = w.Write([]byte(`{"status":501,"code":"not_open","title":"Not available","detail":"Plans are not open yet"}`))
		case !billed:
			_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
		default:
			_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"invoice","id":"bill_2","plan":"team","currency":"EUR",` +
				`"period":{"start":"2026-11-21T10:00:00Z","end":"2026-12-06T10:00:00Z"},"lines":[{"what":"plan","quantity":1,"amount":44.55},` +
				`{"what":"people","quantity":2,"amount":9},{"what":"extra","quantity":1,"amount":7.5}],"total":61.05,"status":"open",` +
				`"made_at":"2026-12-06T10:01:00Z","due_at":"2027-01-05T10:01:00Z","url":null}]}`))
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	bills, err := c.PlanInvoices(ctx)
	if err != nil || asked != "GET /v1/billing/invoices" || len(bills) != 1 {
		t.Fatalf("%s: %+v %v", asked, bills, err)
	}
	b := bills[0]
	if b.ID != "bill_2" || b.Plan != PlanTeam || b.Currency != CurrencyEUR || b.Period.End.Format("2006-01-02") != "2026-12-06" || len(b.Lines) != 3 ||
		b.Lines[1].What != PlanInvoicePeople || b.Lines[1].Quantity != 2 || b.Lines[1].Amount != 9 || b.Total != 61.05 || b.Status != PlanInvoiceOpen ||
		b.DueAt.Format("2006-01-02") != "2027-01-05" || b.URL != nil {
		t.Fatalf("the bill: %+v", b)
	}
	billed = false
	if bills, err := c.PlanInvoices(ctx); err != nil || bills == nil || len(bills) != 0 {
		t.Fatalf("no bills: %+v %v", bills, err)
	}
	open = false
	var refused *Error
	if _, err := c.PlanInvoices(ctx); !errors.As(err, &refused) || refused.Code != CodeNotOpen {
		t.Fatalf("not open: %v", err)
	}
}
