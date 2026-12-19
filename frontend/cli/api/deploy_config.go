package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Settings in a service's own code: a wheelmachine.toml beside it, which each deploy of it reads (POST /v1/deploy/config/check,
// GET /v1/deployments/{id}/config). The file is read by Deploy alone: what checks it, what a deploy of it would change and
// the file of what runs are all the API's answers.

// DeployConfigOpen says whether settings files are open: until they are, wm's help names none of their commands, wm deploy
// says nothing of a folder's file, and the API answers their routes not_open.
const DeployConfigOpen = false

// DeployConfigName is the file's name, at the top of a service's code: a repository's, its folder's, or the files sent.
const DeployConfigName = "wheelmachine.toml"

// The most of a file the API reads. A longer one is sent cut one byte past it, for the API to say so.
const deployConfigMost = 64 << 10

// DeployConfigFileSent is a file to check: its path in the code, such as web/wheelmachine.toml, and what is written in it.
type DeployConfigFileSent struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

// DeployConfigSource is a repository to read the files from: one of the account's connections (Connection and Repo), or a
// public one's address (URL).
type DeployConfigSource struct {
	Connection *string `json:"connection,omitempty"`
	Repo       *string `json:"repo,omitempty"`
	URL        *string `json:"url,omitempty"`
}

// DeployConfigCheckAsk is what CheckDeployConfig asks: the files sent (Files), or a repository to read them from (Source, at
// Branch or its default) - one of the two; and, to say what a deploy of them would change, a deployment, or a project
// (DeployProject) and its environment (its Production when empty).
type DeployConfigCheckAsk struct {
	Files         []DeployConfigFileSent `json:"files,omitempty"`
	Source        *DeployConfigSource    `json:"source,omitempty"`
	Branch        string                 `json:"branch,omitempty"`
	Deployment    string                 `json:"deployment,omitempty"`
	DeployProject string                 `json:"deploy_project,omitempty"`
	Environment   string                 `json:"environment,omitempty"`
}

// DeployConfigCheck is what the check found: whether every file checks out, and each file's problems; and, asked of a
// deployment or a project, what a deploy of them would change of each service a file describes, the services they describe
// that the project's Production has not (Missing), and those no file describes (Undescribed) - nil for a check of files
// alone. For a repository, the commit its files were read at.
type DeployConfigCheck struct {
	Object      string                     `json:"object"`
	OK          bool                       `json:"ok"`
	Commit      *string                    `json:"commit,omitempty"`
	Files       []DeployConfigFile         `json:"files"`
	Services    *[]DeployConfigService     `json:"services,omitempty"`
	Missing     *[]DeployConfigMissing     `json:"missing,omitempty"`
	Undescribed *[]DeployConfigUndescribed `json:"undescribed,omitempty"`
}

// DeployConfigFile is one file checked, by its path, with what is wrong with it: none where it checks out.
type DeployConfigFile struct {
	Path     string                `json:"path"`
	Problems []DeployConfigProblem `json:"problems"`
}

// DeployConfigProblem is one thing wrong with a file: where it is, the setting it is of (nil where none is plain), and what
// is wrong, in words that never repeat a value of the file.
type DeployConfigProblem struct {
	Line    int     `json:"line"`
	Column  int     `json:"column"`
	Setting *string `json:"setting"`
	Words   string  `json:"words"`
}

// DeployConfigService is a service a file describes, and what a deploy of the file would change of it: each setting, what
// the file of its live version set that this one leaves out (it keeps its value), and the names it needs that it would not
// be given.
type DeployConfigService struct {
	Service      string               `json:"service"`
	Name         string               `json:"name"`
	File         string               `json:"file"`
	Changes      []DeployConfigChange `json:"changes"`
	Kept         []string             `json:"kept"`
	NeedsMissing []string             `json:"needs_missing"`
}

// DeployConfigChange is one setting a deploy of the file would change: as the file names it, its line (nil for a variable the
// file no longer gives), its value now and after (null for a variable, and for a command to a key that may not run its
// commands), and the change in words.
type DeployConfigChange struct {
	Setting string          `json:"setting"`
	Line    *int            `json:"line"`
	Before  json.RawMessage `json:"before"`
	After   json.RawMessage `json:"after"`
	Words   string          `json:"words"`
}

// DeployConfigMissing is a service the files describe that the project's Production has not: the name it would have (nil
// for a file without tables at the top of the files sent, which is named from its source as it is added), its file, and
// what AddDeployService takes to add it as the file says.
type DeployConfigMissing struct {
	Name *string         `json:"name"`
	File string          `json:"file"`
	Add  DeployConfigAdd `json:"add"`
}

// DeployConfigAdd is a service to add as its file says: its name, how it runs, its repository, folder and branch, and the
// settings it is made with - its commands only to a key that may run commands. Its variables and scaling come with its
// first deploy.
type DeployConfigAdd struct {
	Name           *string             `json:"name,omitempty"`
	Kind           string              `json:"kind"`
	Source         *DeployConfigSource `json:"source,omitempty"`
	Root           *string             `json:"root,omitempty"`
	Branch         *string             `json:"branch,omitempty"`
	Build          *string             `json:"build,omitempty"`
	Dockerfile     *string             `json:"dockerfile,omitempty"`
	Start          *string             `json:"start,omitempty"`
	BeforeStart    *string             `json:"before_start,omitempty"`
	Port           *int                `json:"port,omitempty"`
	HealthPath     *string             `json:"health_path,omitempty"`
	HealthTimeoutS *int                `json:"health_timeout_s,omitempty"`
	KeepAwake      *bool               `json:"keep_awake,omitempty"`
	Watch          []string            `json:"watch,omitempty"`
	Schedule       *string             `json:"schedule,omitempty"`
	TimeLimitS     *int                `json:"time_limit_s,omitempty"`
}

