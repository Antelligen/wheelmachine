package fakeapi

import (
	"encoding/json"
	"net/http"
	"sync"

	"wheelmachine/frontend/cli/api"
)

// CD, as the API answers it: the environments a test gives the stand-in (CDEnvironments), the release a promotion makes
// (CDRelease), the previews, and what was asked (CDAsked). A key's approval is refused, as the API refuses it.

type cdFake struct {
	mu       sync.Mutex
	envs     []api.CDEnvironment
	release  api.CDRelease
	previews []api.CDPreview
	asked    []api.CDPromote
}

// CDEnvironments sets the environments of the repositories set up for CI.
func (s *Server) CDEnvironments(envs ...api.CDEnvironment) {
	s.cd.mu.Lock()
	defer s.cd.mu.Unlock()
	s.cd.envs = envs
}

// CDRelease sets what a promotion answers: the release it makes (or that waits, in state "waiting").
func (s *Server) CDRelease(r api.CDRelease) {
	s.cd.mu.Lock()
	defer s.cd.mu.Unlock()
	s.cd.release = r
}

// CDPreviews sets the previews.
func (s *Server) CDPreviews(ps ...api.CDPreview) {
	s.cd.mu.Lock()
	defer s.cd.mu.Unlock()
	s.cd.previews = ps
}

// CDAsked is every promotion asked for, in order.
func (s *Server) CDAsked() []api.CDPromote {
	s.cd.mu.Lock()
	defer s.cd.mu.Unlock()
	return append([]api.CDPromote{}, s.cd.asked...)
}

func (s *Server) cdRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/cd/environments", func(w http.ResponseWriter, r *http.Request) {
		s.cd.mu.Lock()
		defer s.cd.mu.Unlock()
		reply(w, 200, map[string]any{"object": "list", "data": append([]api.CDEnvironment{}, s.cd.envs...), "next": nil})
	})
	mux.HandleFunc("POST /v1/cd/environments/{cd_env_id}/promote", func(w http.ResponseWriter, r *http.Request) {
		var in api.CDPromote
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not right"})
			return
		}
		s.cd.mu.Lock()
		defer s.cd.mu.Unlock()
		s.cd.asked = append(s.cd.asked, in)
		status := 201
		if s.cd.release.State == "waiting" {
			status = 202
		}
		reply(w, status, s.cd.release)
	})
	mux.HandleFunc("POST /v1/cd/environments/{cd_env_id}/rollback", func(w http.ResponseWriter, r *http.Request) {
		s.cd.mu.Lock()
		defer s.cd.mu.Unlock()
		reply(w, 200, s.cd.release)
	})
	mux.HandleFunc("GET /v1/cd/releases/{cd_release_id}", func(w http.ResponseWriter, r *http.Request) {
		s.cd.mu.Lock()
		defer s.cd.mu.Unlock()
		reply(w, 200, s.cd.release)
	})
	answer := func(verb string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			s.cd.mu.Lock()
			defer s.cd.mu.Unlock()
			// (the stand-in's caller is a key, which never answers: a person signed in does)
			refuse(w, r, Refusal{Status: 403, Code: "forbidden", Detail: "a key cannot " + verb + " a release: a person signed in does"})
		}
	}
	mux.HandleFunc("POST /v1/cd/releases/{cd_release_id}/approve", answer("approve"))
	mux.HandleFunc("POST /v1/cd/releases/{cd_release_id}/deny", answer("deny"))
	mux.HandleFunc("GET /v1/cd/previews", func(w http.ResponseWriter, r *http.Request) {
		s.cd.mu.Lock()
		defer s.cd.mu.Unlock()
		reply(w, 200, map[string]any{"object": "list", "data": append([]api.CDPreview{}, s.cd.previews...), "next": nil})
	})
}
