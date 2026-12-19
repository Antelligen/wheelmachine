package fakeapi

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A deploy project's autoscaling switch, as the API keeps it: off until turned on, on with the code we e-mail its person where
// ConfirmCode is set, off with none. Each web service then scales up to autoscaleMost - up to its own Most, where its scaling was
// set (autoscaleCeiling) - at its size's hourly price; a worker, a scheduled job and a service with a disk stay at one, and so does
// one whose Most was set to 1.
const autoscaleMost = 100

// The most instances a web service runs with the switch on, as the API reckons it: its own Most where its scaling was set, never
// more than autoscaleMost; autoscaleMost where it never was. The caller holds s.mu.
func (s *Server) autoscaleCeiling(d *api.Deployment) int {
	if d.Scaling != nil && s.Deploy.scalingSet[d.ID] {
		return min(d.Scaling.Max, autoscaleMost)
	}
	return autoscaleMost
}

// GET /v1/deploy/projects/{deploy_project_id}/autoscaling
func (s *Server) getDeployAutoscaling(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ds := s.deployProjectAt(w, r)
	if ds == nil {
		return
	}
	reply(w, 200, s.autoscalingOf(r.PathValue("deploy_project_id"), ds))
}

// PUT /v1/deploy/projects/{deploy_project_id}/autoscaling {"on": true|false}
func (s *Server) putDeployAutoscaling(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On *bool `json:"on"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if in.On == nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: `say on: {"on": true} or {"on": false}`})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ds := s.deployProjectAt(w, r)
	if ds == nil {
		return
	}
	id := r.PathValue("deploy_project_id")
	if *in.On && !s.Deploy.autoscale[id] && s.ConfirmCode != "" {
		ask := &api.ConfirmAsk{Step: "autoscale_on", Account: s.Account, To: id}
		switch got := strings.TrimSpace(r.Header.Get("X-Confirm-Code")); {
		case got == "":
			refuse(w, r, Refusal{Status: 403, Code: "confirm_required", Detail: "this needs a code we e-mail you: ask for one with POST /v1/confirm-codes, " +
				"then send it again with it in X-Confirm-Code", Confirm: ask})
			return
		case got != s.ConfirmCode:
			refuse(w, r, Refusal{Status: 403, Code: "confirm_wrong", Detail: "that code is not right: 4 tries left", Confirm: ask})
			return
		}
	}
	if s.Deploy.autoscale == nil {
		s.Deploy.autoscale, s.Deploy.autoscaleAt = map[string]bool{}, map[string]time.Time{}
	}
	if s.Deploy.autoscale[id] != *in.On {
		s.Deploy.autoscale[id], s.Deploy.autoscaleAt[id] = *in.On, s.Now().UTC()
	}
	// (each service that scales then says so in its scaling, as the API's does: from its Fewest up to the most, as busy as it is)
	for _, d := range ds {
		if d.Scaling == nil {
			continue
		}
		d.Scaling.Autoscaling = *in.On
		scalingSays(d.Scaling, d.KeepAwake)
		if *in.On && d.RunsAs != api.DeployRunsWorker && d.RunsAs != api.DeployRunsJob && d.Disk == nil {
			if most := s.autoscaleCeiling(d); most > d.Scaling.Min {
				d.Scaling.State = api.DeployScalingAuto
				d.Scaling.Words = "Autoscaling is on: from " + strconv.Itoa(d.Scaling.Min) + " to " + strconv.Itoa(most) + " instances, as busy as it is."
			} else {
				n := strconv.Itoa(d.Scaling.Min) + " instances"
				if d.Scaling.Min == 1 {
					n = "1 instance"
				}
				d.Scaling.Words = "Autoscaling is on, but it runs " + n + ", as its Fewest and Most are the same."
			}
		}
	}
	reply(w, 200, s.autoscalingOf(id, ds))
}

// The switch as the API answers it: each of the project's services, whether it scales, at what price an hour and up to how many,
// or why not; the most of any of them (autoscaleMost where none scales); what they come to an hour, each at its most; and its
// words. The caller holds s.mu.
func (s *Server) autoscalingOf(id string, ds []*api.Deployment) api.DeployAutoscaling {
	v := api.DeployAutoscaling{Object: "deploy_autoscaling", Project: id, On: s.Deploy.autoscale[id], Currency: api.CurrencyUSD,
		Services: []api.DeployAutoscaleService{}}
	if at, ok := s.Deploy.autoscaleAt[id]; ok {
		v.ChangedAt = &at
	}
	var scales, stays, kept []string
	for _, d := range ds {
		x := api.DeployAutoscaleService{ID: d.ID, Name: d.Name}
		switch {
		case d.RunsAs == api.DeployRunsWorker:
			x.Stays = "a worker"
		case d.RunsAs == api.DeployRunsJob:
			x.Stays = "a scheduled job"
		case d.Disk != nil:
			x.Stays = "it has a disk"
		case s.autoscaleCeiling(d) <= 1:
			x.Stays = "its Most is 1"
		default:
			size := "ultra-2x-4gb"
			if d.Plan != nil && d.Plan.Size != "" {
				size = d.Plan.Size
			}
			for _, p := range defaultSizes().Deploy {
				if p.Size == canonicalSize(size) {
					x.Scales, x.Hour, x.Most = true, p.Hour, s.autoscaleCeiling(d)
					x.Size = strings.ToUpper(p.Kind[:1]) + p.Kind[1:] + " · CPU " + strconv.Itoa(*p.VCPUs) + "X · " + strconv.FormatFloat(p.MemoryGB, 'f', -1, 64) + " GB"
				}
			}
		}
		switch {
		case x.Scales && d.Scaling != nil && x.Most <= d.Scaling.Min:
			// (set to the same Fewest and Most, of more than one: it stays at them)
			kept = append(kept, x.Name+" stays at "+strconv.Itoa(d.Scaling.Min)+".")
		case x.Scales:
			scales = append(scales, x.Name)
		}
		if x.Scales {
			v.HourMost += x.Hour * float64(x.Most)
			v.Most = max(v.Most, x.Most)
		} else {
			if x.Stays == "" {
				x.Stays = "it runs as one instance"
			}
			stays = append(stays, x.Name)
		}
		v.Services = append(v.Services, x)
	}
	if v.Most == 0 {
		v.Most = autoscaleMost
	}
	v.HourMost = math.Round(v.HourMost*100) / 100
	switch len(scales) {
	case 0:
		v.Words = "None of its services scales now."
	case 1:
		v.Words = scales[0] + " gets more instances when busy, and fewer when quiet."
	default:
		v.Words = strings.Join(scales[:len(scales)-1], ", ") + " and " + scales[len(scales)-1] + " get more instances when busy, and fewer when quiet."
	}
	for _, k := range kept {
		v.Words += " " + k
	}
	switch len(stays) {
	case 0:
	case 1:
		v.Words += " " + stays[0] + " stays at one."
	default:
		v.Words += " " + strings.Join(stays[:len(stays)-1], ", ") + " and " + stays[len(stays)-1] + " stay at one."
	}
	return v
}
