package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"wheelmachine/frontend/cli/api"
)

// The protocol revisions spoken.
//
// The latest revision at modelcontextprotocol.io, 2026-07-28, has no handshake: each request carries its version
// and the client's capabilities in params._meta, results carry resultType, and server/discover says what a server
// speaks. Clients of the revisions before it open with initialize and are served for the rest of the process as
// the version agreed; initialize gets the version it asks for when it is one of those, else the newest of them.
const latestVersion = "2026-07-28"

var (
	perRequestVersions = []string{latestVersion}
	handshakeVersions  = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}
)

func supportedVersions() []string {
	return append(slices.Clone(perRequestVersions), handshakeVersions...)
}

// JSON-RPC's codes, and the one MCP defines for a version it does not speak.
const (
	codeParse              = -32700
	codeInvalidRequest     = -32600
	codeMethodNotFound     = -32601
	codeInvalidParams      = -32602
	codeUnsupportedVersion = -32022
)

const (
	metaVersion      = "io.modelcontextprotocol/protocolVersion"
	metaCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaServerInfo   = "io.modelcontextprotocol/serverInfo"
)

// The longest message read; a tool's arguments (a file written) can be large, but not without end.
const maxMessage = 64 << 20

// What every agent is told the moment it connects, before it does anything: how Wheelmachine is made - a person's machines,
// and the sandboxes its agents work in - the rules that hold, and the tools for each part (the owner, 29 Nov: every agent
// knows the architecture before it starts, with nobody telling it). Served as is by the hosted server too (mcp_tools.json).
const instructions = "Wheelmachine gives a person their own computers in the cloud, called machines, and gives their agents " +
	"sandboxes. Know this before you start. A machine is the person's own computer: their files, their programs, their " +
	"desktop. A sandbox is a live copy of one of their machines, made for an agent in about a second, with its files and " +
	"its running programs, and none of its secrets unless they are asked for: you work there, freely. You never run " +
	"commands in a person's machine itself, nor read or write its files: make a sandbox of it (create_sandbox), work in " +
	"the sandbox (run_command, read_file, write_file, take_screenshot, use_screen, with the sandbox's id as the machine), " +
	"and when the work is done, apply it (apply_sandbox). Your changes then land in the machine at once, all of them or " +
	"none, and the person can undo them for 24 hours. Where the machine changed the same lines meanwhile, nothing lands: " +
	"your sandbox is brought up to date with those lines marked, and the answer shows each clashing region and the " +
	"machine's own change - fix the marked lines and apply again. sandbox_changes shows what you changed; save_sandbox " +
	"and rewind_sandbox go back to an earlier point; delete_sandbox throws the work away. You may make, pause and delete " +
	"a person's machines; one you delete is kept 24 hours for the person to bring back. In a machine or a sandbox, " +
	"commands start in work/ (its work folder) and home/ is its home folder, both on its own disk, with its whole system: " +
	"what you install stays, and df / shows the room left; Docker runs inside; its user has sudo with no password, and a " +
	"command runs as root with root on run_command, or by default in a machine or sandbox made with root (root false runs " +
	"it as its user there). create_sandbox's disk_gb gives a sandbox a bigger disk. A sandbox nothing has used for about half a minute sleeps, its " +
	"memory let go, and wakes on its next command; a job (start_job) or a program talking over the network keeps it " +
	"awake. A sandbox is charged while it is awake, and costs nothing asleep; a machine is charged by the second while " +
	"it runs: pause or stop machines that are not in use. For many steps at once - ten sandboxes, a command in each, the " +
	"results gathered - use run_code (Code Mode) rather than one call at a time. run_ci and watch_ci run a repository's " +
	"checks on Wheelflow's own CI machines, made for CI and CD alone: warm copies of its worker, 2 CPUs and 8 GB for a " +
	"repository set up now (setup_ci, set_ci; list_sizes lists them under ci); its runs can also do part of their work on " +
	"computers of the person's own, linked as its runners (list_ci_runners; ask_for_ci_runner asks the person for one). Run its " +
	"checks there, not in a sandbox. " +
	"list_repositories and open_pull_request work with the person's code; list_code shows the account's code hosts and the " +
	"repositories given to your teams, and list_team_repositories one team's. In an organisation, its owners and admins connect " +
	"GitHub, GitLab or Bitbucket and give repositories to teams, as a team's full managers may: a member and their agents reach " +
	"their own team's repositories alone, and ask for another with ask_for_repository, which a person above them decides. In " +
	"a person's own account, the person connects and gives, and a connection they make gives their teams every repository it " +
	"reaches. Those who connect, and their agents, make a new private repository for a team with make_repository. In a " +
	"sandbox, git works on the repositories its team was given. " +
	"A machine's commands get the account's secrets it was given as environment variables, so a command there can read " +
	"them; these tools name secrets, and never take a value. Errors come back as results with isError and the API's " +
	"code. search_docs looks in the docs: use it rather than guess a flag, a route or a limit."

