package api

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// A deployment's own domains: shop.example.com showing what the deployment's address shows, once two records in the
// domain's DNS say it is yours and point it here.

// The states a domain is in.
const (
	DomainWaiting = "waiting" // for its records
	DomainIssuing = "issuing" // both found, its certificate on its way
	DomainActive  = "active"  // it shows the app
)

// Domain is one of a deployment's own domains, with the records to make in its DNS.
type Domain struct {
	Object     string         `json:"object"`
	Name       string         `json:"name"`
	Deployment string         `json:"deployment"`
	State      string         `json:"state"`
	URL        string         `json:"url"`
	Records    []DomainRecord `json:"records"`
	Note       *string        `json:"note"`
	CheckedAt  *time.Time     `json:"checked_at"`
	VerifiedAt *time.Time     `json:"verified_at"`
	CreatedAt  time.Time      `json:"created_at"`
}

// DomainRecord is a record to make in a domain's DNS, and whether its last check found it.
type DomainRecord struct {
	Type  string `json:"type"` // CNAME or TXT
	Name  string `json:"name"`
	Value string `json:"value"`
	Found bool   `json:"found"`
}

func domainsPath(deployment string) (string, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return "", err
	}
	return "/v1/deployments/" + id + "/domains", nil
}

func domainPath(deployment, name string) (string, error) {
	base, err := domainsPath(deployment)
	if err != nil {
		return "", err
	}
	n, err := segment("domain", strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), ".")))
	if err != nil {
		return "", err
	}
	return base + "/" + n, nil
}

// ListDomains gives a deployment's own domains, the first added first.
func (c *Client) ListDomains(ctx context.Context, deployment string) ([]Domain, error) {
	path, err := domainsPath(deployment)
	if err != nil {
		return nil, err
	}
	var out Page[Domain]
	if err := c.decode(ctx, call{method: http.MethodGet, path: path, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// AddDomain adds a domain to a deployment, and gives the two records to make in its DNS.
func (c *Client) AddDomain(ctx context.Context, deployment, name string) (*Domain, error) {
	path, err := domainsPath(deployment)
	if err != nil {
		return nil, err
	}
	var out Domain
	in := map[string]string{"name": name}
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: path, in: in, create: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CheckDomain checks a domain's records now, and gives the domain as the check left it.
func (c *Client) CheckDomain(ctx context.Context, deployment, name string) (*Domain, error) {
	path, err := domainPath(deployment, name)
	if err != nil {
		return nil, err
	}
	var out Domain
	if err := c.decode(ctx, call{method: http.MethodPost, path: path + "/check", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RemoveDomain takes a domain off a deployment.
func (c *Client) RemoveDomain(ctx context.Context, deployment, name string) error {
	path, err := domainPath(deployment, name)
	if err != nil {
		return err
	}
	return c.decodeHeld(ctx, call{method: http.MethodDelete, path: path, timeout: callTimeout}, nil)
}