// Service is what AddDeployService takes to add it, as the file says: in Environment (its project's Production when empty).
func (a DeployConfigAdd) Service(environment string) DeployServiceCreate {
	val := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	in := DeployServiceCreate{Name: val(a.Name), Kind: a.Kind, Root: val(a.Root), Branch: val(a.Branch), Build: val(a.Build),
		Dockerfile: val(a.Dockerfile), Start: val(a.Start), BeforeStart: val(a.BeforeStart), HealthPath: val(a.HealthPath),
		KeepAwake: a.KeepAwake, Watch: a.Watch, Schedule: val(a.Schedule), Environment: environment}
	if a.Source != nil {
		in.Source = DeploySourceCreate{Connection: val(a.Source.Connection), Repo: val(a.Source.Repo), URL: val(a.Source.URL)}
	}
	if a.Port != nil {
		in.Port = *a.Port
	}
	if a.HealthTimeoutS != nil {
		in.HealthTimeoutS = *a.HealthTimeoutS
	}
	if a.TimeLimitS != nil {
		in.TimeLimitS = *a.TimeLimitS
	}
	return in
}

// DeployConfigUndescribed is a service no file describes, by where its file would be.
type DeployConfigUndescribed struct {
	Service string `json:"service"`
	Name    string `json:"name"`
	File    string `json:"file"`
}

// DeployConfigWritten is a service's file of settings as Deploy writes it from what runs, and where it goes in its code.
type DeployConfigWritten struct {
	Object string `json:"object"`
	Path   string `json:"path"`
	Text   string `json:"text"`
}

// CheckDeployConfig checks files of services' settings as a deploy checks them, and says every problem of each by its line and
// column; asked of a deployment or a project, what a deploy of them would change. Nothing is kept or changed. A repository
// (Source) is read by a key that may deploy from it.
func (c *Client) CheckDeployConfig(ctx context.Context, in DeployConfigCheckAsk) (*DeployConfigCheck, error) {
	var out DeployConfigCheck
	// (nothing is kept: asked again, it answers the same)
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/deploy/config/check", in: in, replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeploymentConfig is a deployment's file of settings, as Deploy writes it from what runs: what differs from a new service's
// settings, its secrets by name in needs, and its copies' differences in a table each; its plain variables too with vars,
// never one that looks like a secret, which is named in needs instead. Its commands only to a key that may run them.
func (c *Client) DeploymentConfig(ctx context.Context, deployment string, vars bool) (*DeployConfigWritten, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if vars {
		q.Set("vars", "1")
	}
	var out DeployConfigWritten
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments/" + id + "/config", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// FolderSettingsFiles is every wheelmachine.toml of a folder that a deploy of it would send - none that its .gitignore files
// or the options leave out, none of the names that stay here, never a link - by its path in the folder, the shallowest
// first; each read whole up to one byte past what the API reads.
func FolderSettingsFiles(dir string, o FolderOptions) ([]DeployConfigFileSent, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	rules := newFolderRules(root, o)
	var out []DeployConfigFileSent
	err = filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			rules.enter("")
			return nil
		}
		name := filepath.ToSlash(rel)
		switch {
		case e.IsDir() && rules.leftOut(name, true):
			return fs.SkipDir
		case e.IsDir():
			rules.enter(name)
			return nil
		case e.Name() != DeployConfigName || !e.Type().IsRegular() || rules.leftOut(name, false):
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		text, err := readRegular(path, info, deployConfigMost+1)
		if err != nil {
			return err
		}
		out = append(out, DeployConfigFileSent{Path: name, Text: text})
		return nil
	})
	if err != nil {
		return nil, err
	}
	// (the shallowest first, then by path: as a repository's are read)
	sort.SliceStable(out, func(i, j int) bool {
		di, dj := strings.Count(out[i].Path, "/"), strings.Count(out[j].Path, "/")
		return di < dj || di == dj && out[i].Path < out[j].Path
	})
	return out, nil
}

// FolderSettingsFile is the wheelmachine.toml at a folder's top, where a deploy of the folder sends one - not one its .gitignore
// files or the options leave out, never a link - read whole up to one byte past what the API reads; false for none.
func FolderSettingsFile(dir string, o FolderOptions) (string, bool, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false, err
	}
	rules := newFolderRules(root, o)
	rules.enter("")
	if rules.leftOut(DeployConfigName, false) {
		return "", false, nil
	}
	path := filepath.Join(root, DeployConfigName)
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", false, nil
	case err != nil:
		return "", false, err
	case !info.Mode().IsRegular():
		return "", false, nil
	}
	text, err := readRegular(path, info, deployConfigMost+1)
	if err != nil {
		return "", false, err
	}
	return text, true, nil
}

// SettingsFileOf reads one file named to be checked, at its path from the folder it is named from: a file, never a link -
// read whole up to one byte past what the API reads.
func SettingsFileOf(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a file: a file of settings is read only where it is one, never through a link", path)
	}
	return readRegular(path, info, deployConfigMost+1)
}
