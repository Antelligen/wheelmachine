package api

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// A deploy project's variables: what each deployment's app gets in its environment as it starts - a plain value, a secret by
// name from Secrets, or the address of a deployment of the same environment. A change of one waits for Deploy (DeployChanges), as every change
// made through a project does.

// DeployVar is a variable of a deploy project, as its deployments get it: one row a name and what it is, with the deployments
// that get it so. A secret's value is never in it.
type DeployVar struct {
	Object      string `json:"object"`
	Name        string `json:"name"`
	Environment string `json:"environment"`
	// its plain value; nil for a secret, and for an address another deployment sets
	Value       *string  `json:"value"`
	Secret      bool     `json:"secret"`       // its value is a secret, and is never shown
	FromSecrets bool     `json:"from_secrets"` // the secret of the same name, from Secrets: each start opens it there
	SetBy       *string  `json:"set_by"`       // the deployment whose address it is
	UsedBy      []string `json:"used_by"`      // the deployments that get it so, by id
	// for a value of a database of the account's it is linked to: which database, and which of its values - never the value;
	// nil for every other
	FromDatabase *DeployVarDatabase `json:"from_database"`
	// what its plain value names of the project's other services, each as service.VARIABLE - api.ADDRESS for
	// ${{api.ADDRESS}} - none for a value that names none; and that value with each resolved, as it would be deployed now
	// (nil for a value that names none, and where one cannot be resolved now: a variable named that is a secret now, a
	// service that is gone). It is resolved again at each deploy.
	References []string `json:"references"`
	Resolved   *string  `json:"resolved"`
	// a change of it that waits for Deploy, or is being deployed: the row shows it as it will be; nil for none
	Change *DeployVarChange `json:"change"`
	// when it last changed and who changed it: nil for a secret, whose list keeps neither
	ChangedAt *time.Time   `json:"changed_at"`
	ChangedBy *DeployVarBy `json:"changed_by"`
}

// DeployVarDatabase is where a variable a database gives comes from: the database, by its id and by its name as it is now (nil
// where it is gone, or in a team the key does not reach), and which value it is - address, or public_key.
type DeployVarDatabase struct {
	Database string  `json:"database"`
	Name     *string `json:"name"`
	Value    string  `json:"value"`
}

// DeployVarChange is a change of a variable that waits for Deploy, or is being deployed.
type DeployVarChange struct {
	// add: they get it once it is deployed; change: they get it so in place of what they get now; remove: they get it now,
	// and no longer once it is deployed
	Kind    string   `json:"kind"`
	State   string   `json:"state"`   // waiting or deploying
	Changes []string `json:"changes"` // the changes (chg_...), as ListDeployChanges lists them
}

// DeployVarBy is who changed a variable last.
type DeployVarBy struct {
	DeployChangeBy
	You bool `json:"you"` // it was you
}

// DeployVarSet is what a variable is to be: one of Value, FromSecrets or SetBy - and, to add one or to say which deployments
// get it, UsedBy. A secret's value is never sent here: it goes in Secrets, and FromSecrets names it. A plain Value may name
// another service of the environment and one of its variables, by the service's name - ${{api.ADDRESS}} its address,
// ${{api.PORT}} the port its app listens on, ${{api.PRIVATE_ADDRESS}} its name inside the project (api.internal),
// ${{api.LOG_LEVEL}} a variable of its own - resolved at each deploy.
type DeployVarSet struct {
	Name        string   `json:"name,omitempty"`
	Value       *string  `json:"value,omitempty"`
	FromSecrets bool     `json:"from_secrets,omitempty"`
	SetBy       string   `json:"set_by,omitempty"`
	UsedBy      []string `json:"used_by,omitempty"`
	Environment string   `json:"environment,omitempty"` // den_...; Production when empty
}

// ListDeployVars gives a deploy project's variables in an environment (den_...; Production, if none is given): one row a name
// and what it is, as its deployments will get it once what waits is deployed.
func (c *Client) ListDeployVars(ctx context.Context, project, environment string) ([]DeployVar, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if environment != "" {
		q.Set("environment", environment)
	}
	var out Page[DeployVar]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/projects/" + id + "/vars", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// AddDeployVar gives a variable to the deployments v.UsedBy names - added, or changed where one has it otherwise - as changes
// that wait for Deploy. It answers the variable's changes. Adding the same twice makes one change, so it may be sent again. As
// with every write of Deploy's, a call an agent's rules make wait for approval is a *WaitingForApproval, here and below.
func (c *Client) AddDeployVar(ctx context.Context, project string, v DeployVarSet) ([]DeployChange, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	var out Page[DeployChange]
	// (sent again, it makes the same change: one waits for each variable of each deployment)
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deploy/projects/" + id + "/vars", in: v, replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// ChangeDeployVar changes a variable, as changes that wait for Deploy: what it is, for every deployment that gets it; and,
// where v.UsedBy is given, which deployments get it - the others that do no longer.
func (c *Client) ChangeDeployVar(ctx context.Context, project, name string, v DeployVarSet) ([]DeployChange, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	n, err := segment("variable", name)
	if err != nil {
		return nil, err
	}
	var out Page[DeployChange]
	if err := c.decodeHeld(ctx, call{method: http.MethodPatch, path: "/v1/deploy/projects/" + id + "/vars/" + n, in: v, replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// RemoveDeployVar takes a variable from every deployment that gets it - or from the one deployment (dep_...) given - as a
// change that waits for Deploy; one that only waited to be added is let go at once.
func (c *Client) RemoveDeployVar(ctx context.Context, project, name, environment, deployment string) ([]DeployChange, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	n, err := segment("variable", name)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if environment != "" {
		q.Set("environment", environment)
	}
	if deployment != "" {
		q.Set("service", deployment)
	}
	var out Page[DeployChange]
	if err := c.decodeHeld(ctx, call{method: http.MethodDelete, path: "/v1/deploy/projects/" + id + "/vars/" + n, query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}
