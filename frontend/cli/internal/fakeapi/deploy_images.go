package fakeapi

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A version of a deployment pushed to a registry as an image, as the API pushes one: begun, then ended at the first look at it -
// pushed, or failed with the words PushFails says. One push of a deployment goes at a time, of a version it keeps.

// DeployPushes is what each push was asked, the oldest first.
func (s *Server) DeployPushes() []api.PushImage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.Deploy.pushAsked)
}

func (s *Server) pushDeploymentImage(w http.ResponseWriter, r *http.Request) {
	var body api.PushImage
	if !decode(w, r, &body, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	to, ok := imageFullName(body.To)
	switch {
	case !ok:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "to is where it is pushed, as a registry names an image, such as ghcr.io/acme/web:1: a tag, never a digest, which the registry gives it"})
		return
	case (body.Username == "") != (body.PasswordSecret == ""):
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: `a registry is signed in to with both: {"username": "acme", "password_secret": "REGISTRY_TOKEN"}`})
		return
	case d.LiveRun == nil:
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "it has no version live to push: deploy it first"})
		return
	}
	if was := s.Deploy.pushes[d.ID]; was != nil && was.State == api.ImagePushing {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "a push of it is under way: wait for it to end"})
		return
	}
	run := *d.LiveRun
	if body.Run != "" {
		if !slices.ContainsFunc(s.Deploy.runs[d.ID], func(x api.DeployRun) bool { return x.ID == body.Run && (x.Kept || x.ID == run) }) {
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "that version is no longer kept: it keeps the live version and the two before it"})
			return
		}
		run = body.Run
	}
	if s.Deploy.pushes == nil {
		s.Deploy.pushes = map[string]*api.DeployImage{}
	}
	img := &api.DeployImage{Object: "deploy_image", ID: s.newID("dpi_"), State: api.ImagePushing, To: to, Run: run,
		StartedAt: s.Now().UTC().Format(time.RFC3339Nano)}
	s.Deploy.pushes[d.ID] = img
	s.Deploy.pushAsked = append(s.Deploy.pushAsked, body)
	reply(w, 202, img)
}

// Its newest push, ended at the first look: pushed - the image the registry keeps it as made up of its push, and for a version
// of code the base it was put on - or failed, as PushFails says.
func (s *Server) deploymentImage(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	img := s.Deploy.pushes[d.ID]
	if img == nil {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "it has not been pushed as an image: push it first (POST /v1/deployments/" + d.ID + "/image)"})
		return
	}
	if img.State == api.ImagePushing {
		ended := s.Now().UTC().Format(time.RFC3339Nano)
		img.EndedAt = &ended
		if s.Deploy.PushFails != "" {
			img.State, img.Failure = api.ImageFailed, api.Ptr(s.Deploy.PushFails)
		} else {
			img.State = api.ImagePushed
			img.Digest = api.Ptr(fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(img.ID+" "+img.To))))
			img.SizeBytes = api.Ptr(int64(48 << 20))
			if d.Source.Kind != "image" && (d.Dockerfile == nil || *d.Dockerfile == "") {
				img.Base = api.Ptr("node:22-trixie-slim")
			}
		}
	}
	reply(w, 200, img)
}

// An image's name as a registry names it, in full - Docker Hub's named, a tag given where none is - and whether it is one, with a
// tag and no digest.
func imageFullName(s string) (string, bool) {
	if s == "" || len(s) > 255 || strings.ContainsAny(s, "@ \t\n") || strings.Contains(s, "://") {
		return "", false
	}
	name, tag := s, "latest"
	if i := strings.LastIndex(s, ":"); i > strings.LastIndex(s, "/") {
		name, tag = s[:i], s[i+1:]
	}
	if name == "" || tag == "" {
		return "", false
	}
	parts := strings.Split(name, "/")
	if len(parts) == 1 || !strings.ContainsAny(parts[0], ".:") && parts[0] != "localhost" {
		if len(parts) == 1 {
			parts = append([]string{"library"}, parts...)
		}
		parts = append([]string{"docker.io"}, parts...)
	}
	return strings.Join(parts, "/") + ":" + tag, true
}
