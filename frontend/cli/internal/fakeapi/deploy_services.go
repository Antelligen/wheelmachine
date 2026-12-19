package fakeapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// Several services in one project, as the API answers them: a service added to a project (POST .../services) joins its
// Production - deployed at once where Production has none, else waiting for Deploy with a change of kind add, nothing of it
// running until Deploy begins its first run (deploy_changes.go), and deleted where that change is discarded. Each is reached
// at an address of its own: the first of a project made alone at its project's, every other at its own name and its
// project's. A plain value of a variable may name another service of its environment, ${{api.ADDRESS}}, and is listed with it
// resolved (deploy_vars.go). A template of several services makes a whole project, each service deployed at once, wired to
// the others by such values.

// The route a service is added to a project by.
const addServiceRoute = "POST /v1/deploy/projects/{deploy_project_id}/services"

// DeployAdded is what each service added to a project was added with, oldest first.
func (s *Server) DeployAdded() []api.DeployServiceCreate {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.Deploy.added)
}

// Whether a deployment is the one its project was made around, by POST /v1/deployments: here such a project's id is the
// deployment's own.
func ownProject(d *api.Deployment) bool {
	return text(d.DeployProject) == "dpj_"+strings.TrimPrefix(d.ID, "dep_")
}

// The address a deployment is reached at: a service's own, where it was given one, else its project's name's. The caller holds
// s.mu.
func (s *Server) addressOf(d *api.Deployment) string {
	if a, ok := s.Deploy.addresses[d.ID]; ok {
		return a
	}
	return nameAddress(d)
}

// A project here: one made alone, or one made around a deployment - its name, team, place, Production and address - and its
// services, the oldest first.
type projectHere struct {
	alone                  *api.DeployProject
	id, name, team         string
	env, address           string
	place                  *string
	services, inProduction []*api.Deployment
}

// The project of this id, or false for none. The caller holds s.mu.
func (s *Server) projectHereAt(id string) (projectHere, bool) {
	p := projectHere{id: id}
	for _, d := range s.Deploy.list {
		if text(d.DeployProject) == id {
			p.services = append(p.services, d)
		}
	}
	found := false
	if i := slices.IndexFunc(s.Deploy.alone, func(a *api.DeployProject) bool { return a.ID == id }); i >= 0 {
		a := s.Deploy.alone[i]
		p.alone, p.name, p.team, p.place, p.address, found = a, a.Name, a.Project, a.Place, text(a.Address), true
		if len(a.Environments) > 0 {
			p.env = a.Environments[0].ID
		}
	} else if i := slices.IndexFunc(p.services, ownProject); i >= 0 {
		d := p.services[i]
		p.name, p.team, p.place, p.address, p.env, found = d.Name, d.Project, d.Region, nameAddress(d), text(d.Environment), true
	}
	for _, d := range p.services {
		if d.Kind == "production" && text(d.Environment) == p.env {
			p.inProduction = append(p.inProduction, d)
		}
	}
	return p, found
}

