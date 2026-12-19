package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// planHelpLine is `wm plan`'s line in wm's help, once plans are open (api.PlansOpen): until then the command is there
// and unlisted, and the API answers it not_open.
const planHelpLine = "  plan       the account's plan: its included usage, extra usage and spending limit; wm plan limit sets the limit\n"

// planCmd is `wm plan`: the account's plan - and `wm plan limit`, its spending limit.
func (a *app) planCmd(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] == "limit" {
		return a.planLimit(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "invoices" {
		return a.planInvoices(ctx, args[1:])
	}
	fs := a.flags("plan", "wm plan",
		"The account's plan: which it is, its period, the usage it includes with what is used and left, what it has drawn "+
			"from the account's credit, and its extra usage against its spending limit. Running time is drawn from the "+
			"included usage first, then from the credit, then as extra usage up to the limit; at the limit nothing new starts, "+
			"and what runs is paused and kept. In an organisation the plan is the organisation's, read by its owners, admins "+
			"and billing. wm plan limit sets the spending limit; wm plan invoices lists the bills of an account that pays by invoice.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 0, ""); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	p, err := c.Plan(ctx)
	if err != nil {
		return err
	}
	return a.planShown(p)
}

// planLimit is `wm plan limit <amount>|default`: the most extra usage a period may come to - 0 for never, default for the
// plan's own again.
func (a *app) planLimit(ctx context.Context, args []string) error {
	fs := a.flags("plan limit", "wm plan limit <amount>|default",
		"Set the plan's spending limit: the most extra usage a period may come to, in the account's currency. 0 is never; "+
			"default is the plan's own again, its price. In your own account you set it; in an organisation, its owners.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "an amount, or default"); err != nil {
		return err
	}
	var limit *float64
	if said := strings.TrimLeft(words[0], "$£€"); words[0] != "default" {
		v, err := strconv.ParseFloat(said, 64)
		if err != nil || v < 0 {
			return usagef("the limit is an amount of 0 or more, or default for the plan's own: %q is neither", words[0])
		}
		limit = &v
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	p, err := c.SetPlanLimit(ctx, limit)
	if err != nil {
		return err
	}
	return a.planShown(p)
}

// planInvoices is `wm plan invoices`: the bills of an account that pays for its plan by invoice, the newest first.
func (a *app) planInvoices(ctx context.Context, args []string) error {
	fs := a.flags("plan invoices", "wm plan invoices",
		"The bills of an account that pays for its plan by invoice, the newest first: each period is billed once as it ends - "+
			"the plan's month, an organisation's people beyond its plan, and the period's extra usage - and is due 30 days on.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 0, ""); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	bills, err := c.PlanInvoices(ctx)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(bills)
	case a.quiet:
		for _, b := range bills {
			fmt.Fprintln(a.stdout, b.ID)
		}
		return nil
	case len(bills) == 0:
		fmt.Fprintln(a.stdout, "no bills: an account that pays by invoice is billed as each period ends")
		return nil
	}
	t := a.table("BILL", "PLAN", "PERIOD", "TOTAL", "DUE", "STATUS")
	for _, b := range bills {
		name := b.Plan
		if name != "" {
			name = strings.ToUpper(name[:1]) + name[1:]
		}
		t.row(b.ID, name, b.Period.Start.UTC().Format("2006-01-02")+" to "+b.Period.End.UTC().Format("2006-01-02"), balanceMoney(b.Total, b.Currency),
			b.DueAt.UTC().Format("2006-01-02"), b.Status)
	}
	return t.flush()
}

// planShown prints a plan: as JSON, its id alone when quiet, or line by line.
func (a *app) planShown(p *api.Plan) error {
	switch {
	case a.json:
		return a.printJSON(p)
	case a.quiet:
		if p.Plan == nil {
			fmt.Fprintln(a.stdout, "none")
		} else {
			fmt.Fprintln(a.stdout, *p.Plan)
		}
		return nil
	}
	cur := p.Currency
	d := a.detail()
	if p.Plan == nil {
		d.line("plan", "none: this account runs on its credit (wm credit)")
		return d.flush()
	}
	name := *p.Plan
	if p.Name != nil {
		name = *p.Name
	}
	switch {
	case p.Price == nil:
		d.line("plan", name)
	case *p.Price == 0:
		d.line("plan", name+", free")
	default:
		d.line("plan", name+", "+balanceMoney(*p.Price, cur)+" a month")
	}
	state := ""
	if p.State != nil {
		state = *p.State
	}
	switch {
	case state == api.PlanWaiting && p.Waits != nil && p.Waits.Needs == api.PlanNeedsPayment:
		d.line("state", "not started: it starts once its first month is paid")
	case state == api.PlanWaiting && p.Waits != nil && p.Waits.Needs == api.PlanNeedsSetUp:
		d.line("state", "not started: it starts once Wheelmachine has set it up")
	case state == api.PlanWaiting && p.Waits != nil && p.Waits.TooNewUntil != nil:
		d.line("state", "not started: your GitHub account is old enough from "+p.Waits.TooNewUntil.UTC().Format("2006-01-02")+"; link it again then")
	case state == api.PlanWaiting:
		d.line("state", "not started: it starts when you link a GitHub account on the dashboard's Code page")
	case state == api.PlanOver && p.Over != nil && p.Over.Why == "had":
		d.line("state", "over: your free trial was used before")
	case state == api.PlanOver && p.Over != nil:
		d.line("state", "over since "+p.Over.At.UTC().Format("2006-01-02")+"; what you made is kept until "+p.Over.KeptUntil.UTC().Format("2006-01-02"))
	default:
		d.line("state", state)
	}
	if p.Period != nil && state == api.PlanActive {
		d.line("period", p.Period.Start.UTC().Format("2006-01-02")+" to "+p.Period.End.UTC().Format("2006-01-02"))
	}
	if in := p.Included; in != nil && state == api.PlanActive {
		d.line("included", balanceMoney(in.Amount, cur)+" of usage: "+balanceMoney(in.Used, cur)+" used, "+balanceMoney(in.Left, cur)+" left")
	}
	if p.CreditUsed != nil && *p.CreditUsed > 0 {
		d.line("from credit", balanceMoney(*p.CreditUsed, cur)+" this period")
	}
	if ex := p.Extra; ex != nil && state == api.PlanActive && name != "" && *p.Plan != api.PlanTrial {
		switch {
		case ex.Limit == nil:
			d.line("extra usage", balanceMoney(ex.Used, cur)+", with no limit")
		case *ex.Limit == 0:
			d.line("extra usage", "never billed: the spending limit is "+balanceMoney(0, cur)+" (wm plan limit changes it)")
		default:
			d.line("extra usage", balanceMoney(ex.Used, cur)+" of a limit of "+balanceMoney(*ex.Limit, cur)+" (wm plan limit changes it)")
		}
	}
	if p.PaysByInvoice {
		d.line("billing", "by invoice")
	}
	if p.Billing != nil && state == api.PlanActive {
		d.line("payment", paymentSaid(*p.Billing, p))
	}
	if p.People != nil {
		d.line("people", peopleSaid(*p.People, cur))
	}
	if p.Allows != nil {
		d.line("allows", allowsSaid(*p.Allows))
	}
	if p.Reason != nil {
		d.line("now", *p.Reason)
	}
	return d.flush()
}

// How a plan paid for through Paddle stands, in a line: its last payment not gone through, a cancel, a change down to
// come at the period's end - the plan it makes it by name - or when its next month is paid.
func paymentSaid(b api.PlanBilling, p *api.Plan) string {
	end := "when the period ends"
	if p.Period != nil {
		end = p.Period.End.UTC().Format("2006-01-02")
	}
	switch {
	case b.Status == api.PlanPaymentPastDue || b.Status == api.PlanPaymentPaused:
		return "the last one did not go through: no extra usage until it does"
	case b.CancelsAt != nil:
		return "cancelled: the plan ends " + b.CancelsAt.UTC().Format("2006-01-02")
	case b.ChangesTo != nil:
		to := *b.ChangesTo
		for _, o := range p.Plans {
			if o.ID == to {
				to = o.Name
			}
		}
		if p.Period != nil {
			end = "on " + end
		}
		return "monthly; it changes to " + to + " " + end
	case p.Period != nil:
		return "monthly; the next month is paid " + end
	}
	return "monthly"
}

// An organisation's people under its plan, in a line: "12 (10 included; 2 more at $10.00 a month each)".
func peopleSaid(pp api.PlanPeople, cur string) string {
	n := strconv.Itoa(pp.Members)
	switch {
	case pp.Included == nil:
		return n
	case pp.Extra > 0:
		return fmt.Sprintf("%s (%d included; %d more at %s a month each)", n, *pp.Included, pp.Extra, balanceMoney(pp.Each, cur))
	}
	return fmt.Sprintf("%s (%d included)", n, *pp.Included)
}

// What a plan allows, in a line.
func allowsSaid(a api.PlanAllows) string {
	parts := []string{"machines and apps of any size"}
	if a.Largest != nil {
		parts[0] = fmt.Sprintf("machines and apps up to CPU %dX · %d GB", a.Largest.CPUs, a.Largest.MemoryGB)
	}
	switch {
	case a.Apps == nil:
		parts = append(parts, "unlimited apps")
	case *a.Apps == 1:
		parts = append(parts, "1 app")
	default:
		parts = append(parts, fmt.Sprintf("%d apps", *a.Apps))
	}
	parts = append(parts, map[bool]string{true: "custom domains", false: "no custom domains"}[a.CustomDomains],
		map[bool]string{true: "previews", false: "no previews"}[a.Previews])
	if a.FoldersGB > 0 {
		parts = append(parts, fmt.Sprintf("%d GB of folders", a.FoldersGB))
	} else {
		parts = append(parts, "no folders included")
	}
	days := fmt.Sprintf("%d days", a.LogsDays)
	if a.LogsDays == 1 {
		days = "1 day"
	}
	return strings.Join(append(parts, "logs kept "+days), ", ")
}
