package main

import (
	"context"
	"fmt"
	"strconv"

	"wheelmachine/frontend/cli/api"
)

// A deployment's own domains: shop.example.com showing what the deployment's address shows, once two records in the
// domain's DNS say it is yours and point it here.

const domainsHelp = `Usage: wm deployments domains <command> [arguments] [flags]

  ls <deployment>              its own domains, how each stands, and the records to make
  add <deployment> <domain>    add your own domain, and print the two records to make in its DNS
  check <deployment> <domain>  check a domain's records now
  rm <deployment> <domain>     take a domain off

Run wm deployments domains <command> -h for a command's flags.
`

var domainCommands = map[string]subcommand{
	"ls":    (*app).domainsList,
	"add":   (*app).domainsAdd,
	"check": (*app).domainsCheck,
	"rm":    (*app).domainsRemove,
}

func (a *app) deploymentsDomains(ctx context.Context, args []string) error {
	return a.group(ctx, "deployments domains", domainsHelp, domainCommands, args)
}

// The words for whether a record was found.
func foundWords(r api.DomainRecord) string {
	if r.Found {
		return "found"
	}
	return "not found yet"
}

// printDomain is one domain: how it stands, the records to make with whether each was found, and what to do; or its
// name, or its JSON.
func (a *app) printDomain(d *api.Domain) error {
	switch {
	case a.json:
		return a.printJSON(d)
	case a.quiet:
		fmt.Fprintln(a.stdout, d.Name)
		return nil
	}
	out := a.detail()
	out.line("Domain", d.Name)
	out.line("State", d.State)
	if d.State == api.DomainActive {
		out.line("Address", d.URL)
	}
	if err := out.flush(); err != nil {
		return err
	}
	fmt.Fprintln(a.stdout, "\nMake these records in its DNS, and keep them:")
	t := a.table("TYPE", "NAME", "VALUE", "FOUND")
	for _, r := range d.Records {
		t.row(r.Type, r.Name, r.Value, foundWords(r))
	}
	if err := t.flush(); err != nil {
		return err
	}
	if d.Note != nil {
		fmt.Fprintln(a.stdout, "\n"+clean(*d.Note))
	}
	return nil
}

// The deployment and the domain a command names.
func (a *app) domainWords(args []string, name, usage, about string) (string, string, error) {
	fs := a.flags(name, usage, about)
	words, err := parse(fs, args)
	if err != nil {
		return "", "", err
	}
	if err := count(words, 2, 2, "which deployment, and which domain"); err != nil {
		return "", "", err
	}
	return words[0], words[1], nil
}

func (a *app) domainsList(ctx context.Context, args []string) error {
	fs := a.flags("deployments domains ls", "wm deployments domains ls <deployment>", "List a deployment's own domains: how "+
		"each stands, and how many of its two records were found.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	list, err := c.ListDomains(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if list == nil {
			list = []api.Domain{}
		}
		return a.printJSON(list)
	case a.quiet:
		for _, d := range list {
			fmt.Fprintln(a.stdout, d.Name)
		}
		return nil
	}
	now := a.now()
	t := a.table("DOMAIN", "STATE", "RECORDS FOUND", "CHECKED")
	for _, d := range list {
		found := 0
		for _, r := range d.Records {
			if r.Found {
				found++
			}
		}
		checked := "not yet"
		if d.CheckedAt != nil {
			checked = age(*d.CheckedAt, now) + " ago"
		}
		t.row(d.Name, d.State, strconv.Itoa(found)+" of "+strconv.Itoa(len(d.Records)), checked)
	}
	return t.flush()
}

func (a *app) domainsAdd(ctx context.Context, args []string) error {
	deployment, name, err := a.domainWords(args, "deployments domains add", "wm deployments domains add <deployment> <domain>",
		"Add your own domain to a deployment, such as shop.example.com, and print the two records to make in its DNS: a CNAME that "+
			"points it here, and a TXT record that proves it is yours. Keep both. Once both are found it gets a certificate of its own, and "+
			"then shows what the deployment's address shows. At the top of a domain (example.com), where most DNS hosts take "+
			"no CNAME, use an ALIAS or ANAME record if yours has one, or use www.example.com. Only the person who deployed it can.")
	if err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, deployment)
	if err != nil {
		return err
	}
	d, err := c.AddDomain(ctx, id, name)
	if err != nil {
		return err
	}
	a.say("Added %s. Make the two records below; its records are checked within a minute, or now with: wm deployments domains check %s %s",
		d.Name, deployment, d.Name)
	return a.printDomain(d)
}

func (a *app) domainsCheck(ctx context.Context, args []string) error {
	deployment, name, err := a.domainWords(args, "deployments domains check", "wm deployments domains check <deployment> <domain>",
		"Check a domain's records now, from its own name servers, so that one made a moment ago is found. Only the person who deployed it can.")
	if err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, deployment)
	if err != nil {
		return err
	}
	d, err := c.CheckDomain(ctx, id, name)
	if err != nil {
		return err
	}
	return a.printDomain(d)
}

func (a *app) domainsRemove(ctx context.Context, args []string) error {
	deployment, name, err := a.domainWords(args, "deployments domains rm", "wm deployments domains rm <deployment> <domain>",
		"Take a domain off a deployment: from then on it shows nothing. Take its records out of your DNS too. Only the person who deployed it can.")
	if err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, deployment)
	if err != nil {
		return err
	}
	if err := c.RemoveDomain(ctx, id, name); err != nil {
		return err
	}
	a.say("Took %s off.", name)
	return nil
}
