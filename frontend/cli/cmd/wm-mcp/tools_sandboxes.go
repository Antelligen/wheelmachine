package main

import (
	"context"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A machine's sandboxes: a fork of it for an agent to work in, apart from it, without its secrets. The agent works
// there with run_command, read_file and write_file, the sandbox's id as the machine; sandbox_changes says what changed,
// and apply_sandbox copies it into the machine. Each tool is defined with the rest (tools.go); the hosted server's are its
// own copies of these, in the same words (tools.json). A machine and a sandbox are each named by an id or a name, as a
// machine is everywhere.

func needSandbox(s string) error {
	if strings.TrimSpace(s) == "" {
		return inputf("give the sandbox: its id (m_...) or its name")
	}
	return nil
}

type createSandboxArgs struct {
	Machine string       `json:"machine"`
	Name    string       `json:"name"`
	Agent   string       `json:"agent"`
	Doing   string       `json:"doing"`
	Secrets bool         `json:"secrets"`
	Network *api.Network `json:"network"`
	WaitS   *float64     `json:"wait_s"`
	Copy    string       `json:"copy"`
	Root    *bool        `json:"root"`
	DiskGB  *int         `json:"disk_gb"`
}

func (a *createSandboxArgs) check() error {
	// (with no machine, a new one from the template: what is of a machine's copy is left out of it)
	if a.Machine == "" && (a.Secrets || a.Copy != "") {
		return inputf("secrets and copy are of a machine's sandbox: give machine, or leave them out for one made from the template")
	}
	if err := checkNetwork(a.Network); err != nil {
		return err
	}
	if err := checkCopy(a.Copy); err != nil {
		return err
	}
	if a.DiskGB != nil && (*a.DiskGB < 20 || *a.DiskGB > 100) {
		return inputf("disk_gb is 20 to 100: a sandbox's disk is at least its machine's, 20 GB, and at most 100 GB")
	}
	return checkWait(a.WaitS)
}

// How a sandbox is made, as create_sandbox takes it: auto, files or live (or nothing: auto).
func checkCopy(copy string) error {
	switch copy {
	case "", "auto", "files", "live":
		return nil
	}
	return inputf("copy is auto, files or live, not %q", printable(copy))
}

func createSandbox(ctx context.Context, c *api.Client, a *createSandboxArgs) (any, error) {
	if a.Machine == "" {
		// (as its user, as a new machine runs, unless root says root)
		ask := api.SandboxFromTemplate{Name: a.Name, Agent: a.Agent, Doing: a.Doing, Network: a.Network, WaitS: a.WaitS, Root: a.Root != nil && *a.Root}
		if a.DiskGB != nil {
			ask.DiskGB = *a.DiskGB
		}
		return c.CreateSandboxFromTemplate(ctx, ask)
	}
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	ask := api.SandboxCreate{Name: a.Name, Agent: a.Agent, Doing: a.Doing, Secrets: a.Secrets, Network: a.Network, WaitS: a.WaitS, Copy: a.Copy,
		Root: a.Root}
	if a.DiskGB != nil {
		ask.DiskGB = *a.DiskGB
	}
	return c.CreateSandbox(ctx, id, ask)
}

// A machine named, or none: list_sandboxes lists the template's sandboxes with no machine given.
type maybeMachineArgs struct {
	Machine string `json:"machine"`
}

func (a *maybeMachineArgs) check() error { return nil }

func listSandboxes(ctx context.Context, c *api.Client, a *maybeMachineArgs) (any, error) {
	var list *api.SandboxList
	var err error
	if a.Machine == "" {
		list, err = c.ListTemplateSandboxes(ctx)
	} else {
		var id string
		if id, err = c.FindMachine(ctx, a.Machine); err != nil {
			return nil, err
		}
		list, err = c.ListSandboxes(ctx, id)
	}
	if err != nil {
		return nil, err
	}
	if list.Data == nil {
		list.Data = []api.Sandbox{}
	}
	return list, nil
}

type sandboxArgs struct {
	Sandbox string `json:"sandbox"`
}

func (a *sandboxArgs) check() error { return needSandbox(a.Sandbox) }

type sandboxChangesArgs struct {
	Sandbox string `json:"sandbox"`
	Diff    *bool  `json:"diff"`
}

func (a *sandboxChangesArgs) check() error { return needSandbox(a.Sandbox) }

func sandboxChanges(ctx context.Context, c *api.Client, a *sandboxChangesArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Sandbox)
	if err != nil {
		return nil, err
	}
	// (the lines changed are asked for unless diff is false: the API's own default)
	return c.GetSandboxChanges(ctx, id, a.Diff == nil || *a.Diff)
}

