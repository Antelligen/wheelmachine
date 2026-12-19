package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// What agents may do on Deploy by themselves: a rule for each kind of call, each Alone (the call is made), Ask me (nothing is
// done yet: the call is kept as a request a person approves or declines, signed in to the dashboard, and it runs out in a day)
// or Never (the call is refused). An agent's call is one made through the hosted MCP server (api.wheelmachine.ai/mcp), signed in
// or with a key given to it, or one this client marks as an agent's (WithAgentMark), as wm-mcp marks every call; a key used as wm
// and the libraries use one - this client's, unmarked - acts as its person and meets no rule.

// The rules, and what each may be.
const (
	DeployRulePreview  = "preview"  // deploying to a preview: its changes, redeploys, files, webhook token and domains, and deleting it
	DeployRuleProd     = "prod"     // changing a service or its variables, redeploying it, its files, webhook and domains, its project's settings, Deploy
	DeployRuleRollback = "rollback" // rolling a service back
	DeployRuleScale    = "scale"    // setting how a service scales: its fewest and most instances, and its budget
	DeployRuleLimit    = "limit"    // raising a limit: a higher budget for scaling, or a higher fewest
	DeployRuleServices = "services" // a new service, project or copy of an environment, or a service's removal waiting for Deploy
	DeployRuleDelete   = "delete"   // deleting for good: a service, its disk, an environment with its services, or a project whole
	DeployRuleTerminal = "terminal" // opening a terminal inside a service: alone or never alone, never until it is set

	AgentsAlone = "alone"
	AgentsAsk   = "ask"
	AgentsNever = "never"
)

// DeployRuleNames lists the rules in the order the API shows them.
var DeployRuleNames = []string{DeployRulePreview, DeployRuleProd, DeployRuleRollback, DeployRuleScale, DeployRuleLimit, DeployRuleServices,
	DeployRuleDelete, DeployRuleTerminal}

// DeployRules is what agents may do on Deploy by themselves in the account. They are set signed in to the dashboard.
type DeployRules struct {
	Object string        `json:"object"`
	Rules  DeployRuleSet `json:"rules"`
}

// DeployRuleSet is each rule's value: alone, ask or never.
type DeployRuleSet struct {
	Preview  string `json:"preview"`
	Prod     string `json:"prod"`
	Rollback string `json:"rollback"`
	Scale    string `json:"scale"`
	Limit    string `json:"limit"`
	Services string `json:"services"`
	Delete   string `json:"delete"`
	Terminal string `json:"terminal"`
}

// Of is a rule's value by its name, "" for one that is not a rule.
func (s DeployRuleSet) Of(rule string) string {
	switch rule {
	case DeployRulePreview:
		return s.Preview
	case DeployRuleProd:
		return s.Prod
	case DeployRuleRollback:
		return s.Rollback
	case DeployRuleScale:
		return s.Scale
	case DeployRuleLimit:
		return s.Limit
	case DeployRuleServices:
		return s.Services
	case DeployRuleDelete:
		return s.Delete
	case DeployRuleTerminal:
		return s.Terminal
	}
	return ""
}

// GetDeployRules is what agents may do on Deploy by themselves in the key's account.
func (c *Client) GetDeployRules(ctx context.Context) (*DeployRules, error) {
	var out DeployRules
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/rules", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// WaitingForApproval is a call on Deploy that its person's rules make an agent ask first: nothing is done yet. Request is the call
// as it waits (kind deploy), which a person approves or declines signed in to the dashboard; it runs out in a day. A key used as
// wm and the libraries use one acts as its person and is never answered so - only an agent's call is: one made through the hosted
// MCP server (api.wheelmachine.ai/mcp), or one this client marks (WithAgentMark), as wm-mcp's are - but the write methods of
// Deploy return it all the same should the API answer one.
type WaitingForApproval struct {
	Request *Request
}

func (e *WaitingForApproval) Error() string {
	return "waiting for your approval: request " + e.Request.ID
}

// decodeHeld makes a write call of Deploy's as decode does, and returns a *WaitingForApproval in place of its answer when the API
// answers 202 with a request.
func (c *Client) decodeHeld(ctx context.Context, cl call, out any) error {
	res, err := c.do(ctx, cl)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusAccepted {
		raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if err != nil {
			return fmt.Errorf("the API's answer could not be read (request %s): %w", res.Header.Get("X-Request-Id"), err)
		}
		var head struct {
			Object string `json:"object"`
		}
		if json.Unmarshal(raw, &head) == nil && head.Object == "request" {
			var q Request
			if err := json.Unmarshal(raw, &q); err != nil {
				return fmt.Errorf("the API's answer could not be read (request %s): %w", res.Header.Get("X-Request-Id"), err)
			}
			return &WaitingForApproval{Request: &q}
		}
		res.Body = io.NopCloser(bytes.NewReader(raw))
	}
	return readAnswer(res, out)
}
