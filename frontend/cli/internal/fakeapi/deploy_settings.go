package fakeapi

import (
	"net/http"
	"slices"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A deploy project's settings, as the API answers them: its protection, kept here by project - off, at 600 a minute from
// one address once on, nothing slowed, until it is changed - and pushes and previews, its deployment's own. And its alerts, kept
// here by project too: all on, sent to the person behind the key (youEmail) until they are set, and only ever to an
// address of someone here - that one, or one of the organisation's people.

// The address the person behind the stand-in's key signs in with: where a project's alerts go until they are set.
const youEmail = "you@example.com"

func (s *Server) deploySettingsRoutes(mux *http.ServeMux) {
	// (each answered as Deploy's other routes are: refused while Deploy is closed, and a write held as an agent's call -
	// deployments.go)
	route := func(pattern string, fn func(http.ResponseWriter, *http.Request)) {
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
	route("PATCH /v1/deploy/projects/{deploy_project_id}", s.updateDeployProject)
	route("GET /v1/deploy/projects/{deploy_project_id}/alerts", s.getDeployAlerts)
	route("PUT /v1/deploy/projects/{deploy_project_id}/alerts", s.setDeployAlerts)
	route("GET /v1/deploy/projects/{deploy_project_id}/chats", s.listDeployChats)
	route("POST /v1/deploy/projects/{deploy_project_id}/chats", s.addDeployChat)
	route("PATCH /v1/deploy/projects/{deploy_project_id}/chats/{chat_id}", s.changeDeployChat)
	route("DELETE /v1/deploy/projects/{deploy_project_id}/chats/{chat_id}", s.removeDeployChat)
	route("POST /v1/deploy/projects/{deploy_project_id}/chats/{chat_id}/test", s.testDeployChat)
}

// Whether a project is here, and whether something is deployed in it: a deployment's, or one made alone, empty. The caller
// holds s.mu.
func (s *Server) deployProjectHere(id string) (here, served bool) {
	if slices.ContainsFunc(s.Deploy.list, func(d *api.Deployment) bool { return text(d.DeployProject) == id }) {
		return true, true
	}
	return slices.ContainsFunc(s.Deploy.alone, func(p *api.DeployProject) bool { return p.ID == id }), false
}

// A project's alerts as they are now. The caller holds s.mu.
func (s *Server) alertsOf(id string) api.DeployAlerts {
	a, ok := s.alerts[id]
	if !ok {
		a = api.DeployAlerts{Object: "deploy_alerts", Alerts: api.DeployAlertSwitches{Crash: true, DeployFails: true, Busy: true, Errors: true, AgentAsks: true},
			SendTo: []api.DeployAlertTo{{Kind: "email", To: youEmail, On: true}}}
	}
	a.SendTo = slices.Clone(a.SendTo)
	return a
}

func (s *Server) getDeployAlerts(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("deploy_project_id")
	if here, _ := s.deployProjectHere(id); !here {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
		return
	}
	reply(w, 200, s.alertsOf(id))
}

func (s *Server) setDeployAlerts(w http.ResponseWriter, r *http.Request) {
	var in api.DeployAlertsChange
	if !decode(w, r, &in, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("deploy_project_id")
	bad := func(detail string) { refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: detail}) }
	here, served := s.deployProjectHere(id)
	switch {
	case !here:
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
		return
	case !served:
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "this project has no service yet: its settings can be changed once something is deployed in it"})
		return
	case in.Alerts == nil && in.SendTo == nil:
		bad("say what to change: alerts, send_to or both")
		return
	case in.SendTo != nil && len(*in.SendTo) > 20:
		bad("send_to holds at most 20 addresses")
		return
	}
	a := s.alertsOf(id)
	if x := in.Alerts; x != nil {
		for to, said := range map[*bool]*bool{&a.Alerts.Crash: x.Crash, &a.Alerts.DeployFails: x.DeployFails, &a.Alerts.Busy: x.Busy,
			&a.Alerts.Errors: x.Errors, &a.Alerts.AgentAsks: x.AgentAsks, &a.Alerts.JobFails: x.JobFails, &a.Alerts.ScalingHeld: x.ScalingHeld} {
			if said != nil {
				*to = *said
			}
		}
	}
	if in.SendTo != nil {
		sent := []api.DeployAlertTo{}
		for _, x := range *in.SendTo {
			to := strings.ToLower(strings.TrimSpace(x.To))
			switch {
			case x.Kind != "email":
				bad("alerts go by e-mail alone for now: kind is email")
				return
			case to != youEmail && !slices.ContainsFunc(s.People, func(p Person) bool { return strings.EqualFold(p.Email, to) }):
				bad(to + " is not the e-mail of someone here who sees this project: alerts go only to the people of this account, at the address they sign in with")
				return
			case slices.ContainsFunc(sent, func(y api.DeployAlertTo) bool { return y.To == to }):
				bad(to + " is in send_to twice")
				return
			}
			sent = append(sent, api.DeployAlertTo{Kind: "email", To: to, On: x.On})
		}
		a.SendTo = sent
	}
	if s.alerts == nil {
		s.alerts = map[string]api.DeployAlerts{}
	}
	s.alerts[id] = a
	reply(w, 200, s.alertsOf(id))
}