// What a client is told: Deploy's words with its tools, once they are offered.
func serverInstructions() string {
	if deployListed {
		return instructions + " " + deployInstructions
	}
	return instructions
}

type implementation struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version"`
	// its icon, which MCP's revisions since 2025-11-25 let a server name: an app that lists the server beside its name shows it
	Icons []icon `json:"icons,omitempty"`
}

type icon struct {
	Src      string   `json:"src"`
	MimeType string   `json:"mimeType"`
	Sizes    []string `json:"sizes"`
}

// Wheelmachine's icon, at the API's address: the PNGs, which every app that shows icons reads, largest first, then the
// drawing itself, for an app that reads SVG. None at an address that is not one, which the client refuses too.
func icons(base string) []icon {
	base = strings.TrimRight(base, "/")
	if u, err := url.Parse(base); err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil
	}
	return []icon{
		{Src: base + "/icon-512.png", MimeType: "image/png", Sizes: []string{"512x512"}},
		{Src: base + "/icon-192.png", MimeType: "image/png", Sizes: []string{"192x192"}},
		{Src: base + "/favicon.svg", MimeType: "image/svg+xml", Sizes: []string{"any"}},
	}
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  *string         `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

var nullID = json.RawMessage("null")

// era is how one request is served: the version, and whether it is of the revisions with no handshake.
type era struct {
	version string
	modern  bool
}

// A request being run, to cancel.
type running struct {
	cancel    context.CancelFunc
	cancelled atomic.Bool
}

type server struct {
	tools []tool
	// a team's databases' tools (tools_databases.go): called by name always, listed where databases are open (databasesOpenTo)
	databases []tool
	byName    map[string]*tool
	connect   func() (*api.Client, error)
	log       *log.Logger
	info      implementation
	grace     time.Duration // how long requests still running may finish after standard input ends

	outMu sync.Mutex
	out   *json.Encoder

	mu      sync.Mutex
	session string // the version agreed by initialize; "" before one
	running map[string]*running
	client  *api.Client
	// whether a team's databases are open to the account of the key `client` holds, as the API answered (databasesOpenTo)
	dbFor  *api.Client
	dbOpen bool

	wg    sync.WaitGroup
	calls chan struct{} // tool calls at once

	// whether CI's tools are listed and called: known once the API has answered the one call askCI makes as wm-mcp starts, and
	// shut where it answered that CI is not open (tools_ci.go). Nil where nothing was asked: they are listed.
	ciAsked chan struct{}
	ciShut  bool
}

func newServer(logger *log.Logger, connect func() (*api.Client, error)) *server {
	s := &server{tools: offered(), databases: databaseTools(), connect: connect, log: logger, grace: 30 * time.Second,
		running: map[string]*running{}, info: implementation{Name: "wheelmachine", Title: "Wheelmachine", Version: api.Version, Icons: icons(api.BaseURL(os.Getenv))},
		calls: make(chan struct{}, 16)}
	s.byName = make(map[string]*tool, len(s.tools)+len(s.databases))
	for i := range s.tools {
		s.byName[s.tools[i].Name] = &s.tools[i]
	}
	for i := range s.databases {
		s.byName[s.databases[i].Name] = &s.databases[i]
	}
	return s
}

// How long tools/list waits for the API to say whether a team's databases are open to the key's account.
const databasesAskTimeout = 10 * time.Second

// databasesOpenTo says whether a team's databases are open to the account of the key this server runs with, as the API says it:
// GET /v1/databases answers a list there - or 403, to a key that may not read them - and 501 not_open where they are not (404
// where the API has no such route). The hosted server lists their tools only where they are open, so that nothing tells an
// account of them before they open to it, and so does this one. It is asked once a key; where it cannot tell - no key, no
// answer, a key that does not work or a refusal of another kind - it says no, and asks again the next time.
func (s *server) databasesOpenTo(ctx context.Context) bool {
	c, err := s.apiClient()
	if err != nil {
		return false
	}
	s.mu.Lock()
	known, open := s.dbFor == c, s.dbOpen
	s.mu.Unlock()
	if known {
		return open
	}
	ctx, cancel := context.WithTimeout(ctx, databasesAskTimeout)
	defer cancel()
	_, err = c.Raw(ctx, http.MethodGet, "/v1/databases", url.Values{"limit": {"1"}}, nil)
	var e *api.Error
	switch {
	case err == nil, errors.As(err, &e) && e.Status == http.StatusForbidden:
		open = true
	case errors.As(err, &e) && (e.Status == http.StatusNotImplemented || e.Status == http.StatusNotFound):
		open = false
	default:
		return false
	}
	s.mu.Lock()
	s.dbFor, s.dbOpen = c, open
	s.mu.Unlock()
	return open
}

// serve reads a message a line from in and writes a message a line to out, until in ends. Requests still running
// then may finish, for a while; a cancelled context ends them at once.
func (s *server) serve(ctx context.Context, in io.Reader, out io.Writer) error {
	s.out = json.NewEncoder(out)
	s.out.SetEscapeHTML(false)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r := bufio.NewReaderSize(in, 64<<10)
	var failed error
	for {
		line, err := readMessage(r, maxMessage)
		if errors.Is(err, errTooLarge) {
			s.reply(nullID, nil, &rpcError{Code: codeInvalidRequest, Message: "Invalid Request: a message is at most 64 MiB"})
			continue
		}
		if len(bytes.TrimSpace(line)) > 0 {
			s.handle(ctx, line)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				failed = err
			}
			break
		}
	}
	finished := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-ctx.Done():
		<-finished
	case <-time.After(s.grace):
		cancel()
		<-finished
	}
	return failed
}

var errTooLarge = errors.New("message too large")

// readMessage reads one line; a line longer than limit is passed over whole and errTooLarge is returned for it.
func readMessage(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(line)+len(chunk) > limit {
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = r.ReadSlice('\n')
			}
			return nil, errTooLarge
		}
		line = append(line, chunk...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return bytes.TrimRight(line, "\r\n"), err
	}
}

func (s *server) reply(id json.RawMessage, result any, rerr *rpcError) {
	res := response{JSONRPC: "2.0", ID: id}
	if rerr != nil {
		res.Error = rerr
	} else {
		res.Result = result
	}
	s.outMu.Lock()
	defer s.outMu.Unlock()
	if err := s.out.Encode(res); err != nil {
		s.log.Printf("an answer could not be written: %v", err)
	}
}

func validID(id json.RawMessage) bool {
	var v any
	if json.Unmarshal(id, &v) != nil {
		return false
	}
	switch v.(type) {
	case string, float64:
		return true
	}
	return false
}

// idKey is a request's id as a key: its JSON, without spaces.
func idKey(id json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, id) != nil {
		return string(id)
	}
	return b.String()
}

func (s *server) handle(ctx context.Context, line []byte) {
	line = bytes.TrimSpace(line)
	if line[0] == '[' {
		s.reply(nullID, nil, &rpcError{Code: codeInvalidRequest, Message: "Invalid Request: batches are not taken; send one message a line"})
		return
	}
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		s.reply(nullID, nil, &rpcError{Code: codeParse, Message: "Parse error: the line is not a JSON object"})
		return
	}
	id := nullID
	if m.ID != nil && validID(m.ID) {
		id = m.ID
	}
	switch {
	case m.JSONRPC != "2.0":
		s.reply(id, nil, &rpcError{Code: codeInvalidRequest, Message: `Invalid Request: jsonrpc must be "2.0"`})
		return
	case m.Method == nil && (m.Result != nil || m.Error != nil):
		return // an answer: this server asks nothing, so there is nothing it answers
	case m.Method == nil:
		s.reply(id, nil, &rpcError{Code: codeInvalidRequest, Message: "Invalid Request: no method"})
		return
	case m.ID == nil:
		s.notify(*m.Method, m.Params)
		return
	case !validID(m.ID):
		s.reply(nullID, nil, &rpcError{Code: codeInvalidRequest, Message: "Invalid Request: an id is a string or a number"})
		return
	}
	method := *m.Method
	if method == "initialize" {
		// answered before the next line is read, so what follows is served as agreed
		res, rerr := s.initialize(m.Params)
		s.reply(id, res, rerr)
		return
	}
	key := idKey(id)
	ctx, cancel := context.WithCancel(ctx)
	run := &running{cancel: cancel}
	s.mu.Lock()
	if _, busy := s.running[key]; busy {
		s.mu.Unlock()
		cancel()
		s.reply(id, nil, &rpcError{Code: codeInvalidRequest, Message: "Invalid Request: a request with this id is still running"})
		return
	}
	s.running[key] = run
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		res, rerr := s.request(ctx, method, m.Params)
		s.mu.Lock()
		delete(s.running, key)
		s.mu.Unlock()
		if run.cancelled.Load() {
			return // a cancelled request is not answered
		}
		s.reply(id, res, rerr)
	}()
}

func (s *server) notify(method string, params json.RawMessage) {
	switch method {
	case "notifications/initialized":
	case "notifications/cancelled":
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(params, &p) != nil || p.RequestID == nil {
			return
		}
		s.mu.Lock()
		run := s.running[idKey(p.RequestID)]
		s.mu.Unlock()
		if run != nil {
			run.cancelled.Store(true)
			run.cancel()
		}
	}
	// any other notification asks nothing of this server
}

func (s *server) initialize(params json.RawMessage) (any, *rpcError) {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
		ClientInfo      *struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"clientInfo"`
	}
	if len(params) == 0 || json.Unmarshal(params, &p) != nil || p.ProtocolVersion == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "Invalid params: initialize needs a protocolVersion",
			Data: map[string]any{"supported": handshakeVersions}}
	}
	version := handshakeVersions[0]
	if slices.Contains(handshakeVersions, p.ProtocolVersion) {
		version = p.ProtocolVersion
	}
	s.mu.Lock()
	s.session = version
	s.mu.Unlock()
	who := "a client"
	if p.ClientInfo != nil {
		who = printable(p.ClientInfo.Name) + " " + printable(p.ClientInfo.Version) // as the client says, for the log only
	}
	s.log.Printf("initialized by %s: asked for %s, speaking %s", who, printable(p.ProtocolVersion), version)
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      s.info,
		"instructions":    serverInstructions(),
	}, nil
}