type applySandboxArgs struct {
	Sandbox    string            `json:"sandbox"`
	OnConflict string            `json:"on_conflict"`
	Choose     map[string]string `json:"choose"`
	DryRun     bool              `json:"dry_run"`
	Keep       bool              `json:"keep"`
}

func (a *applySandboxArgs) check() error {
	if err := needSandbox(a.Sandbox); err != nil {
		return err
	}
	switch a.OnConflict {
	case "", api.ConflictStop, api.ConflictMachine, api.ConflictSandbox, api.ConflictBoth:
	default:
		return inputf("on_conflict is stop, machine, sandbox or both, not %q", a.OnConflict)
	}
	for path, way := range a.Choose {
		switch way {
		case api.ConflictMachine, api.ConflictSandbox, api.ConflictBoth:
		default:
			return inputf("choose says machine, sandbox or both for each path, not %q for %s", way, path)
		}
	}
	return nil
}

func applySandbox(ctx context.Context, c *api.Client, a *applySandboxArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Sandbox)
	if err != nil {
		return nil, err
	}
	return c.ApplySandbox(ctx, id, api.SandboxApply{OnConflict: a.OnConflict, Choose: a.Choose, DryRun: a.DryRun, Keep: a.Keep})
}

func updateSandbox(ctx context.Context, c *api.Client, a *sandboxArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Sandbox)
	if err != nil {
		return nil, err
	}
	return c.UpdateSandbox(ctx, id)
}

func keepSandbox(ctx context.Context, c *api.Client, a *sandboxArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Sandbox)
	if err != nil {
		return nil, err
	}
	return c.KeepSandbox(ctx, id)
}

func saveSandbox(ctx context.Context, c *api.Client, a *sandboxArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Sandbox)
	if err != nil {
		return nil, err
	}
	return c.SaveSandbox(ctx, id)
}

func listSandboxSaves(ctx context.Context, c *api.Client, a *sandboxArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Sandbox)
	if err != nil {
		return nil, err
	}
	list, err := c.ListSandboxSaves(ctx, id)
	if err != nil {
		return nil, err
	}
	if list.Data == nil {
		list.Data = []api.SandboxSave{}
	}
	return list, nil
}

type rewindSandboxArgs struct {
	Sandbox string `json:"sandbox"`
	Save    string `json:"save"`
}

func (a *rewindSandboxArgs) check() error {
	if err := needSandbox(a.Sandbox); err != nil {
		return err
	}
	if strings.TrimSpace(a.Save) == "" {
		return inputf("give the save to rewind to: its id, as save_sandbox or list_sandbox_saves gives it")
	}
	return nil
}

func rewindSandbox(ctx context.Context, c *api.Client, a *rewindSandboxArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Sandbox)
	if err != nil {
		return nil, err
	}
	return c.RewindSandbox(ctx, id, a.Save)
}

func deleteSandbox(ctx context.Context, c *api.Client, a *sandboxArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Sandbox)
	if err != nil {
		return nil, err
	}
	if err := c.DeleteSandbox(ctx, id); err != nil {
		return nil, err
	}
	return map[string]any{"sandbox": id, "deleted": true}, nil
}