// A project as the API answers it: in the list, or - whole - one alone, with its environment, its services, the instances they
// run as and its settings. False for none. The caller holds s.mu.
func (s *Server) projectView(id string, whole bool) (api.DeployProject, bool) {
	p, ok := s.projectHereAt(id)
	if !ok {
		return api.DeployProject{}, false
	}
	var out api.DeployProject
	if p.alone != nil {
		out = *p.alone
		if !whole {
			out.Environments, out.Services, out.Instances = nil, nil, nil
		}
		if len(p.services) == 0 {
			// (empty, as it was made)
			return out, true
		}
		front := p.services[0]
		out.State, out.URL = api.Ptr(front.State), front.URL
	} else {
		out = deployProjectOf(p.services[slices.IndexFunc(p.services, ownProject)], whole)
	}
	// (its newest deploy, of any of its services)
	for _, d := range p.services {
		if d.Run != nil && (out.LastDeploy == nil || !d.Run.CreatedAt.Before(out.LastDeploy.At)) {
			out.LastDeploy = &api.DeployProjectDeploy{Run: d.Run.ID, Service: d.ID, Why: d.Run.Why, State: d.Run.State, Who: fakeDeployWho, At: d.Run.CreatedAt}
		}
	}
	if whole {
		out.Services, out.Instances = []api.Deployment{}, []api.DeployInstance{}
		links := s.linksOf(p.inProduction)
		for _, d := range p.services {
			v := *d
			v.Links = links[d.ID]
			out.Services = append(out.Services, v)
			// (one that waits for Deploy, or for its code, runs nothing yet)
			if d.State != api.DeployWaitingForDeploy && d.State != api.DeployWaitingForCode {
				out.Instances = append(out.Instances, api.DeployInstance{Object: "deploy_instance", Service: d.ID, Number: 1, Kind: "first", CreatedAt: d.CreatedAt})
			}
		}
		s.deploySettings(&out, p.services[0])
	}
	return out, true
}

// Who reaches whom among a project's Production services, as the API says it of each of them whole (Deployment.Links): the
// services its variables name - an address one sets for it, and each ${{name.VARIABLE}} of a plain value - as they will be once
// what waits is deployed, by id, each once, never itself. The caller holds s.mu.
func (s *Server) linksOf(ds []*api.Deployment) map[string][]string {
	byName := map[string]string{}
	for _, d := range ds {
		byName[d.Name] = d.ID
	}
	out := map[string][]string{}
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
		var to []string
		for name := range names {
			switch is := s.varNext(d, name); {
			case is == nil, is["from_secrets"] == true:
			case is["set_by"] != nil:
				to = append(to, is["set_by"].(string))
			default:
				value, _ := is["value"].(string)
				refs, _ := s.resolvedOf(ds, value)
				for _, ref := range refs {
					to = append(to, byName[ref[:strings.LastIndexByte(ref, '.')]])
				}
			}
		}
		for _, id := range to {
			if id != "" && id != d.ID && !slices.Contains(out[d.ID], id) {
				out[d.ID] = append(out[d.ID], id)
			}
		}
		slices.Sort(out[d.ID])
	}
	return out
}

// The address of a service of a project that is not the first of its Production: its own name and its project's.
func serviceAddress(name, project string) string {
	return "https://" + strings.ToLower(name) + "-" + project + ".run.wheelmachine.ai"
}

// A folder of a repository, as a service's root is given: parts of letters, digits and . _ -, none . or .., apart by /.
var rootPart = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func rootOK(root string) bool {
	if len(root) > 200 || strings.HasPrefix(root, "/") || strings.HasSuffix(root, "/") {
		return false
	}
	for _, part := range strings.Split(root, "/") {
		if part == "." || part == ".." || !rootPart.MatchString(part) {
			return false
		}
	}
	return true
}

// What a template that opens later is refused with: its name, and why, as the list says it.
func opensLaterWords(t *api.DeployTemplate) string {
	why := text(t.OpensLater)
	if why != "" {
		why = strings.ToLower(why[:1]) + why[1:]
	}
	return t.Name + " opens later: it " + why + "."
}

// The name a service added is to have, as the API gives it: the one asked for, else its template's, else its image's, or its
// repository's or address's last part. The caller holds s.mu.
func (s *Server) serviceName(in api.DeployServiceCreate) string {
	if in.Name != "" {
		return in.Name
	}
	if in.Template != "" {
		for _, t := range s.Deploy.Templates {
			if t.ID == in.Template && t.DefaultName != nil {
				return *t.DefaultName
			}
		}
	}
	if in.Source.Image != "" {
		return api.ImageName(in.Source.Image)
	}
	return api.SourceName(in.Source.Repo, in.Source.URL)
}

