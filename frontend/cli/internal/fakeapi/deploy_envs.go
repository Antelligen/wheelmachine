package fakeapi

import (
	"net/http"
	"regexp"
	"slices"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A project's environments, as the API answers them: its Production with the services of it, and each copy made of it, with a
// copy of each of its services deployed at once from what is live there, nothing built - its first app at an address of its
// own, its name's and its project's.

var (
	envNameShape   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	envPreviewName = regexp.MustCompile(`^pr-[0-9]+$`)
)

// A project's environments, Production first, each with the services of it, and the project. False for none. The caller holds
// s.mu.
func (s *Server) envsOf(id string) ([]api.DeployEnvironment, projectHere, bool) {
	view, ok := s.projectView(id, true)
	if !ok {
		return nil, projectHere{}, false
	}
	p, _ := s.projectHereAt(id)
	out := []api.DeployEnvironment{}
	for _, e := range view.Environments {
		e.Services, e.Address = []string{}, view.Address
		for _, d := range p.inProduction {
			e.Services = append(e.Services, d.ID)
		}
		out = append(out, e)
	}
	for _, e := range s.Deploy.envs[id] {
		e.Services = []string{}
		for _, d := range p.services {
			if text(d.Environment) == e.ID {
				e.Services = append(e.Services, d.ID)
			}
		}
		out = append(out, e)
	}
	return out, p, true
}

func noSuchEnv(w http.ResponseWriter, r *http.Request) {
	refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such environment in this project"})
}

func (s *Server) listDeployEnvs(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	envs, _, ok := s.envsOf(r.PathValue("deploy_project_id"))
	if !ok {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
		return
	}
	reply(w, 200, map[string]any{"object": "list", "data": envs, "next": nil})
}

func (s *Server) getDeployEnv(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	envs, _, ok := s.envsOf(r.PathValue("deploy_project_id"))
	if !ok {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
		return
	}
	if at := slices.IndexFunc(envs, func(e api.DeployEnvironment) bool { return e.ID == r.PathValue("environment_id") }); at >= 0 {
		reply(w, 200, envs[at])
		return
	}
	noSuchEnv(w, r)
}

// A copy made of Production, or of the environment `from` names, refused as the API refuses one.
func (s *Server) createDeployEnv(w http.ResponseWriter, r *http.Request) {
	var in api.DeployEnvironmentCreate
	if !decode(w, r, &in, false) {
		return
	}
	name := strings.TrimSpace(in.Name)
	switch {
	case name == "" || len(name) > 20 || !envNameShape.MatchString(name):
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "Name it: small letters, digits and single dashes, at most 20, such as staging."})
		return
	case envPreviewName.MatchString(name):
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "Names such as " + name + " are for pull requests' previews: give it another."})
		return
	case in.From != "" && !strings.HasPrefix(in.From, "den_"):
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "from is an environment of the project, by its id (den_...)"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("deploy_project_id")
	envs, p, ok := s.envsOf(id)
	if !ok {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
		return
	}
	at := 0
	if in.From != "" {
		if at = slices.IndexFunc(envs, func(e api.DeployEnvironment) bool { return e.ID == in.From }); at < 0 {
			noSuchEnv(w, r)
			return
		}
	}
	from := envs[at]
	called := from.Name
	if from.Kind == "production" {
		called = "Production"
	}
	switch {
	case from.Kind == "preview":
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "A preview follows its pull request and isn't copied: copy Production or another environment."})
		return
	case slices.ContainsFunc(envs, func(e api.DeployEnvironment) bool { return e.Name == name }):
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "This project has an environment called " + name + " already."})
		return
	case len(from.Services) == 0:
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: called + " has no services yet: add one, then copy it."})
		return
	}
	now := s.Now().UTC()
	e := api.DeployEnvironment{Object: "deploy_environment", ID: s.newID("den_"), Name: name, Kind: "copy", From: api.Ptr(from.ID),
		Address: api.Ptr("https://" + name + "-" + p.name + ".run.wheelmachine.ai"), Services: []string{}, CreatedAt: now}
	// each service of it copied, the oldest first - its first app the copy's first, at the copy's address - and deployed from
	// what is live there; one with nothing live waits for Deploy, as a service added does
	first := true
	for _, sid := range from.Services {
		src := s.Deploy.list[slices.IndexFunc(s.Deploy.list, func(d *api.Deployment) bool { return d.ID == sid })]
		c := *src
		c.ID, c.Kind, c.Environment, c.URL, c.LiveRun, c.LiveAt, c.Run = s.newID("dep_"), "copy", api.Ptr(e.ID), nil, nil, nil, nil
		c.CreatedAt, c.UpdatedAt = now, now
		if c.RunsAs == "" || c.RunsAs == api.DeployRunsApp {
			s.Deploy.addresses[c.ID] = serviceAddress(c.Name, name+"-"+p.name)
			if first {
				s.Deploy.addresses[c.ID], first = *e.Address, false
			}
		}
		if src.LiveRun == nil {
			c.State = api.DeployWaitingForDeploy
		} else {
			c.State = api.DeployBuilding
			s.beginDeployRun(&c, "copy", deployRunSteps[0])
		}
		s.Deploy.list = append(s.Deploy.list, &c)
		e.Services = append(e.Services, c.ID)
	}
	if s.Deploy.envs == nil {
		s.Deploy.envs = map[string][]api.DeployEnvironment{}
	}
	kept := e
	kept.Services = nil
	s.Deploy.envs[id] = append(s.Deploy.envs[id], kept)
	w.Header().Set("Location", "/v1/deploy/projects/"+id+"/environments/"+e.ID)
	reply(w, 201, e)
}

// An environment but Production deleted, with every service of it.
func (s *Server) deleteDeployEnv(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, env := r.PathValue("deploy_project_id"), r.PathValue("environment_id")
	envs, p, ok := s.envsOf(id)
	if !ok {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
		return
	}
	at := slices.IndexFunc(envs, func(e api.DeployEnvironment) bool { return e.ID == env })
	switch {
	case at < 0:
		noSuchEnv(w, r)
		return
	case envs[at].Kind == "production":
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "Production can't be deleted: delete the project instead."})
		return
	}
	for _, d := range p.services {
		if text(d.Environment) == env {
			s.serviceGone(d)
		}
	}
	s.Deploy.envs[id] = slices.DeleteFunc(s.Deploy.envs[id], func(e api.DeployEnvironment) bool { return e.ID == env })
	w.WriteHeader(204)
}
