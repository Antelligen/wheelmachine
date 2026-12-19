package fakeapi

import (
	"net/http"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A deployment's own domains, as the API answers them: added with the records to make, and found - both records, and
// the domain active - at the first check once DomainsFound is set.

// DomainsFound makes a check find a domain's records, and the domain active.
func (s *Server) DomainsFound(found bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.domainsFound = found
}

func (s *Server) domainRoutes(mux *http.ServeMux) {
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /v1/deployments/{deployment_id}/domains":                 s.listDomains,
		"POST /v1/deployments/{deployment_id}/domains":                s.addDomain,
		"POST /v1/deployments/{deployment_id}/domains/{domain}/check": s.checkDomain,
		"DELETE /v1/deployments/{deployment_id}/domains/{domain}":     s.removeDomain,
	} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			s.mu.Lock()
			closed := s.Deploy.Closed
			s.mu.Unlock()
			if closed {
				refuse(w, r, Refusal{Status: 501, Code: "not_open", Detail: "Deploy is not open yet"})
				return
			}
			if s.held(w, r, pattern) {
				return
			}
			fn(w, r)
		})
	}
}

// The domain a route names, on the deployment it names, or -1 once it is answered. The caller holds s.mu.
func (s *Server) domainAt(w http.ResponseWriter, r *http.Request, d *api.Deployment) int {
	name := strings.ToLower(r.PathValue("domain"))
	for i, x := range s.domains[d.ID] {
		if x.Name == name {
			return i
		}
	}
	refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such domain on this deployment"})
	return -1
}

func (s *Server) listDomains(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	out := append([]api.Domain{}, s.domains[d.ID]...)
	reply(w, 200, map[string]any{"object": "list", "data": out, "next": nil})
}

func (s *Server) addDomain(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &body, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(body.Name)), ".")
	if !strings.Contains(name, ".") || strings.ContainsAny(name, " /*") {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "a domain is a name such as shop.example.com"})
		return
	}
	if s.domains == nil {
		s.domains = map[string][]api.Domain{}
	}
	for _, list := range s.domains {
		for _, x := range list {
			if x.Name == name {
				refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "this account has " + name + " on a deployment already: take it off there first"})
				return
			}
		}
	}
	x := api.Domain{Object: "deployment_domain", Name: name, Deployment: d.ID, State: api.DomainWaiting, URL: "https://" + name,
		Records: []api.DomainRecord{{Type: "CNAME", Name: name, Value: "domains.run.wheelmachine.ai"},
			{Type: "TXT", Name: "_wheelmachine." + name, Value: "wheelmachine-verify=" + strings.TrimPrefix(s.newID("tok_"), "tok_")}},
		CreatedAt: s.Now().UTC()}
	s.domains[d.ID] = append(s.domains[d.ID], x)
	reply(w, 201, x)
}

func (s *Server) checkDomain(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	i := s.domainAt(w, r, d)
	if i < 0 {
		return
	}
	x := &s.domains[d.ID][i]
	now := s.Now().UTC()
	x.CheckedAt = &now
	if s.domainsFound {
		x.Records[0].Found, x.Records[1].Found, x.State, x.VerifiedAt = true, true, api.DomainActive, &now
	}
	reply(w, 200, *x)
}

func (s *Server) removeDomain(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	i := s.domainAt(w, r, d)
	if i < 0 {
		return
	}
	s.domains[d.ID] = append(s.domains[d.ID][:i], s.domains[d.ID][i+1:]...)
	w.WriteHeader(204)
}