// POST /v1/deploy/projects/{id}/services: a service added to the project's Production, as the API adds one - deployed at once
// where Production has none, else waiting for Deploy.
func (s *Server) addDeployService(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in api.DeployServiceCreate
	if !decode(w, r, &in, false) {
		return
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		bad := func(detail string) (int, any, *Refusal) {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: detail}
		}
		if refused := variablesRefused(in.Variables, in.Secrets); refused != nil {
			return 0, nil, refused
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p, ok := s.projectHereAt(r.PathValue("deploy_project_id"))
		if !ok {
			return 0, nil, &Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"}
		}
		root := strings.TrimSpace(in.Root)
		if root == "." {
			root = ""
		}
		switch {
		case in.Kind != "" && in.Kind != api.DeployRunsApp && in.Kind != api.DeployRunsWorker && in.Kind != api.DeployRunsJob:
			return bad("kind is app, worker or job")
		case in.Environment != "" && in.Environment != p.env:
			return bad("a service is added to Production: leave environment out")
		case in.Region != "" && in.Region != text(p.place):
			return bad("a service runs where its project runs: leave region out")
		case root != "" && !rootOK(root):
			return bad("root is a folder of the repository, such as apps/web")
		case root != "" && (in.Template != "" || in.Source.Upload):
			return bad("root is a folder of a repository: files and templates have none")
		case root != "" && in.Source.Image != "":
			return bad("root is a folder of a repository: an image has none")
		}
		src := in.Source
		kinds := 0
		for _, given := range []bool{src.Connection != "" || src.Repo != "", src.URL != "", src.Upload, src.Image != ""} {
			if given {
				kinds++
			}
		}
		// (a template of one service, as POST /v1/deployments takes one: its own files, and how it builds and starts where
		// nothing is said)
		var tpl *api.DeployTemplate
		if in.Template != "" {
			if kinds != 0 || in.Branch != "" {
				return bad("a template brings its own files: leave source and branch out")
			}
			for _, t := range s.Deploy.Templates {
				if t.ID == in.Template {
					tpl = &t
				}
			}
			switch {
			case tpl == nil:
				return bad("there is no template " + in.Template + ": GET /v1/deploy/templates lists them")
			case !tpl.Available:
				return bad(opensLaterWords(tpl))
			case len(tpl.Services) > 0:
				return bad(tpl.Name + " is a project of several services: make a project from it (POST /v1/deploy/projects)")
			}
			src.Upload, kinds = true, 1
			in.Build, in.Start = or(in.Build, text(tpl.Build)), or(in.Start, text(tpl.Start))
			if in.Port == 0 && tpl.Port != nil {
				in.Port = *tpl.Port
			}
			// (a template says how it runs)
			if made := or(text(tpl.RunsAs), api.DeployRunsApp); in.Kind != "" && in.Kind != made {
				return bad("a template says how it runs: leave kind out")
			} else {
				in.Kind = made
			}
		}
		runsAs := or(in.Kind, api.DeployRunsApp)
		switch {
		case runsAs == api.DeployRunsWorker && in.Port != 0:
			return bad("a worker has no web address: leave port out")
		case runsAs == api.DeployRunsJob && in.Port != 0:
			return bad("a scheduled job has no web address: leave port out")
		case runsAs != api.DeployRunsJob && (in.Schedule != "" || in.TimeLimitS != 0):
			return bad("schedule is for a scheduled job")
		}
		if no := healthTimeoutRefused(runsAs, in.HealthTimeoutS); no != nil {
			return 0, nil, no
		}
		if no := idleAfterRefused(idleAfterSaid(in.IdleAfterS), runsAs, in.Type != "", in.KeepAwake, !keptAwake(in.KeepAwake, runsAs)); no != nil {
			return 0, nil, no
		}
		if kinds != 1 || (src.Repo == "") != (src.Connection == "") {
			return bad("say which code: one of a connection and a repository, an address, files, a template or an image")
		}
		// (one that runs an image - of an image, or built from its Dockerfile - runs its image's own command on the port its image
		// says, where none is given, and builds nothing of its own: as a deployment of one is made)
		images := src.Image != "" || in.Dockerfile != ""
		switch {
		case (src.Username == "") != (src.PasswordSecret == "") || src.Image == "" && src.Username != "":
			return bad("a private image is signed in to with both: username and password_secret")
		case src.Image != "" && (in.Dockerfile != "" || in.Build != "" || in.Branch != ""):
			return bad("an image is built already: leave dockerfile, build and branch out")
		case in.Dockerfile != "" && in.Build != "":
			return bad("its Dockerfile says how it builds: leave build out")
		case !images && (strings.TrimSpace(in.Start) == "" || runsAs == api.DeployRunsApp && in.Port < 1):
			return bad("say how the app starts, and on which port")
		}
		name := s.serviceName(in)
		if slices.ContainsFunc(p.inProduction, func(d *api.Deployment) bool { return d.Name == name }) {
			return 0, nil, &Refusal{Status: 409, Code: "conflict", Detail: "This project has a service called " + name + " already: give it another name."}
		}
		now := s.Now().UTC()
		d := &api.Deployment{Object: "deployment", ID: s.newID("dep_"), Name: name, Project: p.team, Kind: "production", Region: p.place,
			Build: api.Ptr(in.Build), Start: api.Ptr(in.Start), Port: in.Port, KeepAwake: keptAwake(in.KeepAwake, runsAs), Secrets: in.Secrets,
			DeployProject: api.Ptr(p.id), Environment: api.Ptr(p.env), CreatedAt: now, UpdatedAt: now, RunsAs: runsAs,
			PortFromImage: images && runsAs == api.DeployRunsApp && in.Port == 0, Reach: reachKept(in.Reach),
			Plan: planOf(in.Plan, in.CPUs, in.Type, fitsOf(text(fitsFramework(tpl)), src.Image, in.Dockerfile, in.Build)), UploadLimitMB: in.UploadLimitMB}
		d.IdleAfterS = idleAfterOf(d, in.IdleAfterS)
		d.Estimate = s.estimateOf(d.Plan)
		if in.Dockerfile != "" {
			d.Dockerfile = api.Ptr(in.Dockerfile)
		}
		if in.HealthTimeoutS != 0 {
			d.HealthTimeoutS = api.Ptr(in.HealthTimeoutS)
		}
		command, no := beforeStartAsked(d, in.BeforeStart)
		if no != nil {
			return 0, nil, no
		}
		d.BeforeStart = command
		if in.Disk != nil {
			k, no := diskAsked(in.Disk, nil, now)
			if no != nil {
				return 0, nil, no
			}
			d.Disk = k
		}
		d.Scaling = s.scalingAtFirst(d)
		if d.Secrets == nil {
			d.Secrets = []string{}
		}
		if runsAs == api.DeployRunsJob {
			d.TimeLimitS = api.Ptr(3600)
			if in.TimeLimitS != 0 {
				d.TimeLimitS = api.Ptr(in.TimeLimitS)
			}
			if in.Schedule != "" {
				d.Schedule = api.Ptr(in.Schedule)
			}
		}
		if root != "" {
			d.Root = api.Ptr(root)
		}
		if tpl != nil {
			d.Template, d.Framework = api.Ptr(tpl.ID), tpl.Framework
		}
		switch {
		case src.Upload:
			d.Source.Kind = "upload"
		case src.Image != "":
			d.Source.Kind, d.Source.Image = "image", api.Ptr(src.Image)
			if src.Username != "" {
				d.Source.Username, d.Source.PasswordSecret = api.Ptr(src.Username), api.Ptr(src.PasswordSecret)
			}
		case src.URL != "":
			d.Source.Kind, d.Source.URL = "url", api.Ptr(src.URL)
		default:
			d.Source.Kind, d.Source.Connection, d.Source.Repo = "repo", api.Ptr(src.Connection), api.Ptr(src.Repo)
		}
		watch, no := watchAsked(d, in.Watch)
		if no != nil {
			return 0, nil, no
		}
		d.Watch = watch
		// (the first app of a project made alone at its project's address; every other app at its own; a worker or a job at none)
		apps := slices.ContainsFunc(p.inProduction, func(x *api.Deployment) bool { return x.RunsAs == "" || x.RunsAs == api.DeployRunsApp })
		switch {
		case runsAs != api.DeployRunsApp:
			s.Deploy.addresses[d.ID] = ""
		case !apps && p.alone != nil:
			s.Deploy.addresses[d.ID] = p.address
		default:
			s.Deploy.addresses[d.ID] = serviceAddress(name, p.name)
		}
		if len(p.inProduction) == 0 {
			s.beginDeployRun(d, "first", "machine")
			if src.Upload && tpl == nil {
				d.State, d.Run.Step = api.DeployWaitingForFiles, "files"
				if s.Deploy.FilesAfter > 0 {
					d.Run.Step = api.DeployStepMachine
				}
			}
		} else {
			d.State = api.DeployWaitingForDeploy
			s.keepChange(d, "add", "", nil, nil, d.Name+" is added")
		}
		s.Deploy.list = append(s.Deploy.list, d)
		s.Deploy.added = append(s.Deploy.added, in)
		return 201, d, nil
	})
}