// printable is a word from the client, safe for a log line.
func printable(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, s)
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

var methods = []string{"ping", "server/discover", "tools/list", "tools/call"}

// request serves a request after the handshake, or one carrying its own version.
func (s *server) request(ctx context.Context, method string, params json.RawMessage) (any, *rpcError) {
	e, rerr := s.eraOf(method, params)
	if rerr != nil {
		return nil, rerr
	}
	var out map[string]any
	switch method {
	case "ping":
		out = map[string]any{}
	case "server/discover":
		out = map[string]any{"supportedVersions": supportedVersions(), "capabilities": map[string]any{"tools": map[string]any{"listChanged": false}},
			"instructions": serverInstructions(), "ttlMs": 3600000, "cacheScope": "public"}
	case "tools/list":
		out = map[string]any{"tools": s.listed(ctx)}
		if e.modern {
			// (the list is the key's own, as a team's databases are listed where they are open to its account alone: no cache gives
			// it another)
			out["ttlMs"], out["cacheScope"] = 3600000, "private"
		}
	case "tools/call":
		if out, rerr = s.call(ctx, params); rerr != nil {
			return nil, rerr
		}
	default:
		return nil, &rpcError{Code: codeMethodNotFound, Message: "Method not found: " + printable(method)}
	}
	if e.modern {
		out["resultType"] = "complete"
		out["_meta"] = map[string]any{metaServerInfo: s.info}
	}
	return out, nil
}

