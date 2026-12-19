package api

import (
	"context"
	"net/http"
)

// What each product lets agents do in the account, for an agent to read before it acts: for each product, whether this key
// reaches it, the product's own scopes and its rules - what each does, the scope it asks, and how an agent's call of it goes as
// nobody set otherwise (AgentsAlone, AgentsAsk or AgentsNever). A product the key reaches none of is named, and nothing more is
// said of it. Deploy's says too what this account lets agents do there by itself, rule by rule, as GetDeployRules answers it,
// in the words the dashboard shows a person them in.

// Rules is every product's rules, in the order the API gives them each time.
type Rules struct {
	Object   string         `json:"object"`
	Products []ProductRules `json:"products"`
}

// ProductRules is one product's: with Reached false, nothing more. Scopes are left out of a product that has none of its own.
type ProductRules struct {
	Product string   `json:"product"`
	Reached bool     `json:"reached"`
	Scopes  []string `json:"scopes,omitempty"`
	Rules   []Rule   `json:"rules,omitempty"`
	// Deploy's alone: each of its rules for agents in the dashboard's words, Alone, Ask me or Never
	Settings *DeployRuleSet `json:"settings,omitempty"`
}

// Rule is one thing a product does.
type Rule struct {
	ID   string `json:"id"`
	Does string `json:"does"`
	// the scope it asks first, "" where it asks none; and those some of its calls ask after it
	Scope string   `json:"scope,omitempty"`
	Also  []string `json:"also,omitempty"`
	// the scopes any one of which does instead of Scope
	Or []string `json:"or,omitempty"`
	// how an agent's call of it goes as nobody set otherwise, and whether that is decided at each call, by what the call is
	// done to - on Deploy, by which of Settings it meets
	Agents         string    `json:"agents"`
	DecidedPerCall bool      `json:"decided_per_call"`
	Undo           *RuleUndo `json:"undo,omitempty"`
	// what a plan may hold back of it, said once plans are open
	Plan []string `json:"plan,omitempty"`
	// refused while the account cannot spend
	Spends bool `json:"spends,omitempty"`
}

// RuleUndo is the rule that undoes a rule, by its ID, and how long it can.
type RuleUndo struct {
	By    string `json:"by"`
	Lasts string `json:"lasts"`
}

// GetRules is what each product lets agents do in the key's account.
func (c *Client) GetRules(ctx context.Context) (*Rules, error) {
	var out Rules
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/rules", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