// A project made from a template (POST /v1/deploy/projects with template): each of its services made, with the variables that
// wire it to the others, and each one's first run begun - its change that adds it being deployed by that run. The caller holds
// s.mu.
func (s *Server) templateProject(p *api.DeployProject, tpl *api.DeployTemplate) {
	parts := tpl.Services
	if len(parts) == 0 {
		// (a template of one service makes a project of one)
		parts = []api.DeployTemplateService{{Name: text(tpl.DefaultName), Framework: tpl.Framework, Build: text(tpl.Build), Start: text(tpl.Start),
			Port: *tpl.Port}}
	}
	now := s.Now().UTC()
	for i, part := range parts {
		// (each kept as made from its part of the template - next-go-api/web - or, of one, from the template)
		made := tpl.ID
		if len(tpl.Services) > 0 {
			made += "/" + part.Name
		}
		d := &api.Deployment{Object: "deployment", ID: s.newID("dep_"), Name: part.Name, Project: p.Project, Kind: "production", Region: p.Place,
			Build: api.Ptr(part.Build), Start: api.Ptr(part.Start), Port: part.Port, Secrets: []string{}, Framework: part.Framework,
			Template: api.Ptr(made), DeployProject: api.Ptr(p.ID), Environment: api.Ptr(p.Environments[0].ID), CreatedAt: now, UpdatedAt: now,
			Plan: planOf(nil, 0, "", fitsOf(text(part.Framework), "", "", part.Build))}
		d.IdleAfterS = idleAfterOf(d, 0)
		d.Estimate = s.estimateOf(d.Plan)
		d.Source.Kind = "upload"
		d.Scaling = s.scalingAtFirst(d)
		s.Deploy.addresses[d.ID] = serviceAddress(part.Name, p.Name)
		if i == 0 {
			s.Deploy.addresses[d.ID] = text(p.Address)
		}
		if len(part.Variables) > 0 {
			if s.Deploy.vars == nil {
				s.Deploy.vars = map[string]map[string]varIs{}
			}
			s.Deploy.vars[d.ID] = map[string]varIs{}
			for name, value := range part.Variables {
				s.Deploy.vars[d.ID][name] = varIs{"value": value}
			}
		}
		s.beginDeployRun(d, "first", "machine")
		s.keepChange(d, "add", "", nil, nil, d.Name+" is added")
		x := s.Deploy.changes[len(s.Deploy.changes)-1]
		x.State, x.Run = "deploying", api.Ptr(d.Run.ID)
		s.Deploy.list = append(s.Deploy.list, d)
	}
}