// eraOf is how a request is served: by the version in its _meta, else as the handshake agreed.
func (s *server) eraOf(method string, params json.RawMessage) (era, *rpcError) {
	var p struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	if len(params) > 0 && json.Unmarshal(params, &p) != nil {
		return era{}, &rpcError{Code: codeInvalidParams, Message: "Invalid params: params is an object, and its _meta an object"}
	}
	if raw, ok := p.Meta[metaVersion]; ok {
		var v string
		if json.Unmarshal(raw, &v) != nil {
			return era{}, &rpcError{Code: codeInvalidParams, Message: "Invalid params: " + metaVersion + " is a string"}
		}
		switch {
		case slices.Contains(perRequestVersions, v):
			var caps map[string]json.RawMessage
			if raw, ok := p.Meta[metaCapabilities]; !ok || json.Unmarshal(raw, &caps) != nil || caps == nil {
				return era{}, &rpcError{Code: codeInvalidParams,
					Message: "Invalid params: params._meta needs " + metaCapabilities + " (an empty object when the client has none)"}
			}
			return era{version: v, modern: true}, nil
		case slices.Contains(handshakeVersions, v):
			return era{version: v}, nil
		}
		return era{}, &rpcError{Code: codeUnsupportedVersion, Message: "Unsupported protocol version",
			Data: map[string]any{"supported": supportedVersions(), "requested": v}}
	}
	s.mu.Lock()
	agreed := s.session
	s.mu.Unlock()
	switch {
	case agreed != "":
		return era{version: agreed}, nil
	case method == "ping":
		return era{version: handshakeVersions[0]}, nil
	case !slices.Contains(methods, method):
		return era{}, &rpcError{Code: codeMethodNotFound, Message: "Method not found: " + printable(method)}
	}
	return era{}, &rpcError{Code: codeInvalidParams, Message: "Invalid params: no protocol version: send initialize first, or give " +
		metaVersion + " and " + metaCapabilities + " in params._meta",
		Data: map[string]any{"supported": supportedVersions()}}
}

