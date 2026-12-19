package main

import (
	"context"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A version of a deployment pushed to a registry as a standard container image, to run wherever containers run; or, asked with no
// to, its newest push as it stands. It changes nothing of the deployment, so it goes ahead by itself, as a read does. The hosted
// server's is its own copy of this, in the same words (tools.json).

func pushImageTool() tool {
	return define("push_image", "Push a version as an image",
		"Push a version of a deployment to a registry - GitHub's (ghcr.io), Docker Hub or the person's own - as a standard container "+
			"image, to run wherever containers run: docker run -p 3000:3000 -e PORT=3000 ghcr.io/acme/web:1. The live version, or run's: one "+
			"it keeps, the live version and the two before it (deployment_runs). A version of an image is pushed as that image, and one built "+
			"from a Dockerfile as the image its build made. Code is put on a public base that matches what it runs on - Node.js's, Python's, "+
			"Debian's for Go and Rust, Ubuntu's for anything else - with its start command and its port, and none of its variables or "+
			"secrets: give them where it runs (docker run -e). A system library its app needs beyond its base may need adding. The live "+
			"version goes on answering throughout. Only the person who deployed it can. Answers the push once it has ended, or after wait_s: "+
			"state pushed, with digest - what the registry keeps it as - or failed, and failure says why. Without to, its newest push, "+
			"waited for as wait_s says.",
		object([]string{"deployment"}, pDeployment,
			`"to":{"type":"string","minLength":1,"maxLength":255,"description":"Where it is pushed, as a registry names an image, with a tag: ghcr.io/acme/web:1, acme/web:1 on Docker Hub, or registry.example.com:5000/team/app:2. Never a digest: the registry gives that. Left out: its newest push, as it stands."}`,
			`"username":{"type":"string","minLength":1,"maxLength":255,"description":"With password_secret: the name its registry is signed in to with."}`,
			`"password_secret":{"type":"string","pattern":"^[A-Z_][A-Z0-9_]{0,63}$","description":"With username: the account's secret, by name - never a value (list_secrets) - that holds a token that may push to its registry. Needs a key with the cloud:secrets:write scope, of the whole account."}`,
			`"run":{"type":"string","description":"The run whose version to push (dpr_...): the live version, or one of the two before it; the live version when left out."}`,
			`"wait_s":{"type":"number","minimum":0,"maximum":600,"default":60,"description":"How long to wait for it to be pushed, in seconds, before answering with it still pushing: follow it with push_image and no to."}`),
		makesOutside, pushImage)
}

type pushImageArgs struct {
	Deployment     string   `json:"deployment"`
	To             *string  `json:"to"`
	Username       *string  `json:"username"`
	PasswordSecret *string  `json:"password_secret"`
	Run            *string  `json:"run"`
	WaitS          *float64 `json:"wait_s"`
}

func (a *pushImageArgs) check() error {
	if err := needDeployment(a.Deployment); err != nil {
		return err
	}
	switch {
	case a.To == nil && (a.Username != nil || a.PasswordSecret != nil || a.Run != nil):
		return inputf("username, password_secret and run are for a push: give to, where it goes, such as ghcr.io/acme/web:1")
	case (a.Username == nil) != (a.PasswordSecret == nil):
		return inputf("a registry is signed in to with both username and password_secret")
	case a.PasswordSecret != nil && !api.ValidSecretName(*a.PasswordSecret):
		return inputf("password_secret is a secret's name, never its value: capitals, digits and _, such as REGISTRY_TOKEN (list_secrets)")
	}
	return checkWait(a.WaitS)
}

// How often a push is looked at while it is waited for. (A variable for the tests; never set elsewhere.)
var pushImageEvery = 2 * time.Second

func pushImage(ctx context.Context, c *api.Client, a *pushImageArgs) (any, error) {
	id, err := c.FindDeployment(ctx, a.Deployment)
	if err != nil {
		return nil, err
	}
	var img *api.DeployImage
	if a.To == nil {
		img, err = c.DeploymentImage(ctx, id)
	} else {
		ask := api.PushImage{To: *a.To}
		if a.Username != nil {
			ask.Username, ask.PasswordSecret = *a.Username, *a.PasswordSecret
		}
		if a.Run != nil {
			ask.Run = *a.Run
		}
		img, err = c.PushDeploymentImage(ctx, id, ask)
	}
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(deployWaitOf(a.WaitS, 60))
	for img.State == api.ImagePushing && time.Now().Add(pushImageEvery).Before(deadline) {
		select {
		case <-ctx.Done():
			return img, nil
		case <-time.After(pushImageEvery):
		}
		now, err := c.DeploymentImage(ctx, id)
		if err != nil || now.ID != img.ID {
			// (it goes on whatever happens to the waiting: said as it stood)
			return img, nil
		}
		img = now
	}
	return img, nil
}
