package fakeapi

import (
	"encoding/json"
	"net/http"

	"wheelmachine/frontend/cli/api"
)

// The account's plan, as the API answers it: nothing until a test gives the stand-in one (Server.Plan) - both routes
// answer 501 not_open then, as the API does until plans are open.

// planBrief is a plan in short, as /v1/me says it: nil for an account with none.
func planBrief(p *api.Plan) *api.PlanBrief {
	if p == nil || p.Plan == nil {
		return nil
	}
	out := &api.PlanBrief{ID: *p.Plan}
	if p.Name != nil {
		out.Name = *p.Name
	}
	if p.State != nil {
		out.State = *p.State
	}
	if p.Period != nil && out.State == api.PlanActive {
		out.PeriodEnd = &p.Period.End
	}
	if p.Included != nil {
		out.IncludedLeft = &p.Included.Left
	}
	if p.Extra != nil {
		out.ExtraUsed, out.ExtraLimit = &p.Extra.Used, p.Extra.Limit
	}
	return out
}

func (s *Server) plan(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	p := s.Plan
	s.mu.Unlock()
	if p == nil {
		refuse(w, r, Refusal{Status: 501, Code: "not_open", Detail: "Plans are not open yet"})
		return
	}
	out := *p
	out.Object = "billing_plan"
	if out.Account == "" {
		out.Account = s.Account
	}
	reply(w, 200, out)
}

// setPlanLimit sets the plan's spending limit as the API does: a number of 0 or more, or null for the plan's own - the
// plan's price - and a free trial has none to set.
func (s *Server) setPlanLimit(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	open := s.Plan != nil
	s.mu.Unlock()
	if !open {
		refuse(w, r, Refusal{Status: 501, Code: "not_open", Detail: "Plans are not open yet"})
		return
	}
	var body map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not JSON"})
		return
	}
	raw, said := body["limit"]
	var limit *float64
	if said && string(raw) != "null" {
		var v float64
		if err := json.Unmarshal(raw, &v); err != nil || v < 0 {
			said = false
		}
		limit = &v
	}
	if !said || len(body) != 1 {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request",
			Detail: "say limit: the most extra usage a period may come to, 0 for never, or null for the plan's own"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.Plan
	switch {
	case p.Plan == nil:
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "This account has no plan, so it has no spending limit to set."})
		return
	case *p.Plan == api.PlanTrial:
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "A free trial never bills extra usage. Choose a plan to set a spending limit."})
		return
	case p.Extra == nil:
		p.Extra = &api.PlanExtra{}
	}
	p.Extra.LimitSet = limit != nil
	if limit == nil {
		limit = p.Price
	}
	p.Extra.Limit = limit
	p.Extra.Left = nil
	if limit != nil {
		left := max(*limit-p.Extra.Used, 0)
		p.Extra.Left = &left
	}
	out := *p
	out.Object = "billing_plan"
	if out.Account == "" {
		out.Account = s.Account
	}
	reply(w, 200, out)
}

// planInvoices answers the account's bills, the newest first, as the API does: not open while plans are not.
func (s *Server) planInvoices(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	open, bills := s.Plan != nil, append([]api.PlanInvoice{}, s.Invoices...)
	s.mu.Unlock()
	if !open {
		refuse(w, r, Refusal{Status: 501, Code: "not_open", Detail: "Plans are not open yet"})
		return
	}
	for i := range bills {
		bills[i].Object = "invoice"
	}
	reply(w, 200, map[string]any{"object": "list", "data": bills})
}