// call runs a tool. What goes wrong in running it is a result with isError, for the model to read and act on; only
// a call that names no tool, or no known one, is refused as a request.
func (s *server) call(ctx context.Context, params json.RawMessage) (map[string]any, *rpcError) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if json.Unmarshal(params, &p) != nil || p.Name == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "Invalid params: tools/call needs the tool's name"}
	}
	t, ok := s.byName[p.Name]
	if ok && ciToolNames[p.Name] && s.ciClosed(ctx) {
		ok = false // (as the hosted server knows none of CI's tools while CI is not open)
	}
	if !ok {
		return nil, &rpcError{Code: codeInvalidParams, Message: "Unknown tool: " + printable(p.Name)}
	}
	args := bytes.TrimSpace(p.Arguments)
	if len(args) == 0 || string(args) == "null" {
		args = []byte("{}")
	}
	select {
	case s.calls <- struct{}{}:
		defer func() { <-s.calls }()
	case <-ctx.Done():
		return errorResult(ctx.Err()), nil
	}
	began := time.Now()
	value, err := t.run(ctx, s.apiClient, args)
	took := time.Since(began).Round(time.Millisecond)
	if err != nil {
		f := failureOf(err)
		if f.Status == 401 {
			// a key that does not work is let go: the next call reads the key again, as `wm login` may have kept a new one
			s.mu.Lock()
			s.client = nil
			s.mu.Unlock()
		}
		s.log.Printf("%s: %s after %s", t.Name, f.Code, took)
		return errorResult(err), nil
	}
	s.log.Printf("%s: done in %s", t.Name, took)
	if p, ok := value.(*pictured); ok {
		return map[string]any{"content": []any{p.image, text(compact(p.said))}, "isError": false}, nil
	}
	return map[string]any{"content": []any{text(compact(value))}, "isError": false}, nil
}

// errorResult is a tool's failure as a result the model reads: isError, and the API's code and detail.
func errorResult(err error) map[string]any {
	return map[string]any{"content": []any{text(compact(map[string]any{"error": failureOf(err)}))}, "isError": true}
}

// apiClient is made when first needed, and again after a failure, so a key kept by `wm login` after this
// server started is found.
func (s *server) apiClient() (*api.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		return s.client, nil
	}
	c, err := s.connect()
	if err != nil {
		return nil, err
	}
	s.client = c
	return c, nil
}

// content is a block of a tool's result: words, or a picture and its type.
type content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

func text(s string) content { return content{Type: "text", Text: s} }

// compact is a value as JSON with no spaces, characters as they are.
func compact(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return `{"error":{"code":"internal","detail":"the answer could not be written as JSON"}}`
	}
	return strings.TrimRight(b.String(), "\n")
}
