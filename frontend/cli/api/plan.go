package api

import (
	"context"
	"net/http"
	"time"
)

// The account's plan: a month's price that includes the same in usage, spent on anything. Running time is drawn from
// the plan's included usage first, then from the account's credit, then as extra usage up to the spending limit; at the
// limit nothing new starts, and what runs is paused and kept. A person's new account starts a free trial: 30 days with
// 5 of its currency of usage, once. In an organisation the plan is the organisation's, read by its owners, admins and
// billing; anyone else is refused (CodeForbidden), and so is a key limited to some projects.

// PlansOpen says whether accounts have plans yet. Until they do, the API answers each of these calls 501 not_open and
// no answer names a plan, and wm's help leaves `wm plan` out: a wm released before then has the command, and it says so.
const PlansOpen = false

// The plans.
const (
	PlanTrial      = "trial"
	PlanPro        = "pro"
	PlanTeam       = "team"
	PlanBusiness   = "business"
	PlanEnterprise = "enterprise"
)

// Where a plan is at: one that has not started waits (Plan.Waits says what for); usage is drawn from an active one;
// one that is over has ended (Plan.Over says when and why).
const (
	PlanWaiting = "waiting"
	PlanActive  = "active"
	PlanOver    = "over"
)

// What a plan that has not started waits for (PlanWaits.Needs): a free trial's GitHub account, an organisation's first
// month paid, or Enterprise set up with you.
const (
	PlanNeedsGitHub  = "github"
	PlanNeedsPayment = "payment"
	PlanNeedsSetUp   = "setup"
)

// Plan is the account's plan. Every amount is in the account's currency. Each field of the plan is nil for an account
// with no plan, which runs on its credit.
type Plan struct {
	Object   string   `json:"object"`
	Account  string   `json:"account"`
	Plan     *string  `json:"plan"`
	Name     *string  `json:"name"`
	State    *string  `json:"state"`
	Currency string   `json:"currency"`
	Price    *float64 `json:"price"` // a month of it; 0 for a free trial, nil where it is agreed with us
	// the period under way; nil while a trial waits
	Period *PlanPeriod `json:"period"`
	// the usage the period includes: what is left ends with the period
	Included *PlanIncluded `json:"included"`
	// what the period has drawn from the account's credit, once nothing was left of its included usage
	CreditUsed *float64 `json:"credit_used"`
	// extra usage, counted once neither included usage nor credit is left: its spending limit (0 for never, nil for
	// no limit), what is left under it, and whether the limit was set (SetPlanLimit) or is the plan's own
	Extra         *PlanExtra `json:"extra"`
	PaysByInvoice bool       `json:"pays_by_invoice"`
	// what a plan that has not started waits for: a trial's GitHub account linked on the dashboard's Code page, an
	// organisation's first month paid, or Enterprise set up
	Waits *PlanWaits `json:"waits"`
	// when a plan that is over ended, why ("days", "used", "had", "cancelled"), and until when what the account made is
	// kept
	Over *PlanEnded `json:"over"`
	// why nothing starts now, in words to show; nil while the plan lets things run
	Reason *string `json:"reason"`
	// what the plan allows; nil for no plan
	Allows *PlanAllows `json:"allows"`
	// an organisation's people under its plan; nil for a person's own account
	People *PlanPeople `json:"people"`
	// how a plan paid for through Paddle stands; nil for any other
	Billing *PlanBilling `json:"billing"`
	// the plans there are to choose: a month of each, the usage it includes, and what it allows
	Plans []PlanOffer `json:"plans"`
}

// PlanPeriod is a plan's period: from Start, until End.
type PlanPeriod struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// PlanIncluded is the usage a period includes, what running time has drawn of it, and what is left.
type PlanIncluded struct {
	Amount float64 `json:"amount"`
	Used   float64 `json:"used"`
	Left   float64 `json:"left"`
}

// PlanExtra is a period's extra usage against its spending limit.
type PlanExtra struct {
	Used     float64  `json:"used"`
	Limit    *float64 `json:"limit"`
	Left     *float64 `json:"left"`
	LimitSet bool     `json:"limit_set"`
}

// PlanWaits is what a plan that has not started waits for (Needs: PlanNeedsGitHub, PlanNeedsPayment, PlanNeedsSetUp).
// A free trial's is a GitHub account at least GitHubMinDays old, linked on the dashboard's Code page (TooNewUntil: the
// one linked is old enough then); both are nil for any other.
type PlanWaits struct {
	Needs         string     `json:"needs"`
	GitHubMinDays *int       `json:"github_min_days"`
	TooNewUntil   *time.Time `json:"too_new_until"`
}

// PlanPeople is an organisation's people under its plan: those its plan includes (nil for no number of its own), those
// it has, how many are beyond, and what each beyond comes to a month. Nobody is refused for it.
type PlanPeople struct {
	Included *int    `json:"included"`
	Members  int     `json:"members"`
	Extra    int     `json:"extra"`
	Each     float64 `json:"each"`
}

// PlanEnded is when a plan that is over ended, why - "days" a free trial's 30 days passed, "used" its usage was used
// up, "had" its person had a free trial before, "cancelled" it was cancelled and its last period ended - and until when
// the account's machines, apps and databases are kept.
type PlanEnded struct {
	At        time.Time `json:"at"`
	Why       string    `json:"why"`
	KeptUntil time.Time `json:"kept_until"`
}