// A block of a project made of blocks, checked: its kind, its service's name, its template (nil for an empty block) and the
// instances it runs once live.
type fakeBlock struct {
	kind, name string
	tpl        *api.DeployTemplate
	instances  int
}

// The kinds of block, in the order a project's are made, and each one's name where none is given.
var (
	blockKinds = []string{api.DeployBlockFrontend, api.DeployBlockBackend, api.DeployBlockWorker, api.DeployBlockJob, api.DeployBlockDatabase}
	blockNames = map[string]string{"frontend": "web", "backend": "api", "worker": "worker", "job": "job", "database": "db"}
)

// The blocks asked for, checked as the API checks them, in the order they are made; or what they are refused with. The caller
// holds s.mu.
func (s *Server) blocksChecked(asked []api.DeployBlock) ([]fakeBlock, *Refusal) {
	no := func(detail string) *Refusal { return &Refusal{Status: 400, Code: "invalid_request", Detail: detail} }
	if len(asked) == 0 || len(asked) > len(blockKinds) {
		return nil, no(`blocks is one to five blocks, such as [{"kind": "frontend", "template": "nextjs"}]`)
	}
	var out []fakeBlock
	for _, a := range asked {
		if !slices.Contains(blockKinds, a.Kind) {
			return nil, no("kind is frontend, backend, worker, job or database")
		}
		if slices.ContainsFunc(out, func(b fakeBlock) bool { return b.kind == a.Kind }) {
			return nil, no("One block of each kind: " + a.Kind + " is given twice.")
		}
		b := fakeBlock{kind: a.Kind, name: or(a.Name, blockNames[a.Kind]), instances: 1}
		if a.Template != "" {
			i := slices.IndexFunc(s.Deploy.Templates, func(t api.DeployTemplate) bool { return t.ID == a.Template })
			if i < 0 {
				return nil, no("there is no template " + a.Template + ": GET /v1/deploy/templates lists them")
			}
			t := s.Deploy.Templates[i]
			switch {
			case !t.Available:
				return nil, no(opensLaterWords(&t))
			case len(t.Services) > 0 || t.Block == nil:
				return nil, no(t.Name + " is a whole project, not a block: give it as template, without blocks.")
			case *t.Block != a.Kind:
				return nil, no(t.Name + " is a " + *t.Block + " template: choose a " + a.Kind + " one, or leave template out for an empty " + a.Kind + ".")
			}
			b.tpl = &t
		}
		if a.Kind == api.DeployBlockDatabase {
			return nil, no("Database blocks open later: they need a private network between services.")
		}
		if a.Instances != 0 {
			switch {
			case b.tpl == nil:
				return nil, no("An empty block runs one instance until its code is live: leave instances out.")
			case a.Instances < 1 || a.Instances > 10:
				return nil, no("instances is 1 to 10")
			}
			b.instances = a.Instances
		}
		if slices.ContainsFunc(out, func(x fakeBlock) bool { return x.name == b.name }) {
			return nil, no("Two blocks are called " + b.name + ": give each a name of its own.")
		}
		out = append(out, b)
	}
	slices.SortStableFunc(out, func(a, b fakeBlock) int { return slices.Index(blockKinds, a.kind) - slices.Index(blockKinds, b.kind) })
	return out, nil
}

