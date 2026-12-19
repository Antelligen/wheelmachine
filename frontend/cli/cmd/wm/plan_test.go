package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm plan says the account's plan line by line, in its currency: the plan and a month of it, its period, the usage it
// includes with what is used and left, what it drew from the credit, and its extra usage against its spending limit;
// wm plan limit sets the limit - an amount, or default for the plan's own. Until plans are open it says what the API
// says, not_open, and wm's help does not list it.
func TestWmPlanSaysThePlanAndSetsItsLimit(t *testing.T) {
	h := newHarness(t)
	// not open: the API's own refusal, and no line of it in the help
	r := h.wm("", "plan").must(t, 1)
	if !strings.Contains(r.stderr, "Plans are not open yet") || !strings.Contains(r.stderr, "not_open") {
		t.Fatalf("before plans are open:\n%s", r.stderr)
	}
	if me := h.wm("", "me").must(t, 0); strings.Contains(me.stdout, "plan:") {
		t.Fatalf("wm me names a plan before plans are open:\n%s", me.stdout)
	}
	if help := h.wm("", "help").must(t, 0); strings.Contains(help.stdout, "  plan ") != api.PlansOpen {
		t.Fatalf("the help lists wm plan: %v, and plans are open: %v", !api.PlansOpen, api.PlansOpen)
	}
	start := time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)
	limit, left := 16.0, 14.0
	h.api.Plan = &api.Plan{Plan: api.Ptr(api.PlanPro), Name: api.Ptr("Pro"), State: api.Ptr(api.PlanActive), Currency: api.CurrencyGBP, Price: api.Ptr(16.0),
		Period:   &api.PlanPeriod{Start: start, End: start.AddDate(0, 1, 0)},
		Included: &api.PlanIncluded{Amount: 16, Used: 16, Left: 0}, CreditUsed: api.Ptr(1.5),
		Extra: &api.PlanExtra{Used: 2, Limit: &limit, Left: &left}, PaysByInvoice: true,
		Allows: &api.PlanAllows{Largest: &api.PlanSize{CPUs: 8, MemoryGB: 16}, CustomDomains: true, Previews: true, FoldersGB: 100, LogsDays: 7},
		Plans:  []api.PlanOffer{{ID: api.PlanPro, Name: "Pro", Price: 16, Included: 16}}}
	r = h.wm("", "plan").must(t, 0)
	for _, want := range []string{"plan: Pro, £16.00 a month\n", "state: active\n", "period: 2026-11-21 to 2026-12-21\n",
		"included: £16.00 of usage: £16.00 used, £0.00 left\n", "from credit: £1.50 this period\n",
		"extra usage: £2.00 of a limit of £16.00 (wm plan limit changes it)\n", "billing: by invoice\n",
		"allows: machines and apps up to CPU 8X · 16 GB, unlimited apps, custom domains, previews, 100 GB of folders, logs kept 7 days\n"} {
		if !strings.Contains(spaced(r.stdout), want) {
			t.Fatalf("plan lacks %q:\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "$") {
		t.Fatalf("a dollar sign in an account counted in pounds:\n%s", r.stdout)
	}
	if r := h.wm("", "plan", "-q").must(t, 0); r.stdout != "pro\n" {
		t.Fatalf("quiet %q", r.stdout)
	}
	// wm me says it in short, once the API does
	h.api.Credit.Currency = api.CurrencyGBP
	if r := h.wm("", "me").must(t, 0); !strings.Contains(spaced(r.stdout), "plan: Pro, £0.00 of its usage left\n") {
		t.Fatalf("me:\n%s", r.stdout)
	}
	// the limit, set and taken away
	r = h.wm("", "plan", "limit", "£40").must(t, 0)
	if !strings.Contains(spaced(r.stdout), "extra usage: £2.00 of a limit of £40.00") {
		t.Fatalf("limit set:\n%s", r.stdout)
	}
	if req, _ := h.api.Last(http.MethodPut, "/v1/billing/plan/limit"); string(req.Body) != `{"limit":40}` {
		t.Fatalf("asked %s", req.Body)
	}
	r = h.wm("", "plan", "limit", "0").must(t, 0)
	if !strings.Contains(spaced(r.stdout), "extra usage: never billed: the spending limit is £0.00") {
		t.Fatalf("limit 0:\n%s", r.stdout)
	}
	h.wm("", "plan", "limit", "default").must(t, 0)
	if req, _ := h.api.Last(http.MethodPut, "/v1/billing/plan/limit"); string(req.Body) != `{"limit":null}` {
		t.Fatalf("asked %s", req.Body)
	}
	// (none is no word of it: it would read as no limit at all)
	for _, bad := range [][]string{{"plan", "limit"}, {"plan", "limit", "-5"}, {"plan", "limit", "lots"}, {"plan", "limit", "none"}, {"plan", "extra"}} {
		if r := h.wm("", bad...); r.code != 2 {
			t.Fatalf("wm %v: exit %d\n%s", bad, r.code, r.stderr)
		}
	}
	// a free trial that is over, and an account with no plan
	ended := start.AddDate(0, 0, 30)
	h.api.Plan = &api.Plan{Plan: api.Ptr(api.PlanTrial), Name: api.Ptr("Free trial"), State: api.Ptr(api.PlanOver), Currency: api.CurrencyUSD, Price: api.Ptr(0.0),
		Over:   &api.PlanEnded{At: ended, Why: "days", KeptUntil: ended.AddDate(0, 0, 30)},
		Reason: api.Ptr("Choose a plan to keep going. Your machines, apps and databases are kept for 30 days.")}
	r = h.wm("", "plan").must(t, 0)
	for _, want := range []string{"plan: Free trial, free\n", "state: over since 2026-12-21; what you made is kept until 2027-01-20\n",
		"now: Choose a plan to keep going. Your machines, apps and databases are kept for 30 days.\n"} {
		if !strings.Contains(spaced(r.stdout), want) {
			t.Fatalf("a trial that is over lacks %q:\n%s", want, r.stdout)
		}
	}
	if r := h.wm("", "plan", "limit", "10").must(t, 1); !strings.Contains(r.stderr, "A free trial never bills extra usage") {
		t.Fatalf("a trial's limit:\n%s", r.stderr)
	}
	h.api.Plan = &api.Plan{Currency: api.CurrencyUSD}
	if r := h.wm("", "plan").must(t, 0); !strings.Contains(spaced(r.stdout), "plan: none: this account runs on its credit (wm credit)\n") {
		t.Fatalf("no plan:\n%s", r.stdout)
	}
	if r := h.wm("", "plan", "-q").must(t, 0); r.stdout != "none\n" {
		t.Fatalf("quiet, no plan: %q", r.stdout)
	}
}

// wm plan says an organisation's people - how many, how many its plan includes, and what each beyond comes to a month -
// and, while its plan has not started, what it waits for: its first month paid, or Enterprise's set up.
func TestWmPlanSaysAnOrganisationsPeopleAndWhatItWaitsFor(t *testing.T) {
	h := newHarness(t)
	included := 10
	h.api.Plan = &api.Plan{Plan: api.Ptr(api.PlanTeam), Name: api.Ptr("Team"), State: api.Ptr(api.PlanWaiting), Currency: api.CurrencyUSD,
		Price: api.Ptr(99.0), Waits: &api.PlanWaits{Needs: api.PlanNeedsPayment},
		People: &api.PlanPeople{Included: &included, Members: 12, Extra: 2, Each: 10},
		Reason: api.Ptr("This organisation's plan starts once its first month is paid.")}
	r := h.wm("", "plan").must(t, 0)
	for _, want := range []string{"plan: Team, $99.00 a month\n", "state: not started: it starts once its first month is paid\n",
		"people: 12 (10 included; 2 more at $10.00 a month each)\n"} {
		if !strings.Contains(spaced(r.stdout), want) {
			t.Fatalf("plan lacks %q:\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "GitHub") {
		t.Fatalf("an organisation's plan waits for GitHub:\n%s", r.stdout)
	}
	// within what it includes
	h.api.Plan.State, h.api.Plan.Waits, h.api.Plan.Reason = api.Ptr(api.PlanActive), nil, nil
	h.api.Plan.People = &api.PlanPeople{Included: &included, Members: 4, Each: 10}
	if r := h.wm("", "plan").must(t, 0); !strings.Contains(spaced(r.stdout), "people: 4 (10 included)\n") {
		t.Fatalf("Team with 4 people:\n%s", r.stdout)
	}
	// Enterprise: no number of its own, and set up by Wheelmachine
	h.api.Plan = &api.Plan{Plan: api.Ptr(api.PlanEnterprise), Name: api.Ptr("Enterprise"), State: api.Ptr(api.PlanWaiting), Currency: api.CurrencyUSD,
		Waits: &api.PlanWaits{Needs: api.PlanNeedsSetUp}, People: &api.PlanPeople{Members: 3, Each: 10}}
	r = h.wm("", "plan").must(t, 0)
	for _, want := range []string{"plan: Enterprise\n", "state: not started: it starts once Wheelmachine has set it up\n", "people: 3\n"} {
		if !strings.Contains(spaced(r.stdout), want) {
			t.Fatalf("Enterprise lacks %q:\n%s", want, r.stdout)
		}
	}
}

// wm plan says how a plan paid for through Paddle stands: when its next month is paid; that its last payment did not go
// through, and that no extra usage is drawn until it does; when a cancelled plan ends; and the plan a change down makes
// it, by name, as the period ends. A plan not paid for through Paddle says none of it.
func TestWmPlanSaysHowItsPaymentStands(t *testing.T) {
	h := newHarness(t)
	start := time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)
	plan := func(b *api.PlanBilling) *api.Plan {
		return &api.Plan{Plan: api.Ptr(api.PlanBusiness), Name: api.Ptr("Business"), State: api.Ptr(api.PlanActive), Currency: api.CurrencyUSD,
			Price: api.Ptr(199.0), Period: &api.PlanPeriod{Start: start, End: start.AddDate(0, 1, 0)}, Billing: b,
			Plans: []api.PlanOffer{{ID: api.PlanTeam, Name: "Team", Price: 99, Included: 99}, {ID: api.PlanBusiness, Name: "Business", Price: 199, Included: 199}}}
	}
	ends := start.AddDate(0, 1, 0)
	for _, c := range []struct {
		billing *api.PlanBilling
		want    string
	}{
		{&api.PlanBilling{By: "paddle", Status: api.PlanPaymentActive}, "payment: monthly; the next month is paid 2026-12-21\n"},
		{&api.PlanBilling{By: "paddle", Status: api.PlanPaymentPastDue}, "payment: the last one did not go through: no extra usage until it does\n"},
		{&api.PlanBilling{By: "paddle", Status: api.PlanPaymentPaused}, "payment: the last one did not go through: no extra usage until it does\n"},
		{&api.PlanBilling{By: "paddle", Status: api.PlanPaymentActive, CancelsAt: &ends}, "payment: cancelled: the plan ends 2026-12-21\n"},
		{&api.PlanBilling{By: "paddle", Status: api.PlanPaymentActive, ChangesTo: api.Ptr(api.PlanTeam)}, "payment: monthly; it changes to Team on 2026-12-21\n"},
	} {
		h.api.Plan = plan(c.billing)
		if r := h.wm("", "plan").must(t, 0); !strings.Contains(spaced(r.stdout), c.want) {
			t.Fatalf("%+v: wm plan lacks %q:\n%s", *c.billing, c.want, r.stdout)
		}
	}
	h.api.Plan = plan(nil)
	if r := h.wm("", "plan").must(t, 0); strings.Contains(r.stdout, "payment") {
		t.Fatalf("a plan not paid for through Paddle says a payment:\n%s", r.stdout)
	}
	// as JSON, as the API says it
	h.api.Plan = plan(&api.PlanBilling{By: "paddle", Status: api.PlanPaymentActive, CancelsAt: &ends})
	if r := h.wm("", "plan", "--json").must(t, 0); !strings.Contains(r.stdout, `"cancels_at": "2026-12-21T10:00:00Z"`) {
		t.Fatalf("as JSON:\n%s", r.stdout)
	}
}

// wm plan invoices lists the account's bills, the newest first: each one's id, its plan, its period, its total in its
// currency, the day it is due and whether it is paid; -q their ids alone, --json as the API says them. An account with
// none is told so, and until plans are open it says what the API says, not_open.
func TestWmPlanInvoicesListsTheBills(t *testing.T) {
	h := newHarness(t)
	if r := h.wm("", "plan", "invoices").must(t, 1); !strings.Contains(r.stderr, "Plans are not open yet") {
		t.Fatalf("before plans are open:\n%s", r.stderr)
	}
	start := time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)
	h.api.Plan = &api.Plan{Plan: api.Ptr(api.PlanTeam), Name: api.Ptr("Team"), State: api.Ptr(api.PlanActive), Currency: api.CurrencyEUR,
		Price: api.Ptr(89.1), PaysByInvoice: true, Plans: []api.PlanOffer{}}
	if r := h.wm("", "plan", "invoices").must(t, 0); r.stdout != "no bills: an account that pays by invoice is billed as each period ends\n" {
		t.Fatalf("no bills: %q", r.stdout)
	}
	h.api.Invoices = []api.PlanInvoice{
		{ID: "bill_2", Plan: api.PlanTeam, Currency: api.CurrencyEUR, Period: api.PlanPeriod{Start: start.AddDate(0, 1, 0), End: start.AddDate(0, 2, 0)},
			Lines: []api.PlanInvoiceLine{{What: api.PlanInvoicePlan, Quantity: 1, Amount: 89.1}}, Total: 89.1, Status: api.PlanInvoiceOpen,
			MadeAt: start.AddDate(0, 2, 0), DueAt: start.AddDate(0, 2, 30)},
		{ID: "bill_1", Plan: api.PlanTeam, Currency: api.CurrencyEUR, Period: api.PlanPeriod{Start: start, End: start.AddDate(0, 1, 0)},
			Lines: []api.PlanInvoiceLine{{What: api.PlanInvoicePlan, Quantity: 1, Amount: 89.1}, {What: api.PlanInvoicePeople, Quantity: 2, Amount: 18},
				{What: api.PlanInvoiceExtra, Quantity: 1, Amount: 7.5}}, Total: 114.6, Status: api.PlanInvoiceOpen,
			MadeAt: start.AddDate(0, 1, 0), DueAt: start.AddDate(0, 1, 30)},
	}
	r := h.wm("", "plan", "invoices").must(t, 0)
	lines := strings.Split(strings.TrimSpace(spaced(r.stdout)), "\n")
	want := []string{"BILL PLAN PERIOD TOTAL DUE STATUS", "bill_2 Team 2026-12-21 to 2027-01-21 €89.10 2027-02-20 open",
		"bill_1 Team 2026-11-21 to 2026-12-21 €114.60 2027-01-20 open"}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the bills:\n%s", r.stdout)
	}
	if r := h.wm("", "plan", "invoices", "-q").must(t, 0); r.stdout != "bill_2\nbill_1\n" {
		t.Fatalf("quiet %q", r.stdout)
	}
	if r := h.wm("", "plan", "invoices", "--json").must(t, 0); !strings.Contains(r.stdout, `"total": 114.6`) || !strings.Contains(r.stdout, `"what": "people"`) {
		t.Fatalf("as JSON:\n%s", r.stdout)
	}
	if r := h.wm("", "plan", "invoices", "more").must(t, 2); !strings.Contains(r.stderr, "too many words: more") {
		t.Fatalf("a word too many:\n%s", r.stderr)
	}
}
