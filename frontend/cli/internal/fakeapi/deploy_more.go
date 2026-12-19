package fakeapi

import (
	"net/http"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A repository's branches, as GET /v1/deployments/branches gives them: here every repository asked about has main alone.
func (s *Server) deployBranches(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if (q.Get("url") == "") == (q.Get("repo") == "") {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "give a connection and its repo, or a url"})
		return
	}
	reply(w, 200, map[string]any{"object": "list", "data": []api.DeployBranch{{Object: "deploy_branch", Name: "main", Commit: strings.Repeat("a", 40)}},
		"default": "main", "known": true, "next": nil})
}

// A deploy project's metrics, as GET /v1/deploy/projects/{id}/metrics gives them: here, as its first deployment's are.
func (s *Server) deployProjectMetrics(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	first := ""
	for _, d := range s.Deploy.list {
		if text(d.DeployProject) == r.PathValue("deploy_project_id") {
			first = d.ID
			break
		}
	}
	s.mu.Unlock()
	if first == "" {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
		return
	}
	r.SetPathValue("deployment_id", first)
	s.deploymentMetrics(w, r)
}