// A project's blocks made, as the API makes them: each a service of its Production - one from a template deployed at once, an
// empty one waiting for its code with nothing to run - wired to the others by their addresses. The caller holds s.mu.
func (s *Server) blocksProject(p *api.DeployProject, blocks []fakeBlock) {
	names := map[string]string{}
	for _, b := range blocks {
		names[b.kind] = b.name
	}
	now := s.Now().UTC()
	for i, b := range blocks {
		d := &api.Deployment{Object: "deployment", ID: s.newID("dep_"), Name: b.name, Project: p.Project, Kind: "production", Region: p.Place,
			Build: api.Ptr(""), Start: api.Ptr(""), Secrets: []string{}, DeployProject: api.Ptr(p.ID), Environment: api.Ptr(p.Environments[0].ID),
			RunsAs: api.DeployRunsApp, CreatedAt: now, UpdatedAt: now}
		d.Source.Kind = "upload"
		switch b.kind {
		case api.DeployBlockWorker:
			d.RunsAs, d.KeepAwake = api.DeployRunsWorker, true
		case api.DeployBlockJob:
			d.RunsAs = api.DeployRunsJob
		}
		d.IdleAfterS = idleAfterOf(d, 0)
		if b.tpl != nil {
			d.Build, d.Start, d.Framework, d.Template = b.tpl.Build, b.tpl.Start, b.tpl.Framework, api.Ptr(b.tpl.ID)
			d.RunsAs = or(text(b.tpl.RunsAs), d.RunsAs)
			if b.tpl.Port != nil && d.RunsAs == api.DeployRunsApp {
				d.Port = *b.tpl.Port
			}
		}
		if d.RunsAs == api.DeployRunsApp {
			s.Deploy.addresses[d.ID] = serviceAddress(b.name, p.Name)
			if i == 0 {
				s.Deploy.addresses[d.ID] = text(p.Address)
			}
		}
		wiring := map[string]string{}
		switch b.kind {
		case api.DeployBlockFrontend, api.DeployBlockWorker, api.DeployBlockJob:
			if back := names[api.DeployBlockBackend]; back != "" {
				wiring["API_URL"] = "${{" + back + ".ADDRESS}}"
			}
		case api.DeployBlockBackend:
			if front := names[api.DeployBlockFrontend]; front != "" {
				wiring["WEB_ORIGIN"] = "${{" + front + ".ADDRESS}}"
			}
		}
		if len(wiring) > 0 {
			if s.Deploy.vars == nil {
				s.Deploy.vars = map[string]map[string]varIs{}
			}
			s.Deploy.vars[d.ID] = map[string]varIs{}
			for name, value := range wiring {
				s.Deploy.vars[d.ID][name] = varIs{"value": value}
			}
		}
		s.Deploy.list = append(s.Deploy.list, d)
		if b.tpl == nil {
			// (an empty block: no run, no change, until its code comes)
			d.State, d.Needs = api.DeployWaitingForCode, api.Ptr("Send its files and it deploys them.")
			continue
		}
		s.beginDeployRun(d, "first", "machine")
		s.keepChange(d, "add", "", nil, nil, d.Name+" is added")
		x := s.Deploy.changes[len(s.Deploy.changes)-1]
		x.State, x.Run = "deploying", api.Ptr(d.Run.ID)
		if b.instances > 1 {
			x.After = map[string]any{"instances": b.instances}
		}
	}
}

