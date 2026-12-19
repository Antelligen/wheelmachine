package main

import (
	"context"
	"fmt"
	"strconv"

	"wheelmachine/frontend/cli/api"
)

func (a *app) regions(ctx context.Context, args []string) error {
	fs := a.flags("regions", "wm regions", "Places you can ask a machine to run in (wm machines create --region). A "+
		"machine says where it actually runs in its location.")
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
	list, err := c.Regions(ctx)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if list == nil {
			list = []api.Region{}
		}
		return a.printJSON(list)
	case a.quiet:
		for _, r := range list {
			fmt.Fprintln(a.stdout, r.ID)
		}
		return nil
	}
	t := a.table("ID", "CITY", "COUNTRY")
	for _, r := range list {
		t.row(r.ID, r.City, r.Country)
	}
	return t.flush()
}

func (a *app) sizes(ctx context.Context, args []string) error {
	fs := a.flags("sizes", "wm sizes", "The sizes a machine comes in - Standard and Ultra, each by its CPU and memory, as ultra-2x-4gb (CPU 2X, 4 GB) - "+
		"and what an hour and a month of each come to, in the account's currency (wm machines create --cpus); then the sizes of "+
		"Wheelflow's own CI machines, made for CI and CD alone (wm ci set --cpus); then what an hour and a month of a deployment of "+
		"each size come to (wm deploy --size). A size that cannot be made yet says why.")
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
	list, err := c.Sizes(ctx)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if list.Data == nil {
			list.Data = []api.MachineSize{}
		}
		if list.Deploy == nil {
			list.Deploy = []api.DeployPrice{}
		}
		if list.CI == nil {
			list.CI = []api.MachineSize{}
		}
		return a.printJSON(list)
	case a.quiet:
		for _, s := range list.Data {
			fmt.Fprintln(a.stdout, s.Size)
		}
		return nil
	}
	t := a.table("SIZE", "KIND", "CPU", "MEMORY", "HOUR", "MONTH", "AVAILABLE")
	for _, s := range list.Data {
		sizeRow(t, s, list.Currency)
	}
	if err := t.flush(); err != nil {
		return err
	}
	// (Wheelflow's own CI machines, which a repository's worker and its runs' copies are made at, and no person's machine is: an
	// API of before lists none)
	if len(list.CI) > 0 {
		fmt.Fprintln(a.stdout)
		ci := a.table("CI", "KIND", "CPU", "MEMORY", "HOUR", "MONTH", "AVAILABLE")
		for _, s := range list.CI {
			sizeRow(ci, s, list.Currency)
		}
		if err := ci.flush(); err != nil {
			return err
		}
	}
	if len(list.Deploy) == 0 {
		return nil
	}
	fmt.Fprintln(a.stdout)
	d := a.table("DEPLOY", "KIND", "CPU", "MEMORY", "HOUR", "MONTH", "AVAILABLE")
	for _, p := range list.Deploy {
		d.row(p.Size, kindSaid(p.Kind), cpuSaid(p.VCPUs), memorySaid(p.MemoryGB), moneyIn(p.Hour, list.Currency)+"/h",
			moneyIn(p.Month, list.Currency), availableSaid(p.Available, p.OpensLater))
	}
	return d.flush()
}

// sizeRow adds a machine's size to a table: its ID, its kind, its CPU and memory, an hour and a month of it in its currency (the
// list's where it says none), and whether it can be made now.
func sizeRow(t *table, s api.MachineSize, currency string) {
	cur, month := or(s.Currency, currency), "-"
	if s.PricePerMonth != nil {
		month = moneyIn(*s.PricePerMonth, cur)
	}
	t.row(s.Size, kindSaid(s.Kind), cpuSaid(s.CPUs), memorySaid(s.MemoryGB), moneyIn(s.PricePerHour, cur)+"/h", month,
		availableSaid(s.Available, s.OpensLater))
}

// kindSaid is a size's kind as a person reads it: Standard or Ultra - any other, as the API says it.
func kindSaid(kind string) string {
	switch kind {
	case api.SizeStandard:
		return "Standard"
	case api.SizeUltra:
		return "Ultra"
	}
	return kind
}

// cpuSaid is a size's CPU as a multiple, "2X" for CPU 2X: "-" where there is none.
func cpuSaid(n *int) string {
	if n == nil {
		return "-"
	}
	return strconv.Itoa(*n) + "X"
}

// memorySaid is a size's memory: in MB under a GB, in GB from there - "256 MB", "4 GB".
func memorySaid(gb float64) string {
	if gb > 0 && gb < 1 {
		return strconv.FormatFloat(gb*1024, 'f', -1, 64) + " MB"
	}
	return strconv.FormatFloat(gb, 'f', -1, 64) + " GB"
}

// availableSaid is whether a size can be made now: "yes" - or why not, in the API's own words.
func availableSaid(available bool, opensLater *string) string {
	if available {
		return "yes"
	}
	return or(text(opensLater), "no")
}
