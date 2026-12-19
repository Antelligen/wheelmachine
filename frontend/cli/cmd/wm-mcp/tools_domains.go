package main

import (
	"context"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A deployment's own domains, a tool for each thing done with them. The hosted server's are its own copies of these, in the
// same words (tools.json).

// reads what a domain's DNS says now, and makes its certificate once both its records are there
var checksDomains = annotations{IdempotentHint: true, OpenWorldHint: true}

const pDomain = `"domain":{"type":"string","minLength":1,"maxLength":253,"description":"The domain, such as shop.example.com."}`

func domainTools() []tool {
	return []tool{
		define("list_domains", "List a deployment's domains",
			"A deployment's own domains, such as shop.example.com, each with its state - active once its records are found and its "+
				"certificate is made - and the records to make in its DNS. Answers "+`{"object":"list","data":[domain...],"next":null}.`,
			object([]string{"deployment"}, pDeployment),
			readsOutside, listDomains),
		define("add_domain", "Add a domain to a deployment",
			"Give a deployment a domain of your own, such as shop.example.com. Answers the two records to make in its DNS, and keep: a "+
				"CNAME that points it here and a TXT record that proves it is yours. Once both are found it gets a certificate of its own, "+
				"and then state is active: it shows what the deployment's address shows. The top of a domain (example.com) takes no CNAME "+
				"at most DNS hosts: there, an ALIAS or ANAME record, or www.example.com. Only the person who deployed it can. A deployment "+
				"has at most 5, an account 20.",
			object([]string{"deployment", "domain"}, pDeployment, pDomain),
			makesOutside, addDomain),
		define("check_domain", "Check a domain's records",
			"Look for a deployment's domain's records in its DNS now, and make its certificate once both are found, in place of "+
				"waiting for the next look. Answers the domain: state active once it shows the deployment. Only the person who deployed "+
				"it can.",
			object([]string{"deployment", "domain"}, pDeployment, pDomain),
			checksDomains, checkDomain),
		define("delete_domain", "Take a domain off a deployment",
			"Take a domain off a deployment: it shows nothing of the deployment from then on, and its records can go from its DNS. "+
				"Only the person who deployed it can.",
			object([]string{"deployment", "domain"}, pDeployment, pDomain),
			destroys, deleteDomain),
	}
}

type listDomainsArgs struct {
	Deployment string `json:"deployment"`
}

func (a *listDomainsArgs) check() error { return needDeployment(a.Deployment) }

type domainArgs struct {
	Deployment string `json:"deployment"`
	Domain     string `json:"domain"`
}

// what each of add, check and delete is told without a domain
func (a *domainArgs) checkFor(doing string) error {
	if err := needDeployment(a.Deployment); err != nil {
		return err
	}
	if strings.TrimSpace(a.Domain) == "" {
		return inputf("say which domain to %s, such as shop.example.com", doing)
	}
	return nil
}

type addDomainArgs struct{ domainArgs }

func (a *addDomainArgs) check() error { return a.checkFor("add") }

type checkDomainArgs struct{ domainArgs }

func (a *checkDomainArgs) check() error { return a.checkFor("check") }

type deleteDomainArgs struct{ domainArgs }

func (a *deleteDomainArgs) check() error { return a.checkFor("delete") }

func listDomains(ctx context.Context, c *api.Client, a *listDomainsArgs) (any, error) {
	id, err := c.FindDeployment(ctx, a.Deployment)
	if err != nil {
		return nil, err
	}
	list, err := c.ListDomains(ctx, id)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []api.Domain{}
	}
	return api.Page[api.Domain]{Object: "list", Data: list}, nil
}

func addDomain(ctx context.Context, c *api.Client, a *addDomainArgs) (any, error) {
	id, err := c.FindDeployment(ctx, a.Deployment)
	if err != nil {
		return nil, err
	}
	return c.AddDomain(ctx, id, a.Domain)
}

func checkDomain(ctx context.Context, c *api.Client, a *checkDomainArgs) (any, error) {
	id, err := c.FindDeployment(ctx, a.Deployment)
	if err != nil {
		return nil, err
	}
	return c.CheckDomain(ctx, id, a.Domain)
}

func deleteDomain(ctx context.Context, c *api.Client, a *deleteDomainArgs) (any, error) {
	id, err := c.FindDeployment(ctx, a.Deployment)
	if err != nil {
		return nil, err
	}
	if err := c.RemoveDomain(ctx, id, a.Domain); err != nil {
		return nil, err
	}
	return map[string]any{"deployment": id, "domain": strings.ToLower(strings.TrimSuffix(strings.TrimSpace(a.Domain), ".")), "removed": true}, nil
}
