package fakeapi

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A deploy project's variables, as the API answers them: each deployment's by name - a plain value, the secret of the same
// name, or the address of a deployment of the same environment - changed only as changes that wait for Deploy (deploy_changes.go, kind var), each
// applied as the run that deploys it goes live.

var varName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)

// What a variable is, as a change says it: {"value": ...}, {"from_secrets": true} or {"set_by": ...}.
type varIs map[string]any

func varSame(a, b varIs) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

// A change's before or after as a variable: nil for none.
func varOf(v any) varIs {
	switch x := v.(type) {
	case varIs:
		return x
	case map[string]any:
		return varIs(x)
	}
	return nil
}

// A deployment's variable once every change of it is deployed: nil for none. The caller holds s.mu.
func (s *Server) varNext(d *api.Deployment, name string) varIs {
	for i := len(s.Deploy.changes) - 1; i >= 0; i-- {
		if x := s.Deploy.changes[i]; x.Service == d.ID && x.Kind == "var" && text(x.Field) == name {
			return varOf(x.After)
		}
	}
	return s.Deploy.vars[d.ID][name]
}

// The project's deployments in an environment (Production, if none is named), or nil once the route is answered. The caller
// holds s.mu.
func (s *Server) varsAt(w http.ResponseWriter, r *http.Request, env string) []*api.Deployment {
	ds := s.deployProjectAt(w, r)
	if ds == nil {
		return nil
	}
	var out []*api.Deployment
	for _, d := range ds {
		s.settleChanges(d)
		if env == "" && d.Kind == "production" || env != "" && text(d.Environment) == env {
			out = append(out, d)
		}
	}
	return out
}

// The variable staged for a deployment as `after` says (nil: removed), or its change taken back where that is what is live.
// The caller holds s.mu.
func (s *Server) stageVar(d *api.Deployment, name string, after varIs) {
	before := s.Deploy.vars[d.ID][name]
	if before == nil && after == nil || before != nil && after != nil && varSame(before, after) {
		s.dropChange(d, "var", name)
		return
	}
	words := "Variable " + name + " is added"
	switch {
	case after == nil:
		words = "Variable " + name + " is removed"
	case before != nil:
		words = "Variable " + name + " changes"
	}
	var b, a any
	if before != nil {
		b = before
	}
	if after != nil {
		a = after
	}
	s.keepChange(d, "var", name, b, a, words)
}

// A change of a variable gone live, applied to its deployment. The caller holds s.mu.
func (s *Server) applyVar(d *api.Deployment, x *api.DeployChange) {
	if s.Deploy.vars == nil {
		s.Deploy.vars = map[string]map[string]varIs{}
	}
	if s.Deploy.vars[d.ID] == nil {
		s.Deploy.vars[d.ID] = map[string]varIs{}
	}
	if after := varOf(x.After); after != nil {
		s.Deploy.vars[d.ID][text(x.Field)] = after
	} else {
		delete(s.Deploy.vars[d.ID], text(x.Field))
	}
}

// The variables' changes, of the deployments given. The caller holds s.mu.
func (s *Server) varChanges(w http.ResponseWriter, ds []*api.Deployment, name string) {
	reply(w, 200, map[string]any{"object": "list", "data": s.changesOf(func(x *api.DeployChange) bool {
		return x.Kind == "var" && text(x.Field) == name && slices.ContainsFunc(ds, func(d *api.Deployment) bool { return d.ID == x.Service })
	}), "next": nil})
}

func (s *Server) listDeployVars(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ds := s.varsAt(w, r, r.URL.Query().Get("environment"))
	if ds == nil {
		return
	}
	rows := map[string]*api.DeployVar{}
	var keys []string
	for _, d := range ds {
		names := map[string]bool{}
		for name := range s.Deploy.vars[d.ID] {
			names[name] = true
		}
		for _, x := range s.Deploy.changes {
			if x.Service == d.ID && x.Kind == "var" {
				names[text(x.Field)] = true
			}
		}
		for name := range names {
			live, next := s.Deploy.vars[d.ID][name], s.varNext(d, name)
			is, kind := next, ""
			switch {
			case next == nil:
				is, kind = live, "remove"
			case live == nil:
				kind = "add"
			case !varSame(live, next):
				kind = "change"
			}
			raw, _ := json.Marshal(is)
			key := name + " " + string(raw) + " " + kind
			v, ok := rows[key]
			if !ok {
				v = &api.DeployVar{Object: "deploy_var", Name: name, Environment: text(d.Environment), UsedBy: []string{}, References: []string{}}
				switch {
				case is["from_secrets"] == true:
					v.Secret, v.FromSecrets = true, true
				case is["set_by"] != nil:
					v.SetBy = api.Ptr(is["set_by"].(string))
				default:
					value, _ := is["value"].(string)
					v.Value = &value
					// (a value that names another service, with what it comes to now: deploy_services.go)
					v.References, v.Resolved = s.resolvedOf(ds, value)
				}
				if kind != "" {
					v.Change = &api.DeployVarChange{Kind: kind, State: "waiting", Changes: []string{}}
				}
				rows[key] = v
				keys = append(keys, key)
			}
			v.UsedBy = append(v.UsedBy, d.ID)
			if v.Change != nil {
				for _, x := range s.Deploy.changes {
					if x.Service == d.ID && x.Kind == "var" && text(x.Field) == name {
						v.Change.Changes = append(v.Change.Changes, x.ID)
						if x.Run != nil {
							v.Change.State = "deploying"
						}
					}
				}
			}
		}
	}
	sort.Strings(keys)
	out := []api.DeployVar{}
	for _, key := range keys {
		out = append(out, *rows[key])
	}
	reply(w, 200, map[string]any{"object": "list", "data": out, "next": nil})
}

