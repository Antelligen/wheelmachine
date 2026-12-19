package fakeapi

import (
	"encoding/json"
	"net/http"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// Settings files, as the API answers them: POST /v1/deploy/config/check checks the files sent, or those of a repository at a
// branch (ConfigRepo), each problem by its line and column; asked of a deployment or a project's environment, it says what a
// deploy of them would change of each service a file describes - its variables against the file its live version read
// (ConfigLive), and what that file set that this one leaves out - the names it needs that it is not given, what Production lacks,
// with what adds it, and what no file describes. GET /v1/deployments/{deployment_id}/config writes the file of what runs: what
// differs from a new service, its secrets by name in needs, its plain variables with ?vars=1 - never one that looks like a
// secret, which is named in needs instead. Read back, it changes nothing. The API reads all a file may hold; the stand-in reads
// what the tests write - one-line values: texts, whole numbers, true or false, lists of texts and tables of one line, under
// [vars] and [services.<name>] tables - and compares build, start, port, before_start, health_path, health_timeout_s,
// auto_roll, keep_awake, watch, scaling and variables.

// configFake is what the fake keeps of settings files. The caller holds s.mu.
type configFake struct {
	// closed answers both routes 501 not_open, as the API does until settings files open
	closed bool
	// the files of each repository at each branch ("" for its default), with the commit they are at
	repos map[string]configRepo
	// the file each deployment's live version read, by its id
	live map[string]string
	// what each check was asked, in order
	asked []api.DeployConfigCheckAsk
}

type configRepo struct {
	commit string
	files  map[string]string
}

// ConfigClosed answers both routes not_open, as the API does until settings files open, or not.
func (s *Server) ConfigClosed(closed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config.closed = closed
}

// ConfigRepo gives a repository - a connection's (acme/shop) or a public one's address - these files at a branch ("" for its
// default), at the commit given.
func (s *Server) ConfigRepo(repo, branch, commit string, files map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config.repos == nil {
		s.config.repos = map[string]configRepo{}
	}
	s.config.repos[strings.ToLower(repo)+"@"+branch] = configRepo{commit: commit, files: files}
}

// ConfigLive says which file a deployment's live version read.
func (s *Server) ConfigLive(deployment, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config.live == nil {
		s.config.live = map[string]string{}
	}
	s.config.live[deployment] = text
}

// ConfigAsked is each check asked, in order.
func (s *Server) ConfigAsked() []api.DeployConfigCheckAsk {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.config.asked)
}

func (s *Server) configRoutes(mux *http.ServeMux) {
	for pattern, fn := range map[string]http.HandlerFunc{
		"POST /v1/deploy/config/check":               s.checkConfig,
		"GET /v1/deployments/{deployment_id}/config": s.deploymentConfig,
	} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			s.mu.Lock()
			deployClosed, closed := s.Deploy.Closed, s.config.closed
			s.mu.Unlock()
			switch {
			case deployClosed:
				refuse(w, r, Refusal{Status: 501, Code: "not_open", Detail: "Deploy is not open yet"})
			case closed:
				refuse(w, r, Refusal{Status: 501, Code: "not_open", Detail: "Settings in wheelmachine.toml are not open yet"})
			default:
				fn(w, r)
			}
		})
	}
}

// -- reading a file --------------------------------------------------------------------------------------------------

// A value of a file, where it and its key are, and what it is.
type configValue struct {
	line, column, key int
	kind              string // text, number, bool, list or table
	text              string
	number            int
	on                bool
	list              []string
	table             map[string]configValue
}

// A table of a file: its keys in the order written, and the line of its heading.
type configTable struct {
	keys  []string
	value map[string]configValue
	line  int
}

func (t *configTable) set(key string, v configValue) {
	if t.value == nil {
		t.value = map[string]configValue{}
	}
	if _, ok := t.value[key]; !ok {
		t.keys = append(t.keys, key)
	}
	t.value[key] = v
}

// A file read: its tables by their names ("" for its top), and what is wrong with it.
type configRead struct {
	tables   map[string]*configTable
	problems []api.DeployConfigProblem
}

func (c *configRead) problem(line, column int, setting, words string) {
	p := api.DeployConfigProblem{Line: line, Column: column, Words: words}
	if setting != "" {
		p.Setting = api.Ptr(setting)
	}
	c.problems = append(c.problems, p)
}

// The names of a file's services' tables, in the order written; nil for a file without them, whose top is its one service's.
func (c *configRead) services() []string {
	var out []string
	for name := range c.tables {
		if rest, ok := strings.CutPrefix(name, "services."); ok && !strings.Contains(rest, ".") {
			out = append(out, rest)
		}
	}
	sort.Slice(out, func(i, j int) bool { return c.tables["services."+out[i]].line < c.tables["services."+out[j]].line })
	return out
}

