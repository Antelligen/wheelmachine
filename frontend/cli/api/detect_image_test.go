package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Detect is asked of an image by its name alone - nothing of a source, files, a branch or how it is read sent beside it - and its
// answer read: the size a deployment of it starts at where it names none, MySQL's ultra-2x-4gb, with nothing read of the image.
func TestDetectIsAskedOfAnImageAloneAndSaysItsSize(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method+" "+r.URL.Path != "POST /v1/deployments/detect" {
			writeProblem(w, 404, CodeNotFound, "no such route", "")
			return
		}
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, string(raw))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"object":"deploy_guess","runtime":"docker","framework":null,"build":"","start":"","port":0,"note":null,` +
			`"dockerfile":null,"size":"ultra-2x-4gb"}`))
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	guess, err := c.DetectDeployment(context.Background(), DeployDetect{Image: "mysql:8.4"})
	if err != nil || guess.Size != "ultra-2x-4gb" || guess.Runtime != "docker" || guess.Framework != nil || guess.Build != "" || guess.Start != "" ||
		guess.Port != 0 || guess.Dockerfile != nil || guess.Note != nil {
		t.Fatalf("%+v %v", guess, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 || sent[0] != `{"image":"mysql:8.4"}` {
		t.Fatalf("detect of an image sent %q", sent)
	}
}