// A service deleted, with its changes and variables. Its project stays with the others: one made around it is kept as one
// made alone would be, under its name. The caller holds s.mu.
func (s *Server) serviceGone(d *api.Deployment) {
	s.Deploy.list = slices.DeleteFunc(s.Deploy.list, func(o *api.Deployment) bool { return o == d })
	s.Deploy.changes = slices.DeleteFunc(s.Deploy.changes, func(x *api.DeployChange) bool { return x.Service == d.ID })
	delete(s.Deploy.vars, d.ID)
	left := slices.ContainsFunc(s.Deploy.list, func(o *api.Deployment) bool { return text(o.DeployProject) == text(d.DeployProject) })
	if ownProject(d) && left {
		s.Deploy.alone = append(s.Deploy.alone, &api.DeployProject{Object: "deploy_project", ID: text(d.DeployProject), Name: strings.ToLower(d.Name),
			Project: d.Project, Place: d.Region, Address: api.Ptr(nameAddress(d)), CreatedAt: d.CreatedAt,
			Environments: []api.DeployEnvironment{{Object: "deploy_environment", ID: text(d.Environment), Name: "production", Kind: "production",
				CreatedAt: d.CreatedAt}}, Services: []api.Deployment{}, Instances: []api.DeployInstance{}})
	}
}