// The table of a service's settings - the top of a file without tables, else its own - and its variables'; nil for none.
func (c *configRead) of(name string) (*configTable, *configTable) {
	if len(c.services()) == 0 {
		return c.tables[""], c.tables["vars"]
	}
	return c.tables["services."+name], c.tables["services."+name+".vars"]
}

// The settings a service's table holds, in the order a file lists them, each with the kind of value it takes.
var configSettings = []struct{ name, kind string }{{"runs_as", "text"}, {"build", "text"}, {"start", "text"}, {"port", "number"},
	{"before_start", "text"}, {"health_path", "text"}, {"health_timeout_s", "number"}, {"schedule", "text"}, {"time_limit_s", "number"},
	{"auto_roll", "bool"}, {"keep_awake", "bool"}, {"dockerfile", "text"}, {"watch", "list"}, {"needs", "list"}, {"scaling", "table"},
	{"vars", "table"}}

// Where a setting comes in that order - scaling's max after its min - as the API orders changes and what is kept.
func configOrder(name string) int {
	root, bound, _ := strings.Cut(name, ".")
	i := slices.IndexFunc(configSettings, func(s struct{ name, kind string }) bool { return s.name == root })
	if i < 0 {
		i = len(configSettings)
	}
	if bound == "max" {
		return 2*i + 1
	}
	return 2 * i
}

// What a value of the wrong kind is told, by its setting.
var configKindWords = map[string]string{"port": "port is a number, such as 3000", "health_timeout_s": "health_timeout_s is a number of seconds, from 10 to 900",
	"time_limit_s": "time_limit_s is a number of seconds", "auto_roll": "auto_roll is true or false", "keep_awake": "keep_awake is true or false",
	"watch": `watch is a list of patterns, such as ["api/**"]`, "needs": `needs is a list of names, such as ["DATABASE_URL"]`,
	"scaling": "scaling is a table, such as { min = 1, max = 2 }", "vars": "vars is a table of names and their values"}

// readConfig reads a file as the stand-in does.
func readConfig(text string) *configRead {
	c := &configRead{tables: map[string]*configTable{"": {}}}
	table := ""
	for n, raw := range strings.Split(text, "\n") {
		line := n + 1
		s := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(s)
		lead := len(s) - len(strings.TrimLeft(s, " \t"))
		switch {
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
			continue
		case strings.HasPrefix(trimmed, "["):
			name, ok := strings.CutSuffix(strings.TrimSpace(stripComment(trimmed)), "]")
			name = strings.TrimSpace(strings.TrimPrefix(name, "["))
			if !ok || name == "" || strings.ContainsAny(name, " \"'[]") {
				c.problem(line, lead+1, "", "a table's name is written as [name] or [services.web]")
				continue
			}
			table = name
			if c.tables[table] == nil {
				c.tables[table] = &configTable{line: line}
			}
			continue
		}
		eq := strings.Index(s, "=")
		key := ""
		if eq >= 0 {
			key = strings.TrimSpace(s[:eq])
		}
		if key == "" || strings.ContainsAny(key, " \"'") {
			c.problem(line, lead+1, "", "this line is not a setting: write it as name = value")
			continue
		}
		value := s[eq+1:]
		// (the column of the value's first letter, from 1)
		at := eq + 1 + len(value) - len(strings.TrimLeft(value, " \t")) + 1
		v, ok := configValueOf(strings.TrimSpace(stripComment(value)), line, at)
		if !ok {
			c.problem(line, at, key, "this value is not a text in quotes, a number, true or false, a list or a table")
			continue
		}
		v.key = lead + 1
		// (a dotted key is a table of one: scaling.min = 2)
		if first, rest, dotted := strings.Cut(key, "."); dotted && table != "vars" && !strings.HasSuffix(table, ".vars") {
			t := c.tables[table].value[first]
			if t.table == nil {
				t = configValue{line: line, column: lead + 1, key: lead + 1, kind: "table", table: map[string]configValue{}}
			}
			t.table[rest] = v
			c.tables[table].set(first, t)
			continue
		}
		c.tables[table].set(key, v)
	}
	c.check()
	return c
}

// A line's words without the comment at its end.
func stripComment(s string) string {
	quote := rune(0)
	for i, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote = r
		case quote == 0 && r == '#':
			return s[:i]
		}
	}
	return s
}

