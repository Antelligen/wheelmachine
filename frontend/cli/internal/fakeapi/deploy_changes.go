package fakeapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// The changes of a deploy project's deployments that wait for Deploy, as the API answers them: a change a field, kept until
// Deploy is pressed - the newer of two for one field taking the place of the older - and each deployment with changes then
// deployed once with all of them, or deleted where it is to be removed. Its run going live applies them; failing, they wait
// again, saying why.

// The fields of a deployment a change may set, in the order they are kept.
var changeFields = []string{"name", "branch", "build", "start", "port", "health_timeout_s", "keep_awake", "health_path", "upload_limit_mb", "push_deploys",
	"previews",
	"previews_get_secrets", "reach", "watch", "before_start", "size"}

// What each of those fields is now.
func changeValues(d *api.Deployment) map[string]any {
	watch := d.Watch
	if watch == nil {
		watch = []string{}
	}
	size := ""
	if d.Plan != nil {
		size = d.Plan.Size
	}
	return map[string]any{"name": d.Name, "branch": text(d.Branch), "build": text(d.Build), "start": text(d.Start), "port": d.Port,
		"keep_awake": d.KeepAwake, "health_path": "", "upload_limit_mb": d.UploadLimitMB, "push_deploys": d.PushDeploys, "previews": d.Previews,
		"previews_get_secrets": d.PreviewsGetSecrets, "reach": *reachKept(d.Reach), "health_timeout_s": healthTimeoutNow(d),
		"watch": watch, "before_start": text(d.BeforeStart), "size": size}
}

// A deployment's health check timeout as a change says it: its seconds, or nil for none.
func healthTimeoutNow(d *api.Deployment) any {
	if d.HealthTimeoutS == nil {
		return nil
	}
	return *d.HealthTimeoutS
}

// What a health check timeout asked of a deployment that runs as `runsAs` makes it, as the API reads it: its seconds, from 10 to
// 900, or nil for null - none; or why not.
func healthTimeoutAsked(runsAs string, raw json.RawMessage) (any, *Refusal) {
	if no := healthTimeoutKind(runsAs); no != nil {
		return nil, no
	}
	given := strings.TrimSpace(string(raw))
	if given == "null" {
		return nil, nil
	}
	n, err := strconv.Atoi(given)
	if err != nil || n == 0 {
		return nil, healthTimeoutRule()
	}
	return n, healthTimeoutRefused(runsAs, n)
}

// ...and why one of these seconds is refused, as one is made: 0 is none.
func healthTimeoutRefused(runsAs string, seconds int) *Refusal {
	switch {
	case seconds == 0:
		return nil
	case healthTimeoutKind(runsAs) != nil:
		return healthTimeoutKind(runsAs)
	case seconds < 10 || seconds > 900:
		return healthTimeoutRule()
	}
	return nil
}

// ...for a worker and a job, which have no address to check.
func healthTimeoutKind(runsAs string) *Refusal {
	switch runsAs {
	case api.DeployRunsWorker:
		return &Refusal{Status: 400, Code: "invalid_request", Detail: "a worker has no web address to check: leave health_timeout_s out"}
	case api.DeployRunsJob:
		return &Refusal{Status: 400, Code: "invalid_request", Detail: "a scheduled job has no web address to check: leave health_timeout_s out"}
	}
	return nil
}

func healthTimeoutRule() *Refusal {
	return &Refusal{Status: 400, Code: "invalid_request", Detail: "health_timeout_s is a whole number of seconds from 10 to 900, or null for none"}
}

// ...and a change of it in words, as the API says it: "Health check timeout: Off → 5 min".
func healthTimeoutChangeWords(before, after any) string {
	said := func(v any) string {
		n, ok := v.(int)
		switch {
		case !ok:
			return "Off"
		case n%60 == 0:
			return strconv.Itoa(n/60) + " min"
		case n < 60:
			return strconv.Itoa(n) + " s"
		}
		return strconv.Itoa(n/60) + " min " + strconv.Itoa(n%60) + " s"
	}
	return "Health check timeout: " + said(before) + " → " + said(after)
}

// A change of a command before it starts in words, as the API says it: never the command, as all who see its project read
// them.
func beforeStartChangeWords(was, will string) string {
	switch {
	case was == "" && will != "":
		return "Command before it starts: none → set"
	case will == "":
		return "Command before it starts: set → none"
	}
	return "Command before it starts changes"
}

// What a deployment can reach, as the API keeps it and says it: everything where nothing is said; the API's checks of each
// name are its own, and not repeated here.
func reachKept(in *api.DeployReach) *api.DeployReach {
	if in == nil || in.To == "" {
		return &api.DeployReach{To: api.DeployReachEverything, Names: []string{}}
	}
	out := &api.DeployReach{To: in.To, Names: []string{}}
	for _, n := range in.Names {
		out.Names = append(out.Names, strings.ToLower(strings.TrimSpace(n)))
	}
	return out
}