// A reference in a plain value, as written: ${{api.ADDRESS}}.
var varRef = regexp.MustCompile(`\$\{\{[^{}]*\}\}`)

// What a plain value names of its environment's services (ds), each as service.VARIABLE - none for one that names none - and
// the value with each resolved as it would be deployed now: an address, a port, or the plain value of a variable. Nil where
// it names none, or one cannot be resolved now. The caller holds s.mu.
func (s *Server) resolvedOf(ds []*api.Deployment, value string) ([]string, *string) {
	refs, whole := []string{}, true
	out := varRef.ReplaceAllStringFunc(value, func(raw string) string {
		inner := strings.TrimSpace(raw[3 : len(raw)-2])
		dot := strings.LastIndexByte(inner, '.')
		if dot < 0 {
			whole = false
			return raw
		}
		service, name := strings.TrimSpace(inner[:dot]), strings.TrimSpace(inner[dot+1:])
		refs = append(refs, service+"."+name)
		at := slices.IndexFunc(ds, func(d *api.Deployment) bool { return d.Name == service })
		if at < 0 {
			whole = false
			return raw
		}
		switch to := ds[at]; name {
		case "ADDRESS":
			return s.addressOf(to)
		case "PORT":
			return strconv.Itoa(to.Port)
		default:
			if v, plain := s.varNext(to, name)["value"].(string); plain {
				return v
			}
		}
		whole = false
		return raw
	})
	if len(refs) == 0 || !whole {
		return refs, nil
	}
	return refs, &out
}

// GitHubAsked is what each project put on GitHub was asked with, oldest first.
func (s *Server) GitHubAsked() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.Deploy.gitHubAsked)
}

// POST /v1/deploy/projects/{id}/github: the project put on GitHub as the API puts one - a repository of its name (or the name
// asked) in Deploy.GitHubOwner's account, each of its services deploying from its folder there, one waiting for its code saying
// it waits for a push to it - or refused as the API refuses it.
func (s *Server) putProjectOnGitHub(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if r.ContentLength != 0 && json.NewDecoder(r.Body).Decode(&body) != nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not JSON"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projectView(r.PathValue("deploy_project_id"), true)
	if !ok {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
		return
	}
	if s.Deploy.GitHubLater {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "Putting a project on GitHub opens later: until then its services take their code as files."})
		return
	}
	s.Deploy.gitHubAsked = append(s.Deploy.gitHubAsked, body)
	owner := or(s.Deploy.GitHubOwner, "acme")
	name, _ := body["name"].(string)
	repo := owner + "/" + or(name, p.Name)
	for _, d := range s.Deploy.list {
		if text(d.DeployProject) != p.ID {
			continue
		}
		if d.Source.Kind == "repo" || d.Source.Kind == "url" {
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: d.Name + " deploys from a repository already: a project goes on GitHub from its files and templates."})
			return
		}
	}
	for _, d := range s.Deploy.list {
		if text(d.DeployProject) != p.ID {
			continue
		}
		d.Source = api.DeploySource{Kind: "repo", Provider: api.Ptr("github"), Connection: api.Ptr("code_1"), Host: api.Ptr("github.com"), Repo: api.Ptr(repo)}
		// (its default branch, as the repository is made with one)
		d.Root, d.Branch, d.PushDeploys = api.Ptr(d.Name), api.Ptr("main"), true
		if d.State == api.DeployWaitingForCode {
			d.Needs = api.Ptr("Push its code to " + d.Name + "/ of " + repo + " and it deploys it.")
		}
	}
	p, _ = s.projectView(p.ID, true)
	reply(w, 200, p)
}

// The framework of the template a service is made from, as fitsOf reads it: nil for none.
func fitsFramework(tpl *api.DeployTemplate) *string {
	if tpl == nil {
		return nil
	}
	return tpl.Framework
}