// PlanOffer is a plan there is to choose, and what it allows.
type PlanOffer struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Price    float64    `json:"price"`
	Included float64    `json:"included"`
	Allows   PlanAllows `json:"allows"`
}

// PlanAllows is what a plan allows. A call past it is refused with forbidden, in words that say which plan has it.
type PlanAllows struct {
	// Largest is the largest machine, and the largest app; nil for none of the plan's own.
	Largest *PlanSize `json:"largest"`
	// Apps is the apps - projects of Deploy, each with its services - it keeps; nil for no limit.
	Apps          *int `json:"apps"`
	CustomDomains bool `json:"custom_domains"`
	Previews      bool `json:"previews"`
	// FoldersGB is the GB of folders it includes, free. Folders keep up to this or 25 GB, whichever is more; what they keep
	// beyond what is included is usage.
	FoldersGB int64 `json:"folders_gb"`
	// LogsDays is the days a build log is kept after its run ended.
	LogsDays int `json:"logs_days"`
}

// PlanSize is a size a plan allows up to.
type PlanSize struct {
	CPUs     int `json:"cpus"`
	MemoryGB int `json:"memory_gb"`
}

// PlanBrief is an account's plan in short, as Me, Credit and UsageLimits carry it once plans are open. Its amounts are
// nil to those not shown the account's credit; ExtraLimit is nil for no limit too.
type PlanBrief struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	State        string     `json:"state"`
	PeriodEnd    *time.Time `json:"period_end"`
	IncludedLeft *float64   `json:"included_left"`
	ExtraUsed    *float64   `json:"extra_used"`
	ExtraLimit   *float64   `json:"extra_limit"`
}

// Plan is the account's plan (CodeNotOpen until plans are open).
func (c *Client) Plan(ctx context.Context) (*Plan, error) {
	var out Plan
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/billing/plan", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetPlanLimit sets the most extra usage a period of the plan may come to, in the account's currency: 0 for never,
// nil for the plan's own again. In your own account, you set it; in an organisation, its owners, and billing signed in
// to the dashboard. A free trial has none to set (CodeConflict). The plan as it is then.
func (c *Client) SetPlanLimit(ctx context.Context, limit *float64) (*Plan, error) {
	var out Plan
	cl := call{method: http.MethodPut, path: "/v1/billing/plan/limit", in: map[string]*float64{"limit": limit}, timeout: callTimeout}
	if err := c.decode(ctx, cl, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// What Paddle says of a plan paid for through it (PlanBilling.Status): active; its last payment did not go through, and
// until it does no extra usage is drawn (past due, or paused); or ended.
const (
	PlanPaymentActive   = "active"
	PlanPaymentPastDue  = "past_due"
	PlanPaymentPaused   = "paused"
	PlanPaymentCanceled = "canceled"
)

// PlanBilling is how a plan paid for through Paddle stands: Paddle's word for it (Status, PlanPayment*), when a
// cancelled plan ends (CancelsAt: the end of its period), and the plan a change down makes it when the period ends
// (ChangesTo).
type PlanBilling struct {
	By        string     `json:"by"`
	Status    string     `json:"status"`
	CancelsAt *time.Time `json:"cancels_at"`
	ChangesTo *string    `json:"changes_to"`
}

// The lines of a bill (PlanInvoiceLine.What): the plan's month, or the part of it the period ran; an organisation's
// people beyond what its plan includes, 10 a month each; the period's extra usage.
const (
	PlanInvoicePlan   = "plan"
	PlanInvoicePeople = "people"
	PlanInvoiceExtra  = "extra"
)

// PlanInvoiceOpen is a bill not paid yet (PlanInvoice.Status).
const PlanInvoiceOpen = "open"

// PlanInvoice is a period's bill, for an account that pays for its plan by invoice: billed once as the period ends,
// due 30 days on, in its currency. A period that ended early, its plan changed, is billed for the part of the month it
// ran, or the included usage it used where that is more, and never for more than a whole month. URL is where it is
// read and paid: nil while it has no page.
type PlanInvoice struct {
	Object   string            `json:"object"`
	ID       string            `json:"id"`
	Plan     string            `json:"plan"`
	Currency string            `json:"currency"`
	Period   PlanPeriod        `json:"period"`
	Lines    []PlanInvoiceLine `json:"lines"`
	Total    float64           `json:"total"`
	Status   string            `json:"status"`
	MadeAt   time.Time         `json:"made_at"`
	DueAt    time.Time         `json:"due_at"`
	URL      *string           `json:"url"`
}

// PlanInvoiceLine is a line of a bill: what it is of (PlanInvoice*), how many (people, for PlanInvoicePeople; 1 for
// the others), and its amount.
type PlanInvoiceLine struct {
	What     string  `json:"what"`
	Quantity int     `json:"quantity"`
	Amount   float64 `json:"amount"`
}

// PlanInvoices is the account's bills, the newest first: none for an account that does not pay by invoice
// (CodeNotOpen until plans are open). In an organisation, read by its owners, admins and billing.
func (c *Client) PlanInvoices(ctx context.Context) ([]PlanInvoice, error) {
	var out struct {
		Data []PlanInvoice `json:"data"`
	}
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/billing/invoices", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	if out.Data == nil {
		out.Data = []PlanInvoice{}
	}
	return out.Data, nil
}