// A value as it is written, at a line and a column.
func configValueOf(s string, line, column int) (configValue, bool) {
	v := configValue{line: line, column: column}
	switch {
	case s == "true" || s == "false":
		v.kind, v.on = "bool", s == "true"
	case strings.HasPrefix(s, `"`) || strings.HasPrefix(s, "'"):
		text, ok := configText(s)
		if !ok {
			return v, false
		}
		v.kind, v.text = "text", text
	case strings.HasPrefix(s, "["):
		inner, ok := strings.CutSuffix(strings.TrimPrefix(s, "["), "]")
		if !ok {
			return v, false
		}
		v.kind = "list"
		for _, item := range splitTop(inner) {
			if strings.TrimSpace(item) == "" {
				continue
			}
			text, ok := configText(strings.TrimSpace(item))
			if !ok {
				return v, false
			}
			v.list = append(v.list, text)
		}
	case strings.HasPrefix(s, "{"):
		inner, ok := strings.CutSuffix(strings.TrimPrefix(s, "{"), "}")
		if !ok {
			return v, false
		}
		v.kind, v.table = "table", map[string]configValue{}
		for _, pair := range splitTop(inner) {
			if strings.TrimSpace(pair) == "" {
				continue
			}
			k, val, ok := strings.Cut(pair, "=")
			if !ok {
				return v, false
			}
			x, ok := configValueOf(strings.TrimSpace(val), line, column)
			if !ok {
				return v, false
			}
			v.table[strings.TrimSpace(k)] = x
		}
	default:
		n, err := strconv.Atoi(strings.ReplaceAll(s, "_", ""))
		if err != nil {
			return v, false
		}
		v.kind, v.number = "number", n
	}
	return v, true
}

// A text between double quotes, its escapes read, or between single quotes as it is.
func configText(s string) (string, bool) {
	if len(s) < 2 || s[0] != s[len(s)-1] {
		return "", false
	}
	if s[0] == '\'' {
		return s[1 : len(s)-1], !strings.Contains(s[1:len(s)-1], "'")
	}
	out, err := strconv.Unquote(s)
	return out, err == nil
}

// The items of a list or a table of one line, split at the commas outside quotes.
func splitTop(s string) []string {
	var out []string
	quote, from := rune(0), 0
	for i, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote = r
		case quote == 0 && r == ',':
			out = append(out, s[from:i])
			from = i + 1
		}
	}
	return append(out, s[from:])
}

// What is wrong with each setting of a service's table, and with each variable: never a value in the words.
func (c *configRead) check() {
	for name, t := range c.tables {
		service := name == "" || strings.HasPrefix(name, "services.") && !strings.Contains(strings.TrimPrefix(name, "services."), ".")
		vars := name == "vars" || strings.HasSuffix(name, ".vars")
		prefix := ""
		if name != "" {
			prefix = name + "."
		}
		for _, key := range t.keys {
			v := t.value[key]
			i := slices.IndexFunc(configSettings, func(s struct{ name, kind string }) bool { return s.name == key })
			switch {
			case vars && v.kind != "text":
				c.problem(v.line, v.column, prefix+key, "a variable's value is a text, in quotes")
			case vars && secretLike(key, v.text):
				c.problem(v.line, v.column, prefix+key, "the value of "+key+" looks like a secret: keep it in Secrets and name it in needs")
			case vars || !service:
			case i < 0:
				c.problem(v.line, v.key, prefix+key, key+" is not a setting")
			case configSettings[i].kind != v.kind:
				words := configKindWords[key]
				if words == "" {
					words = key + " is a text, in quotes"
				}
				c.problem(v.line, v.column, prefix+key, words)
			case key == "runs_as" && v.text != api.DeployRunsApp && v.text != api.DeployRunsWorker && v.text != api.DeployRunsJob:
				c.problem(v.line, v.column, prefix+key, "runs_as is app, worker or job")
			case key == "vars":
				for k, x := range v.table {
					if x.kind == "text" && secretLike(k, x.text) {
						c.problem(x.line, x.column, prefix+"vars."+k, "the value of "+k+" looks like a secret: keep it in Secrets and name it in needs")
					}
				}
			}
		}
	}
	sort.SliceStable(c.problems, func(i, j int) bool {
		a, b := c.problems[i], c.problems[j]
		return a.Line < b.Line || a.Line == b.Line && a.Column < b.Column
	})
}