// A project's settings put on it, as one project alone is answered. The caller holds s.mu.
func (s *Server) deploySettings(p *api.DeployProject, d *api.Deployment) {
	pr, ok := s.protection[p.ID]
	if !ok {
		pr = api.DeployProtection{On: false, PerMinute: 600}
	}
	p.Protection = &pr
	p.Pushes = &api.DeployPushes{DeployOnPush: d.PushDeploys, Previews: d.Previews}
}

func (s *Server) updateDeployProject(w http.ResponseWriter, r *http.Request) {
	var in api.DeployProjectChange
	if !decode(w, r, &in, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// (its front service: the first of it, whose project it is answered as)
	var d *api.Deployment
	for _, x := range s.Deploy.list {
		if text(x.DeployProject) == r.PathValue("deploy_project_id") {
			d = x
			break
		}
	}
	bad := func(detail string) { refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: detail}) }
	switch {
	case d == nil:
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
		return
	case in.Protection == nil && in.Pushes == nil:
		bad("say what to change: protection, pushes or both")
		return
	case in.Protection != nil && in.Protection.PerMinute != nil && (*in.Protection.PerMinute < 100 || *in.Protection.PerMinute > 10000 ||
		*in.Protection.PerMinute%100 != 0):
		bad("per_minute is how many requests a minute one address may make: 100 to 10,000, in steps of 100")
		return
	case in.Pushes != nil && in.Pushes.DeployOnPush != nil && *in.Pushes.DeployOnPush && d.Source.Kind != "repo":
		bad("deploy_on_push is for a service deployed from a repository on GitHub, GitLab or Bitbucket: this project has none")
		return
	case in.Pushes != nil && in.Pushes.Previews != nil && *in.Pushes.Previews && (d.Source.Kind != "repo" || or(d.RunsAs, api.DeployRunsApp) != api.DeployRunsApp):
		bad("previews are for an app deployed from a repository on GitHub or Bitbucket: this project has none")
		return
	}
	p := deployProjectOf(d, true)
	s.deploySettings(&p, d)
	if x := in.Protection; x != nil {
		if x.On != nil {
			p.Protection.On = *x.On
		}
		if x.PerMinute != nil {
			p.Protection.PerMinute = *x.PerMinute
		}
		if x.UnderAttack != nil {
			p.Protection.UnderAttack = *x.UnderAttack
		}
		if s.protection == nil {
			s.protection = map[string]api.DeployProtection{}
		}
		s.protection[p.ID] = *p.Protection
	}
	if x := in.Pushes; x != nil && d.Source.Kind == "repo" {
		if x.DeployOnPush != nil {
			d.PushDeploys = *x.DeployOnPush
		}
		if x.Previews != nil {
			d.Previews = *x.Previews
		}
	}
	p = deployProjectOf(d, true)
	s.deploySettings(&p, d)
	reply(w, 200, p)
}
