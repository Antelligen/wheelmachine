package main

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A deployment's disk, a tool to read it, to add it, to change it and to remove it. The hosted server's are its own copies of
// these, in the same words (tools.json).

// What the tool says of a disk, as deploy_app and deploy_service ask for one too.
const diskWords = "A disk keeps its files through every deploy, rollback, restart and sleep: its code finds it at its path and in " +
	"$DATA_DIR. Its size comes out of its space, at no other price. A change applies at once, or as its app next starts while it " +
	"is paused (applied is false until then). One with a disk runs one instance, and a deploy of it stops the live version " +
	"before the new one starts. A preview gets an empty disk of its own."

// A disk asked for as a service is made: deploy_app's and deploy_service's.
const pDeployDisk = `"disk":{"type":"object","properties":{"path":{"type":"string","maxLength":200,"description":"The folder its code sees it at; /data when left out."},"size_gb":{"type":"integer","minimum":1,"maximum":10,"description":"Its size in GB; 5 when left out."}},"description":"` +
	diskWords + `"}`

const (
	pDiskPath = `"path":{"type":"string","maxLength":200,"description":"The folder its code sees it at, such as /data."}`
	pDiskSize = `"size_gb":{"type":"integer","minimum":1,"maximum":10,"description":"Its size in GB."}`
)

func diskTools() []tool {
	return []tool{
		define("get_disk", "Read a deployment's disk",
			"A deployment's disk: its path, its size and how much of it is used, and whether its last change has applied. One with "+
				"none is not found. "+diskWords,
			object([]string{"deployment"}, pDeployment),
			reads, getDisk),
		define("add_disk", "Add a disk to a deployment",
			"Give a deployment a disk: at path, /data when left out, of size_gb, 5 when left out. One with a disk already is refused: "+
				"change_disk changes it. "+diskWords,
			object([]string{"deployment"}, pDeployment, pDiskPath, pDiskSize),
			makes, addDisk),
		define("change_disk", "Change a deployment's disk",
			"Change a deployment's disk: the folder its code sees it at (path), its size (size_gb), or both. Its files are kept. "+diskWords,
			object([]string{"deployment"}, pDeployment, pDiskPath, pDiskSize),
			changes, changeDisk),
		define("delete_disk", "Remove a deployment's disk",
			"Remove a deployment's disk, which deletes every file on it: only with the deployment's name in confirm. This cannot be undone.",
			object([]string{"deployment", "confirm"}, pDeployment,
				`"confirm":{"type":"string","description":"The deployment's name, as every file on its disk is deleted."}`),
			destroys, deleteDisk),
	}
}

type getDiskArgs struct {
	Deployment string `json:"deployment"`
}

func (a *getDiskArgs) check() error { return needDeployment(a.Deployment) }

type diskSetArgs struct {
	Deployment string  `json:"deployment"`
	Path       *string `json:"path"`
	SizeGB     *int    `json:"size_gb"`
}

type addDiskArgs struct{ diskSetArgs }

func (a *addDiskArgs) check() error { return needDeployment(a.Deployment) }

type changeDiskArgs struct{ diskSetArgs }

func (a *changeDiskArgs) check() error {
	if err := needDeployment(a.Deployment); err != nil {
		return err
	}
	if a.Path == nil && a.SizeGB == nil {
		return inputf("say what to change: path, size_gb or both")
	}
	return nil
}

type deleteDiskArgs struct {
	Deployment string `json:"deployment"`
	Confirm    string `json:"confirm"`
}

func (a *deleteDiskArgs) check() error {
	if err := needDeployment(a.Deployment); err != nil {
		return err
	}
	if strings.TrimSpace(a.Confirm) == "" {
		return inputf("say the deployment's name in confirm: every file on its disk is deleted")
	}
	return nil
}

// The deployment, and the project its disk is kept in.
func diskOf(ctx context.Context, c *api.Client, deployment string) (id, project string, err error) {
	if id, err = c.FindDeployment(ctx, deployment); err != nil {
		return "", "", err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return "", "", err
	}
	if d.DeployProject == nil {
		return "", "", inputf("%s is in no deploy project, so it has no disk", d.Name)
	}
	return id, *d.DeployProject, nil
}

func getDisk(ctx context.Context, c *api.Client, a *getDiskArgs) (any, error) {
	id, project, err := diskOf(ctx, c, a.Deployment)
	if err != nil {
		return nil, err
	}
	return c.GetDeployDisk(ctx, project, id)
}

func addDisk(ctx context.Context, c *api.Client, a *addDiskArgs) (any, error) {
	id, project, err := diskOf(ctx, c, a.Deployment)
	if err != nil {
		return nil, err
	}
	// (one it has already is changed by change_disk, never by this)
	_, err = c.GetDeployDisk(ctx, project, id)
	var e *api.Error
	switch {
	case err == nil:
		return nil, inputf("It has a disk already: change_disk changes its path or size.")
	case !errors.As(err, &e) || e.Status != http.StatusNotFound || e.Code != "not_found":
		return nil, err
	}
	return putDisk(ctx, c, project, id, a.diskSetArgs)
}

func changeDisk(ctx context.Context, c *api.Client, a *changeDiskArgs) (any, error) {
	id, project, err := diskOf(ctx, c, a.Deployment)
	if err != nil {
		return nil, err
	}
	// (one it does not have is added by add_disk, never by this)
	if _, err := c.GetDeployDisk(ctx, project, id); err != nil {
		return nil, err
	}
	return putDisk(ctx, c, project, id, a.diskSetArgs)
}

func putDisk(ctx context.Context, c *api.Client, project, id string, a diskSetArgs) (any, error) {
	k, err := c.PutDeployDisk(ctx, project, id, api.DeployDiskChange{Path: a.Path, SizeGB: a.SizeGB})
	if held, ok := heldAnswer(ctx, c, err); ok {
		return held, nil
	}
	if err != nil {
		return nil, err
	}
	return k, nil
}

func deleteDisk(ctx context.Context, c *api.Client, a *deleteDiskArgs) (any, error) {
	id, project, err := diskOf(ctx, c, a.Deployment)
	if err != nil {
		return nil, err
	}
	k, err := c.RemoveDeployDisk(ctx, project, id, a.Confirm)
	if held, ok := heldAnswer(ctx, c, err); ok {
		return held, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"deployment": id, "disk": nil, "removed": true, "applied": k.Applied}, nil
}