// What a call asks a variable to be: nil, with nothing answered, where it asks nothing of that; false once it is refused.
func varAsked(w http.ResponseWriter, r *http.Request, in api.DeployVarSet) (varIs, bool) {
	var out varIs
	n := 0
	if in.Value != nil {
		out, n = varIs{"value": *in.Value}, n+1
	}
	if in.FromSecrets {
		out, n = varIs{"from_secrets": true}, n+1
	}
	if in.SetBy != "" {
		out, n = varIs{"set_by": in.SetBy}, n+1
	}
	if n > 1 {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "give one of value, from_secrets or set_by"})
		return nil, false
	}
	return out, true
}

func (s *Server) addDeployVar(w http.ResponseWriter, r *http.Request) {
	var in api.DeployVarSet
	if !decode(w, r, &in, false) {
		return
	}
	is, ok := varAsked(w, r, in)
	switch {
	case !ok:
		return
	case !varName.MatchString(in.Name):
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "a variable's name is capitals, digits and _, not beginning with a digit, at most 64: API_URL"})
		return
	case is == nil:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "give its value, or from_secrets: true, or set_by"})
		return
	case len(in.UsedBy) == 0:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "used_by names the services that get it, by their ids: at least one"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ds := s.varsAt(w, r, in.Environment)
	if ds == nil {
		return
	}
	var to []*api.Deployment
	for _, id := range in.UsedBy {
		at := slices.IndexFunc(ds, func(d *api.Deployment) bool { return d.ID == id })
		if at < 0 {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such service in this environment: " + id})
			return
		}
		to = append(to, ds[at])
	}
	if why := refRefused(ds, is); why != "" {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: why})
		return
	}
	for _, d := range to {
		s.stageVar(d, in.Name, is)
	}
	s.varChanges(w, ds, in.Name)
}

// What the API refuses of a plain value as it is staged, in its words: one naming a service its environment does not have.
// (A variable that service lacks, a secret, and a value that leads back to itself it refuses too; here none is.)
func refRefused(ds []*api.Deployment, is varIs) string {
	value, plain := is["value"].(string)
	if !plain {
		return ""
	}
	for _, raw := range varRef.FindAllString(value, -1) {
		inner := strings.TrimSpace(raw[3 : len(raw)-2])
		service := strings.TrimSpace(inner[:max(strings.LastIndexByte(inner, '.'), 0)])
		if !slices.ContainsFunc(ds, func(d *api.Deployment) bool { return d.Name == service }) {
			return "no service of this environment is called " + service
		}
	}
	return ""
}

func (s *Server) changeDeployVar(w http.ResponseWriter, r *http.Request) {
	var in api.DeployVarSet
	if !decode(w, r, &in, false) {
		return
	}
	is, ok := varAsked(w, r, in)
	if !ok {
		return
	}
	name := r.PathValue("name")
	s.mu.Lock()
	defer s.mu.Unlock()
	ds := s.varsAt(w, r, in.Environment)
	if ds == nil {
		return
	}
	var holders []*api.Deployment
	for _, d := range ds {
		if s.varNext(d, name) != nil {
			holders = append(holders, d)
		}
	}
	if len(holders) == 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such variable: add it first"})
		return
	}
	if is == nil {
		is = s.varNext(holders[0], name)
	}
	if why := refRefused(ds, is); why != "" {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: why})
		return
	}
	targets := holders
	if len(in.UsedBy) > 0 {
		targets = nil
		for _, d := range ds {
			if slices.Contains(in.UsedBy, d.ID) {
				targets = append(targets, d)
			}
		}
	}
	for _, d := range holders {
		if !slices.Contains(targets, d) {
			s.stageVar(d, name, nil)
		}
	}
	for _, d := range targets {
		s.stageVar(d, name, is)
	}
	s.varChanges(w, ds, name)
}

func (s *Server) removeDeployVar(w http.ResponseWriter, r *http.Request) {
	name, only := r.PathValue("name"), r.URL.Query().Get("service")
	s.mu.Lock()
	defer s.mu.Unlock()
	ds := s.varsAt(w, r, r.URL.Query().Get("environment"))
	if ds == nil {
		return
	}
	n := 0
	for _, d := range ds {
		if s.varNext(d, name) != nil && (only == "" || d.ID == only) {
			s.stageVar(d, name, nil)
			n++
		}
	}
	if n == 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such variable"})
		return
	}
	s.varChanges(w, ds, name)
}
