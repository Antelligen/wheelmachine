package fakeapi_test

import (
	"context"
	"errors"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// Detect, asked of an image by its name alone, says the size a deployment of it starts at where it names none, as the API does:
// MySQL's at ultra-2x-4gb, another at standard-2x-512mb, and nothing read of the image. Beside anything else it is refused.
func TestDetectOfAnImageSaysTheSizeItStartsAt(t *testing.T) {
	f := fakeapi.New(t)
	c, err := api.New(api.WithBaseURL(f.URL), api.WithKey(f.Key))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for image, want := range map[string]string{"mysql:8.4": "ultra-2x-4gb", "valkey/valkey:8.1": "standard-2x-512mb"} {
		guess, err := c.DetectDeployment(ctx, api.DeployDetect{Image: image})
		if err != nil || guess.Object != "deploy_guess" || guess.Size != want || guess.Runtime != "docker" || guess.Framework != nil ||
			guess.Build != "" || guess.Start != "" || guess.Port != 0 || guess.Dockerfile != nil || guess.Note != nil {
			t.Fatalf("%s: %+v %v", image, guess, err)
		}
	}
	for _, ask := range []api.DeployDetect{
		{Image: "mysql:8.4", Branch: "main"},
		{Image: "mysql:8.4", AsCode: true},
		{Image: "mysql:8.4", Source: &api.DeploySourceCreate{URL: "https://github.com/acme/shop"}},
	} {
		var refused *api.Error
		if _, err := c.DetectDeployment(ctx, ask); !errors.As(err, &refused) || refused.Status != 400 || refused.Code != api.CodeInvalidRequest {
			t.Fatalf("%+v: %v", ask, err)
		}
	}
}