// What looks like a secret, as the API reads a file: a key's or a token's form, or a value given to a name like a secret's.
var (
	secretForms = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}|\bgh[pousr]_[A-Za-z0-9]{30,}|\b(AKIA|ASIA)[A-Z0-9]{16}\b|-----BEGIN [A-Z ]*PRIVATE KEY-----`)
	secretNamed = regexp.MustCompile(`(?i)(^|[_.-])(TOKEN|SECRET|PASSWORD|PASSWD|PASSPHRASE)$` +
		`|(^|[_.-])(API|PRIVATE|ACCESS|SECRET|AUTH|SIGNING|ENCRYPTION|MASTER)[_.-]?KEY([_.-]|$)`)
)

func secretLike(name, value string) bool {
	return secretForms.MatchString(value) || strings.TrimSpace(value) != "" && secretNamed.MatchString(name)
}

// A service's settings as a table of a file says them: its text, number, whether it is on, or its list, by setting.
func (t *configTable) text(key string) (string, bool) {
	if t == nil {
		return "", false
	}
	v, ok := t.value[key]
	return v.text, ok && v.kind == "text"
}

func (t *configTable) number(key string) (int, bool) {
	if t == nil {
		return 0, false
	}
	v, ok := t.value[key]
	return v.number, ok && v.kind == "number"
}

func (t *configTable) on(key string) (bool, bool) {
	if t == nil {
		return false, false
	}
	v, ok := t.value[key]
	return v.on, ok && v.kind == "bool"
}

func (t *configTable) list(key string) ([]string, bool) {
	if t == nil {
		return nil, false
	}
	v, ok := t.value[key]
	return v.list, ok && v.kind == "list"
}

// Its variables, by name: those of its own table of them and those of its vars = { ... }.
func varsOf(t, vars *configTable) map[string]configValue {
	out := map[string]configValue{}
	if t != nil {
		for k, x := range t.value["vars"].table {
			out[k] = x
		}
	}
	if vars != nil {
		for _, k := range vars.keys {
			out[k] = vars.value[k]
		}
	}
	return out
}

// -- the check -------------------------------------------------------------------------------------------------------

func (s *Server) checkConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Files *[]struct {
			Path *string `json:"path"`
			Text *string `json:"text"`
		} `json:"files"`
		Source        *api.DeployConfigSource `json:"source"`
		Branch        *string                 `json:"branch"`
		Deployment    *string                 `json:"deployment"`
		DeployProject *string                 `json:"deploy_project"`
		Environment   *string                 `json:"environment"`
	}
	if !decode(w, r, &body, false) {
		return
	}
	bad := func(status int, code, detail string) {
		refuse(w, r, Refusal{Status: status, Code: code, Detail: detail})
	}
	switch {
	case body.Source != nil && body.Files != nil:
		bad(400, "invalid_request", "give files, or a source to read them from: not both")
		return
	case body.Branch != nil && body.Source == nil:
		bad(400, "invalid_request", "branch is the branch of a source to read the files from: give the source too")
		return
	case body.Deployment != nil && (body.DeployProject != nil || body.Environment != nil):
		bad(400, "invalid_request", "give a deployment, or a deploy_project and its environment: not both")
		return
	case body.Environment != nil && body.DeployProject == nil:
		bad(400, "invalid_request", "environment is an environment of a deploy_project: give the project too")
		return
	}
	asked := api.DeployConfigCheckAsk{Source: body.Source}
	for _, p := range []struct{ to, from *string }{{&asked.Branch, body.Branch}, {&asked.Deployment, body.Deployment},
		{&asked.DeployProject, body.DeployProject}, {&asked.Environment, body.Environment}} {
		if p.from != nil {
			*p.to = *p.from
		}
	}
	type sent struct{ path, text string }
	var files []sent
	if body.Source == nil {
		if body.Files == nil || len(*body.Files) == 0 {
			bad(400, "invalid_request", `files are the files to check, each with its path and its text: {"files": [{"path": "wheelmachine.toml", "text": "port = 8080"}]}`)
			return
		}
		if len(*body.Files) > 50 {
			bad(413, "too_large", "at most 50 files are checked at once")
			return
		}
		seen := map[string]bool{}
		for _, f := range *body.Files {
			if f.Path == nil || strings.TrimSpace(*f.Path) == "" {
				bad(400, "invalid_request", "each file has its path in the code, such as wheelmachine.toml or api/wheelmachine.toml")
				return
			}
			p := strings.TrimPrefix(*f.Path, "./")
			switch {
			case strings.HasPrefix(p, "/") || slices.Contains(strings.Split(p, "/"), ".."):
				bad(400, "invalid_request", strconv.Quote(p)+": a path cannot climb out with .., nor begin with /")
				return
			case seen[p]:
				bad(400, "invalid_request", strconv.Quote(p)+" is sent twice: send each file once")
				return
			case f.Text == nil:
				bad(400, "invalid_request", strconv.Quote(p)+" has no text: send what is written in it")
				return
			case len(*f.Text) > 64<<10:
				bad(413, "too_large", strconv.Quote(p)+" is longer than 64 KB, the most that is read")
				return
			}
			seen[p] = true
			files = append(files, sent{p, *f.Text})
			asked.Files = append(asked.Files, api.DeployConfigFileSent{Path: p, Text: *f.Text})
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config.asked = append(s.config.asked, asked)
	// what it is asked of: a deployment, or a project's environment
	var services []*api.Deployment
	var project *projectHere
	production := false
	switch {
	case body.Deployment != nil:
		i := slices.IndexFunc(s.Deploy.list, func(d *api.Deployment) bool { return d.ID == *body.Deployment })
		if i < 0 {
			bad(404, "not_found", "no such deployment")
			return
		}
		if s.Deploy.list[i].Source.Kind == "image" {
			bad(409, "conflict", "It runs a ready-made image, which has no code to hold a file of its settings.")
			return
		}
		services = []*api.Deployment{s.Deploy.list[i]}
	case body.DeployProject != nil:
		p, ok := s.projectHereAt(*body.DeployProject)
		if !ok {
			bad(404, "not_found", "no such deploy project")
			return
		}
		env := p.env
		if body.Environment != nil {
			env = *body.Environment
			if env != p.env && !slices.ContainsFunc(s.Deploy.envs[p.id], func(e api.DeployEnvironment) bool { return e.ID == env }) {
				bad(404, "not_found", "no such environment in this project")
				return
			}
		}
		production, project = env == p.env, &p
		for _, d := range p.services {
			if text(d.Environment) == env && d.Kind != "preview" {
				services = append(services, d)
			}
		}
	}
	// (each service of the code the files are of: every one with code for files sent, one of that very repository for a source)
	repo := ""
	if body.Source != nil {
		repo = text(body.Source.Repo)
		if body.Source.URL != nil {
			repo = strings.TrimSuffix(*body.Source.URL, ".git")
		}
	}
	ofCode := func(d *api.Deployment) bool {
		switch {
		case d.Source.Kind == "image":
			return false
		case body.Source == nil:
			return true
		case body.Source.URL != nil:
			return d.Source.Kind == "url" && strings.EqualFold(strings.TrimSuffix(text(d.Source.URL), ".git"), repo)
		}
		return d.Source.Kind == "repo" && strings.EqualFold(text(d.Source.Repo), repo)
	}
	var commit *string
	if body.Source != nil {
		if body.Deployment != nil && !ofCode(services[0]) {
			bad(400, "invalid_request", "this service is built from another repository: give its own source, or send its files")
			return
		}
		branch := ""
		if body.Branch != nil {
			branch = *body.Branch
		}
		at, ok := s.config.repos[strings.ToLower(repo)+"@"+branch]
		switch {
		case !ok && branch == "":
			bad(404, "not_found", "there's no branch in "+repo+" yet: push to it first")
			return
		case !ok:
			bad(404, "not_found", "there's no branch "+branch+" in "+repo)
			return
		}
		commit = api.Ptr(at.commit)
		var paths []string
		for p := range at.files {
			paths = append(paths, p)
		}
		sort.Slice(paths, func(i, j int) bool {
			di, dj := strings.Count(paths[i], "/"), strings.Count(paths[j], "/")
			return di < dj || di == dj && paths[i] < paths[j]
		})
		for _, p := range paths {
			files = append(files, sent{p, at.files[p]})
		}
	}
	out := api.DeployConfigCheck{Object: "deploy_config_check", OK: true, Commit: commit, Files: make([]api.DeployConfigFile, len(files))}
	reads := make([]*configRead, len(files))
	at := map[string]int{}
	for i, f := range files {
		reads[i] = readConfig(f.text)
		out.Files[i] = api.DeployConfigFile{Path: f.path, Problems: append([]api.DeployConfigProblem{}, reads[i].problems...)}
		at[f.path] = i
	}
	if body.Deployment != nil || project != nil {
		said, undescribed, missing := []api.DeployConfigService{}, []api.DeployConfigUndescribed{}, []api.DeployConfigMissing{}
		taken, named := map[string]bool{}, map[string]bool{}
		for _, d := range services {
			named[d.Name] = true
		}
		for _, d := range services {
			if !ofCode(d) {
				continue
			}
			file := path.Join(text(d.Root), api.DeployConfigName)
			i, there := at[file]
			if there && len(reads[i].problems) > 0 {
				// (its file is to be put right first: its problems say how)
				continue
			}
			var t, vars *configTable
			if there {
				t, vars = reads[i].of(d.Name)
			}
			if t == nil && vars == nil {
				undescribed = append(undescribed, api.DeployConfigUndescribed{Service: d.ID, Name: d.Name, File: file})
				continue
			}
			taken[file+"#"+d.Name], taken[file+"#"] = true, true
			said = append(said, s.configAgainst(d, file, t, vars))
		}
		if project != nil && production {
			for i, f := range files {
				if len(reads[i].problems) > 0 {
					continue
				}
				folder := path.Dir(f.path)
				if folder == "." {
					folder = ""
				}
				tables := reads[i].services()
				if tables == nil {
					if taken[f.path+"#"] {
						continue
					}
					tables = []string{""}
				}
				for _, table := range tables {
					if table != "" && (taken[f.path+"#"+table] || named[table]) {
						continue
					}
					missing = append(missing, configMissing(reads[i], f.path, folder, table, body.Source, body.Branch, repo))
				}
			}
		}
		sort.SliceStable(said, func(i, j int) bool { return said[i].Name < said[j].Name })
		sort.SliceStable(undescribed, func(i, j int) bool { return undescribed[i].Name < undescribed[j].Name })
		sort.SliceStable(missing, func(i, j int) bool { return missing[i].File < missing[j].File })
		out.Services, out.Missing, out.Undescribed = &said, &missing, &undescribed
	}
	for _, f := range out.Files {
		out.OK = out.OK && len(f.Problems) == 0
	}
	reply(w, 200, out)
}

// What a deploy of its file would change of a service: each setting its table sets otherwise than it is, in the words a change
// that waits is said in, its variables last - the file's over what it is given, against what its live version's file gave; what
// that file set that this one leaves out; and the names it needs that it is not given. The caller holds s.mu.
func (s *Server) configAgainst(d *api.Deployment, file string, t, vars *configTable) api.DeployConfigService {
	x := api.DeployConfigService{Service: d.ID, Name: d.Name, File: file, Changes: []api.DeployConfigChange{}, Kept: []string{}, NeedsMissing: []string{}}
	change := func(setting string, line int, before, after any, words string) {
		ch := api.DeployConfigChange{Setting: setting, Words: words}
		if line > 0 {
			ch.Line = api.Ptr(line)
		}
		if !strings.HasPrefix(setting, "vars.") {
			ch.Before, _ = json.Marshal(before)
			ch.After, _ = json.Marshal(after)
		}
		x.Changes = append(x.Changes, ch)
	}
	lineOf := func(key string) int {
		if t == nil {
			return 0
		}
		return t.value[key].line
	}
	textChange := func(key, now, words string) {
		if v, ok := t.text(key); ok && v != now {
			change(key, lineOf(key), now, v, words)
		}
	}
	textChange("build", text(d.Build), "Build command changes")
	textChange("start", text(d.Start), "Start command changes")
	if v, ok := t.number("port"); ok && v != d.Port {
		change("port", lineOf("port"), d.Port, v, "Port: "+strconv.Itoa(d.Port)+" → "+strconv.Itoa(v))
	}
	if v, ok := t.text("before_start"); ok && v != text(d.BeforeStart) {
		words := "Command before it starts changes"
		switch {
		case text(d.BeforeStart) == "":
			words = "Command before it starts: none → set"
		case v == "":
			words = "Command before it starts: set → none"
		}
		change("before_start", lineOf("before_start"), text(d.BeforeStart), v, words)
	}
	// (a health path is not one a deployment says here: the one its live version's file set, else its page's)
	health := ""
	if live, ok := s.config.live[d.ID]; ok {
		liveTable, _ := readConfig(live).of(d.Name)
		health, _ = liveTable.text("health_path")
	}
	textChange("health_path", health, "Health check changes")
	if v, ok := t.number("health_timeout_s"); ok {
		was := 0
		if d.HealthTimeoutS != nil {
			was = *d.HealthTimeoutS
		}
		if v != was {
			change("health_timeout_s", lineOf("health_timeout_s"), d.HealthTimeoutS, v, "Health check timeout: "+timeoutWords(was)+" → "+timeoutWords(v))
		}
	}
	if v, ok := t.on("auto_roll"); ok && v != d.AutoRoll {
		words := "No longer rolled back by itself"
		if v {
			words = "Rolled back by itself if it crashes 3 times in 10 minutes"
		}
		change("auto_roll", lineOf("auto_roll"), d.AutoRoll, v, words)
	}
	if v, ok := t.on("keep_awake"); ok && v != d.KeepAwake {
		change("keep_awake", lineOf("keep_awake"), d.KeepAwake, v, map[bool]string{true: "Kept awake", false: "Sleeps when idle"}[v])
	}
	if v, ok := t.list("watch"); ok && !slices.Equal(v, d.Watch) {
		change("watch", lineOf("watch"), d.Watch, v, "Watch paths: "+watchWords(d.Watch)+" → "+watchWords(v))
	}
	if t != nil && d.Scaling != nil {
		for _, bound := range []struct {
			name, words string
			now         int
		}{{"min", "Fewest instances", d.Scaling.Min}, {"max", "Most instances", d.Scaling.Max}} {
			if v, ok := t.value["scaling"].table[bound.name]; ok && v.kind == "number" && v.number != bound.now {
				change("scaling."+bound.name, v.line, bound.now, v.number, bound.words+": "+strconv.Itoa(bound.now)+" → "+strconv.Itoa(v.number))
			}
		}
	}
	sort.SliceStable(x.Changes, func(i, j int) bool { return configOrder(x.Changes[i].Setting) < configOrder(x.Changes[j].Setting) })

	// its variables: the file's own over what it is given, against what its live version's file gave
	var was map[string]configValue
	var liveTable *configTable
	if text, ok := s.config.live[d.ID]; ok {
		var liveVars *configTable
		liveTable, liveVars = readConfig(text).of(d.Name)
		was = varsOf(liveTable, liveVars)
	}
	now := varsOf(t, vars)
	type source struct {
		value       string
		fromSecrets bool
	}
	given := func(name string) *source {
		if v, ok := s.Deploy.vars[d.ID][name]; ok {
			value, plain := v["value"].(string)
			return &source{value: value, fromSecrets: !plain}
		}
		if slices.Contains(d.Secrets, name) {
			return &source{fromSecrets: true}
		}
		return nil
	}
	var names []string
	for _, of := range []map[string]configValue{was, now} {
		for name := range of {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	for _, name := range names {
		before, after := given(name), given(name)
		if v, ok := was[name]; ok {
			before = &source{value: v.text}
		}
		if v, ok := now[name]; ok {
			after = &source{value: v.text}
		}
		words := "Variable " + name + " is added"
		switch {
		case before == nil && after == nil || before != nil && after != nil && *before == *after:
			continue
		case after == nil:
			words = "Variable " + name + " is removed"
		case before != nil:
			words = "Variable " + name + " changes"
		case after.fromSecrets:
			words = "Variable " + name + " is added, from Secrets"
		}
		change("vars."+name, now[name].line, nil, nil, words)
	}
	// what its live version's file set that this one leaves out: each keeps its value
	if liveTable != nil {
		var said map[string]configValue
		if t != nil {
			said = t.value
		}
		for _, key := range liveTable.keys {
			_, still := said[key]
			switch {
			case key == "runs_as" || key == "needs" || key == "vars":
			case key == "scaling":
				for bound := range liveTable.value[key].table {
					if _, still := said[key].table[bound]; !still {
						x.Kept = append(x.Kept, "scaling."+bound)
					}
				}
			case !still:
				x.Kept = append(x.Kept, key)
			}
		}
		sort.SliceStable(x.Kept, func(i, j int) bool {
			a, b := configOrder(x.Kept[i]), configOrder(x.Kept[j])
			return a < b || a == b && x.Kept[i] < x.Kept[j]
		})
	}
	// the names it needs that it would start without
	if needs, ok := t.list("needs"); ok {
		for _, n := range needs {
			if given(n) == nil && now[n].kind == "" && !slices.Contains(x.NeedsMissing, n) {
				x.NeedsMissing = append(x.NeedsMissing, n)
			}
		}
	}
	return x
}

// A time as a change says it: "Off", "45 s", "5 min", "1 h 30 min".
func timeoutWords(seconds int) string {
	if seconds <= 0 {
		return "Off"
	}
	h, m, sec := seconds/3600, seconds%3600/60, seconds%60
	var parts []string
	if h > 0 {
		parts = append(parts, strconv.Itoa(h)+" h")
	}
	if m > 0 {
		parts = append(parts, strconv.Itoa(m)+" min")
	}
	if sec > 0 || len(parts) == 0 {
		parts = append(parts, strconv.Itoa(sec)+" s")
	}
	return strings.Join(parts, " ")
}

// Watch paths as a change says them: every file, or how many patterns.
func watchWords(watch []string) string {
	switch len(watch) {
	case 0:
		return "every file"
	case 1:
		return "1 pattern"
	}
	return strconv.Itoa(len(watch)) + " patterns"
}

// A service a file describes that Production has not, with what POST .../services takes to add it as the file says: its name -
// its table's, its folder's last part, or its repository's; none for one at the top of files sent - its folder, and for a
// repository, its source and the branch asked.
func configMissing(c *configRead, file, folder, table string, src *api.DeployConfigSource, branch *string, repo string) api.DeployConfigMissing {
	t, _ := c.of(table)
	var name *string
	switch {
	case table != "":
		name = api.Ptr(table)
	case folder != "":
		name = api.Ptr(path.Base(folder))
	case src != nil:
		name = api.Ptr(path.Base(repo))
	}
	add := api.DeployConfigAdd{Name: name, Kind: api.DeployRunsApp}
	if v, ok := t.text("runs_as"); ok {
		add.Kind = v
	}
	if src != nil {
		add.Source, add.Branch = src, branch
	}
	if folder != "" {
		add.Root = api.Ptr(folder)
	}
	for key, to := range map[string]**string{"build": &add.Build, "dockerfile": &add.Dockerfile, "start": &add.Start, "before_start": &add.BeforeStart,
		"health_path": &add.HealthPath, "schedule": &add.Schedule} {
		if v, ok := t.text(key); ok {
			*to = api.Ptr(v)
		}
	}
	for key, to := range map[string]**int{"port": &add.Port, "health_timeout_s": &add.HealthTimeoutS, "time_limit_s": &add.TimeLimitS} {
		if v, ok := t.number(key); ok {
			*to = api.Ptr(v)
		}
	}
	if v, ok := t.on("keep_awake"); ok {
		add.KeepAwake = api.Ptr(v)
	}
	if v, ok := t.list("watch"); ok {
		add.Watch = v
	}
	return api.DeployConfigMissing{Name: name, File: file, Add: add}
}

// -- the file of what runs -------------------------------------------------------------------------------------------

func (s *Server) deploymentConfig(w http.ResponseWriter, r *http.Request) {
	vars := false
	switch r.URL.Query().Get("vars") {
	case "", "0", "false":
	case "1", "true":
		vars = true
	default:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "vars is true or false"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	if d.Source.Kind == "image" {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "It runs a ready-made image, which has no code to hold a file of its settings."})
		return
	}
	at := path.Join(text(d.Root), api.DeployConfigName)
	// (in a table of its own where another service of its environment is built from the same folder of the same repository)
	shared := (d.Source.Kind == "repo" || d.Source.Kind == "url") && slices.ContainsFunc(s.Deploy.list, func(x *api.Deployment) bool {
		return x.ID != d.ID && text(x.DeployProject) == text(d.DeployProject) && text(x.Environment) == text(d.Environment) &&
			x.Source.Kind == d.Source.Kind && text(x.Source.Repo) == text(d.Source.Repo) && text(x.Source.URL) == text(d.Source.URL) &&
			text(x.Root) == text(d.Root)
	})
	quoted := func(s string) string {
		if strings.ContainsAny(s, `"\`) && !strings.Contains(s, "'") {
			return "'" + s + "'"
		}
		return strconv.Quote(s)
	}
	runsAs := or(d.RunsAs, api.DeployRunsApp)
	images := d.Dockerfile != nil
	var keys, plain []string
	if runsAs != api.DeployRunsApp {
		keys = append(keys, "runs_as = "+quoted(runsAs))
	}
	if b := text(d.Build); b != "" && !images {
		keys = append(keys, "build = "+quoted(b))
	}
	if st := text(d.Start); st != "" {
		keys = append(keys, "start = "+quoted(st))
	}
	if runsAs == api.DeployRunsApp && d.Port > 0 {
		keys = append(keys, "port = "+strconv.Itoa(d.Port))
	}
	if b := text(d.BeforeStart); b != "" {
		keys = append(keys, "before_start = "+quoted(b))
	}
	if d.HealthTimeoutS != nil && *d.HealthTimeoutS > 0 && runsAs == api.DeployRunsApp {
		keys = append(keys, "health_timeout_s = "+strconv.Itoa(*d.HealthTimeoutS))
	}
	if runsAs == api.DeployRunsJob && text(d.Schedule) != "" {
		keys = append(keys, "schedule = "+quoted(text(d.Schedule)))
	}
	if runsAs == api.DeployRunsJob && d.TimeLimitS != nil && *d.TimeLimitS != 3600 {
		keys = append(keys, "time_limit_s = "+strconv.Itoa(*d.TimeLimitS))
	}
	if d.AutoRoll && runsAs != api.DeployRunsJob {
		keys = append(keys, "auto_roll = true")
	}
	if !d.KeepAwake && runsAs != api.DeployRunsJob {
		keys = append(keys, "keep_awake = false")
	}
	if images && text(d.Dockerfile) != "Dockerfile" {
		keys = append(keys, "dockerfile = "+quoted(text(d.Dockerfile)))
	}
	if len(d.Watch) > 0 && d.Source.Kind == "repo" {
		list := make([]string, len(d.Watch))
		for i, p := range d.Watch {
			list[i] = quoted(p)
		}
		keys = append(keys, "watch = ["+strings.Join(list, ", ")+"]")
	}
	needs := slices.Clone(d.Secrets)
	var names []string
	for name := range s.Deploy.vars[d.ID] {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		value, isPlain := s.Deploy.vars[d.ID][name]["value"].(string)
		switch {
		case !vars || !isPlain:
		case secretLike(name, value):
			needs = append(needs, name)
		default:
			plain = append(plain, name+" = "+quoted(value))
		}
	}
	slices.Sort(needs)
	if needs = slices.Compact(needs); len(needs) > 0 {
		list := make([]string, len(needs))
		for i, n := range needs {
			list[i] = strconv.Quote(n)
		}
		keys = append(keys, "needs = ["+strings.Join(list, ", ")+"]")
	}
	if d.Scaling != nil && runsAs == api.DeployRunsApp {
		var bounds []string
		if d.Scaling.Min != 1 {
			bounds = append(bounds, "min = "+strconv.Itoa(d.Scaling.Min))
		}
		if d.Scaling.Max != 1 {
			bounds = append(bounds, "max = "+strconv.Itoa(d.Scaling.Max))
		}
		if len(bounds) > 0 {
			keys = append(keys, "scaling = { "+strings.Join(bounds, ", ")+" }")
		}
	}
	var b strings.Builder
	b.WriteString("# " + at + ": how " + d.Name + " builds and runs. Each deploy reads it.\n")
	in := ""
	if shared {
		in = "services." + d.Name + "."
		b.WriteString("\n[services." + d.Name + "]\n")
	}
	for _, k := range keys {
		b.WriteString(k + "\n")
	}
	if len(plain) > 0 {
		b.WriteString("\n[" + in + "vars]\n")
		for _, v := range plain {
			b.WriteString(v + "\n")
		}
	}
	reply(w, 200, api.DeployConfigWritten{Object: "deploy_config_written", Path: at, Text: b.String()})
}