// What a change asks of each of those fields, by name: those it gives.
func changeAsked(in api.DeployServiceChange) map[string]any {
	out := map[string]any{}
	for field, v := range map[string]any{"name": in.Name, "branch": in.Branch, "build": in.Build, "start": in.Start, "port": in.Port,
		"keep_awake": in.KeepAwake, "health_path": in.HealthPath, "upload_limit_mb": in.UploadLimitMB, "push_deploys": in.PushDeploys,
		"previews": in.Previews, "previews_get_secrets": in.PreviewsGetSecrets, "before_start": in.BeforeStart} {
		switch p := v.(type) {
		case *string:
			if p != nil {
				out[field] = *p
			}
		case *int:
			if p != nil {
				out[field] = *p
			}
		case *bool:
			if p != nil {
				out[field] = *p
			}
		}
	}
	if in.Reach != nil {
		out["reach"] = *reachKept(in.Reach)
	}
	return out
}

// The project's deployments, or nil once the route is answered: no such deploy project. The caller holds s.mu.
func (s *Server) deployProjectAt(w http.ResponseWriter, r *http.Request) []*api.Deployment {
	var out []*api.Deployment
	for _, d := range s.Deploy.list {
		if text(d.DeployProject) == r.PathValue("deploy_project_id") {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
	}
	return out
}

// A deployment's changes whose run has ended: applied where it went live, else waiting again with why, unless a newer one
// waits for the same field. The caller holds s.mu.
func (s *Server) settleChanges(d *api.Deployment) {
	runs := s.Deploy.runs[d.ID]
	var gone []*api.DeployChange
	for _, x := range s.Deploy.changes {
		if x.Service != d.ID || x.Run == nil {
			continue
		}
		at := slices.IndexFunc(runs, func(run api.DeployRun) bool { return run.ID == *x.Run })
		if at >= 0 && runs[at].EndedAt == nil {
			continue
		}
		if at >= 0 && runs[at].State == "live" {
			switch {
			case x.Kind == "var":
				s.applyVar(d, x)
			case text(x.Field) == "size":
				d.Plan = &api.DeployPlan{Kind: kindOf(x.After.(string)), Size: x.After.(string)}
				d.Estimate = s.estimateOf(d.Plan)
			default:
				applyChange(d, x)
			}
			gone = append(gone, x)
			continue
		}
		newer := slices.ContainsFunc(s.Deploy.changes, func(o *api.DeployChange) bool {
			return o != x && o.Service == x.Service && o.Run == nil && o.Kind == x.Kind && text(o.Field) == text(x.Field)
		})
		if newer {
			gone = append(gone, x)
			continue
		}
		x.State, x.Run, x.Failure = "waiting", nil, api.Ptr("It did not go live.")
		if at >= 0 && runs[at].Failure != nil {
			x.Failure = api.Ptr(*runs[at].Failure)
		}
	}
	s.Deploy.changes = slices.DeleteFunc(s.Deploy.changes, func(x *api.DeployChange) bool { return slices.Contains(gone, x) })
}

func applyChange(d *api.Deployment, x *api.DeployChange) {
	if text(x.Field) == "health_timeout_s" {
		// (nil turns it off)
		d.HealthTimeoutS = nil
		if n, ok := x.After.(int); ok {
			d.HealthTimeoutS = api.Ptr(n)
		}
		return
	}
	switch v := x.After.(type) {
	case string:
		switch text(x.Field) {
		case "name":
			d.Name = v
		case "branch":
			d.Branch = api.Ptr(v)
		case "build":
			d.Build = api.Ptr(v)
		case "start":
			d.Start = api.Ptr(v)
		case "before_start":
			// (null for none, as the API says it)
			d.BeforeStart = nil
			if v != "" {
				d.BeforeStart = api.Ptr(v)
			}
		}
	case int:
		switch text(x.Field) {
		case "port":
			d.Port = v
		case "upload_limit_mb":
			d.UploadLimitMB = v
		}
	case api.DeployReach:
		d.Reach = &v
	case []string:
		d.Watch = v
	case bool:
		switch text(x.Field) {
		case "keep_awake":
			// (let sleep, it waits half an hour, as the API has it; kept awake, none - and its time kept while it sleeps on)
			if v != d.KeepAwake {
				d.KeepAwake = v
				d.IdleAfterS = idleAfterOf(d, 0)
			}
		case "push_deploys":
			d.PushDeploys = v
		case "previews":
			d.Previews = v
		case "previews_get_secrets":
			d.PreviewsGetSecrets = v
		}
	}
}

// A change of the deployment kept to wait, in place of one that waits for the same field. The caller holds s.mu.
func (s *Server) keepChange(d *api.Deployment, kind, field string, before, after any, words string) {
	x := &api.DeployChange{Object: "deploy_change", ID: s.newID("chg_"), Project: text(d.DeployProject), Environment: text(d.Environment),
		Service: d.ID, Kind: kind, Before: before, After: after, Words: words, State: "waiting",
		By: api.DeployChangeBy{Kind: "person", ID: api.Ptr("acc_first"), Name: "Ada", Handle: api.Ptr("ada")}, CreatedAt: s.Now().UTC()}
	if field != "" {
		x.Field = api.Ptr(field)
	}
	for i, o := range s.Deploy.changes {
		if o.Service == d.ID && o.Run == nil && o.Kind == kind && text(o.Field) == field {
			x.Replaced = &api.DeployChangeReplaced{After: o.After, By: o.By, CreatedAt: o.CreatedAt}
			s.Deploy.changes = slices.Delete(s.Deploy.changes, i, i+1)
			break
		}
	}
	s.Deploy.changes = append(s.Deploy.changes, x)
}

// The change that waits for this field of the deployment let go. The caller holds s.mu.
func (s *Server) dropChange(d *api.Deployment, kind, field string) {
	s.Deploy.changes = slices.DeleteFunc(s.Deploy.changes, func(o *api.DeployChange) bool {
		return o.Service == d.ID && o.Run == nil && o.Kind == kind && text(o.Field) == field
	})
}

func (s *Server) changesOf(keep func(*api.DeployChange) bool) []*api.DeployChange {
	out := []*api.DeployChange{}
	for _, x := range s.Deploy.changes {
		if keep(x) {
			out = append(out, x)
		}
	}
	return out
}

func (s *Server) listDeployChanges(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ds := s.deployProjectAt(w, r)
	if ds == nil {
		return
	}
	for _, d := range ds {
		s.settleChanges(d)
	}
	env := r.URL.Query().Get("environment")
	out := s.changesOf(func(x *api.DeployChange) bool {
		return x.Project == r.PathValue("deploy_project_id") && (env == "" || x.Environment == env)
	})
	reply(w, 200, map[string]any{"object": "list", "data": out, "next": nil})
}

func (s *Server) stageDeployChange(w http.ResponseWriter, r *http.Request) {
	var in struct {
		api.DeployServiceChange
		// (as it was sent: null turns it off, which a pointer cannot tell from its being left out)
		HealthTimeoutS json.RawMessage `json:"health_timeout_s"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ds := s.deployProjectAt(w, r)
	if ds == nil {
		return
	}
	at := slices.IndexFunc(ds, func(d *api.Deployment) bool { return d.ID == r.PathValue("deployment_id") })
	if at < 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deployment"})
		return
	}
	d := ds[at]
	asked := changeAsked(in.DeployServiceChange)
	if in.HealthTimeoutS != nil {
		after, no := healthTimeoutAsked(d.RunsAs, in.HealthTimeoutS)
		if no != nil {
			refuse(w, r, *no)
			return
		}
		asked["health_timeout_s"] = after
	}
	if in.Watch != nil {
		watch, no := watchAsked(d, *in.Watch)
		if no != nil {
			refuse(w, r, *no)
			return
		}
		asked["watch"] = watch
	}
	if in.BeforeStart != nil {
		command, no := beforeStartAsked(d, *in.BeforeStart)
		if no != nil {
			refuse(w, r, *no)
			return
		}
		asked["before_start"] = text(command)
	}
	if in.Plan != nil {
		size, no := s.sizeAsked(d, in.Plan)
		if no != nil {
			refuse(w, r, *no)
			return
		}
		asked["size"] = size
	}
	switch {
	case in.Remove != nil && len(asked) > 0:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "remove goes alone: a deployment to be removed takes no other change"})
		return
	case in.Remove == nil && len(asked) == 0:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "say what to change"})
		return
	case in.Remove != nil && *in.Remove && d.Disk != nil && r.URL.Query().Get("confirm") != d.Name:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: diskRemoving})
		return
	case in.UploadLimitMB != nil && uploadLimitRefused(d, *in.UploadLimitMB) != nil:
		refuse(w, r, *uploadLimitRefused(d, *in.UploadLimitMB))
		return
	case in.Remove != nil && *in.Remove:
		s.keepChange(d, "remove", "", nil, nil, d.Name+" is deleted, with all its files")
	case in.Remove != nil:
		s.dropChange(d, "remove", "")
	}
	now := changeValues(d)
	for _, field := range changeFields {
		after, ok := asked[field]
		switch {
		case !ok:
		case reflect.DeepEqual(after, now[field]):
			s.dropChange(d, "settings", field)
		case field == "health_timeout_s":
			s.keepChange(d, "settings", field, now[field], after, healthTimeoutChangeWords(now[field], after))
		case field == "before_start":
			s.keepChange(d, "settings", field, now[field], after, beforeStartChangeWords(now[field].(string), after.(string)))
		case field == "size":
			s.keepChange(d, "settings", field, now[field], after, "Size: "+s.sizeWords(now[field].(string))+" → "+s.sizeWords(after.(string)))
		default:
			s.keepChange(d, "settings", field, now[field], after, fmt.Sprintf("%s: %v → %v", field, now[field], after))
		}
	}
	reply(w, 200, map[string]any{"object": "list", "data": s.changesOf(func(x *api.DeployChange) bool { return x.Service == d.ID }), "next": nil})
}

func (s *Server) discardDeployChange(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deployProjectAt(w, r) == nil {
		return
	}
	at := slices.IndexFunc(s.Deploy.changes, func(x *api.DeployChange) bool {
		return x.ID == r.PathValue("change_id") && x.Project == r.PathValue("deploy_project_id")
	})
	switch {
	case at < 0:
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such change"})
	case s.Deploy.changes[at].Run != nil:
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "it is being deployed: once its run ends it is applied, or waits again"})
	default:
		x := s.Deploy.changes[at]
		s.Deploy.changes = slices.Delete(s.Deploy.changes, at, at+1)
		// (a service never deployed goes with the change that was to add it: deploy_services.go)
		if i := slices.IndexFunc(s.Deploy.list, func(d *api.Deployment) bool { return d.ID == x.Service }); x.Kind == "add" && i >= 0 &&
			s.Deploy.list[i].LiveRun == nil {
			s.serviceGone(s.Deploy.list[i])
		}
		w.WriteHeader(204)
	}
}

func (s *Server) deployChanges(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Environment string `json:"environment"`
	}
	if !decode(w, r, &in, true) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ds := s.deployProjectAt(w, r)
	if ds == nil {
		return
	}
	env := in.Environment
	for _, d := range ds {
		s.settleChanges(d)
		if env == "" && d.Kind == "production" {
			env = text(d.Environment)
		}
	}
	out := api.DeployChangesDeploy{Object: "deploy_changes", Project: r.PathValue("deploy_project_id"), Environment: env, Services: []api.DeployChangesService{}}
	for _, d := range ds {
		waiting := s.changesOf(func(x *api.DeployChange) bool { return x.Service == d.ID && x.Environment == env && x.Run == nil })
		if len(waiting) == 0 {
			continue
		}
		var ids []string
		removed, added := false, false
		for _, x := range waiting {
			ids = append(ids, x.ID)
			removed = removed || x.Kind == "remove"
			added = added || x.Kind == "add"
		}
		one := api.DeployChangesService{Service: d.ID, State: "waiting", Changes: ids}
		switch {
		case removed:
			s.Deploy.list = slices.DeleteFunc(s.Deploy.list, func(o *api.Deployment) bool { return o == d })
			s.Deploy.changes = slices.DeleteFunc(s.Deploy.changes, func(x *api.DeployChange) bool { return x.Service == d.ID })
			one.State, one.Words = "removed", "Deleted, with all its files"
		case d.Run != nil && d.Run.EndedAt == nil:
			one.Words = "A deploy of it is under way: its changes wait. Deploy again once it ends."
		default:
			if added {
				// (a service added has its first run now - one of files then waits for them, as any first run does:
				// deploy_services.go)
				s.beginDeployRun(d, "first", "machine")
				if d.Source.Kind == "upload" && d.Template == nil {
					d.State, d.Run.Step = api.DeployWaitingForFiles, "files"
					if s.Deploy.FilesAfter > 0 {
						d.Run.Step = api.DeployStepMachine
					}
				}
			} else {
				s.beginDeployRun(d, "changes", "fetch")
			}
			for _, x := range waiting {
				x.State, x.Run, x.Failure = "deploying", api.Ptr(d.Run.ID), nil
			}
			one.State, one.Run, one.Words = "deploying", api.Ptr(d.Run.ID), fmt.Sprintf("Deploying %d changes", len(waiting))
			if len(waiting) == 1 {
				one.Words = "Deploying 1 change"
			}
		}
		out.Services = append(out.Services, one)
	}
	if len(out.Services) == 0 {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "Nothing waits for Deploy."})
		return
	}
	// (none deployed nor removed: refused, saying why)
	if !slices.ContainsFunc(out.Services, func(one api.DeployChangesService) bool { return one.State != "waiting" }) {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: out.Services[0].Words})
		return
	}
	reply(w, 202, out)
}
