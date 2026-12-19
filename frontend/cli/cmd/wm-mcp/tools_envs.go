package main

import (
	"context"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A deploy project's environments, a tool for each thing done with them, as wm deployments envs does them. The hosted server's
// are its own copies of these, in the same words (tools.json).

// makes copies of a project's services, each charged as a service is and answering at an address of its own
var copiesEnv = annotations{DestructiveHint: true, OpenWorldHint: true}

const pEnvironment = `"environment":{"type":"string","minLength":1,"description":"The environment: its name, such as staging, or its id (den_...)."}`

func envTools() []tool {
	return []tool{
		define("list_environments", "List a project's environments",
			"A deploy project's environments: Production, each copy of it such as staging, and each pull request's preview, with "+
				"their services. Answers "+`{"object":"list","data":[environment...],"next":null}.`,
			object([]string{"deploy_project"}, pDeployProject),
			reads, listEnvironments),
		define("copy_environment", "Copy a project's environment",
			"Copy a deploy project's Production - or another of its environments, with from - into a new one such as staging. It "+
				"holds a copy of each service it copies, with its settings, its plain variables and its secrets by name, each deployed "+
				"at once from the version live there - nothing fetched or built - and answering at an address of its own, "+
				"https://<name>-<project>.run.wheelmachine.ai; it has no domain, and what it copies is left as it is. Answers the "+
				"environment as soon as it is made, with its services by id: follow each with get_deployment. Each service of it is "+
				"charged as every service is, and an account holds only so many copies and previews at once: one more is refused, "+
				"saying how many.",
			object([]string{"deploy_project", "name"}, pDeployProject,
				`"name":{"type":"string","minLength":1,"description":"The new environment's name: small letters, digits and single dashes, at most 20, such as staging."}`,
				`"from":{"type":"string","minLength":1,"description":"The environment it copies, by its name or id; Production when left out."}`),
			copiesEnv, copyEnvironment),
		define("get_environment", "Get a project's environment",
			"One of a deploy project's environments as it is now, by its name or id: its kind - production, a copy or a pull "+
				"request's preview - what it was copied from, and its services.",
			object([]string{"deploy_project", "environment"}, pDeployProject, pEnvironment),
			reads, getEnvironment),
		define("delete_environment", "Delete a project's environment",
			"Delete one of a deploy project's environments, with every service of it and all their files. This cannot be undone. "+
				"Production goes only with its project.",
			object([]string{"deploy_project", "environment"}, pDeployProject, pEnvironment),
			destroys, deleteEnvironment),
	}
}

type listEnvsArgs struct {
	DeployProject string `json:"deploy_project"`
}

func (a *listEnvsArgs) check() error { return needDeployProject(a.DeployProject) }

type copyEnvArgs struct {
	DeployProject string `json:"deploy_project"`
	Name          string `json:"name"`
	From          string `json:"from"`
}

func (a *copyEnvArgs) check() error {
	if err := needDeployProject(a.DeployProject); err != nil {
		return err
	}
	if strings.TrimSpace(a.Name) == "" {
		return inputf("say the new environment's name, such as staging")
	}
	return nil
}

type envArgs struct {
	DeployProject string `json:"deploy_project"`
	Environment   string `json:"environment"`
}

type getEnvArgs struct{ envArgs }

func (a *getEnvArgs) check() error {
	return a.checkFor("say which environment: its name or id (den_...)")
}

type deleteEnvArgs struct{ envArgs }

func (a *deleteEnvArgs) check() error {
	return a.checkFor("say which environment to delete: its name or id (den_...)")
}

func (a *envArgs) checkFor(none string) error {
	if err := needDeployProject(a.DeployProject); err != nil {
		return err
	}
	if strings.TrimSpace(a.Environment) == "" {
		return inputf("%s", none)
	}
	return nil
}

func listEnvironments(ctx context.Context, c *api.Client, a *listEnvsArgs) (any, error) {
	p, _, err := projectToAddTo(ctx, c, a.DeployProject)
	if err != nil {
		return nil, err
	}
	list, err := c.ListDeployEnvironments(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []api.DeployEnvironment{}
	}
	return api.Page[api.DeployEnvironment]{Object: "list", Data: list}, nil
}

func copyEnvironment(ctx context.Context, c *api.Client, a *copyEnvArgs) (any, error) {
	p, _, err := projectToAddTo(ctx, c, a.DeployProject)
	if err != nil {
		return nil, err
	}
	in := api.DeployEnvironmentCreate{Name: strings.TrimSpace(a.Name)}
	if a.From != "" {
		if in.From, err = c.FindDeployEnvironment(ctx, p.ID, a.From); err != nil {
			return nil, err
		}
	}
	return c.CreateDeployEnvironment(ctx, p.ID, in)
}

func getEnvironment(ctx context.Context, c *api.Client, a *getEnvArgs) (any, error) {
	p, _, err := projectToAddTo(ctx, c, a.DeployProject)
	if err != nil {
		return nil, err
	}
	env, err := c.FindDeployEnvironment(ctx, p.ID, a.Environment)
	if err != nil {
		return nil, err
	}
	return c.GetDeployEnvironment(ctx, p.ID, env)
}

func deleteEnvironment(ctx context.Context, c *api.Client, a *deleteEnvArgs) (any, error) {
	p, _, err := projectToAddTo(ctx, c, a.DeployProject)
	if err != nil {
		return nil, err
	}
	env, err := c.FindDeployEnvironment(ctx, p.ID, a.Environment)
	if err != nil {
		return nil, err
	}
	if err := c.DeleteDeployEnvironment(ctx, p.ID, env); err != nil {
		return nil, err
	}
	return map[string]any{"environment": env, "deleted": true}, nil
}
