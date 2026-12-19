package fakeapi

import (
	"bytes"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// Sandboxes, as the API answers them, for the tests of wm sandbox, wm run and wm-mcp's sandbox tools. A sandbox is a
// machine of its own, made from another as a fork is, with the machine's files as they were then kept beside it. What
// changed in it is its files against those: a folder of work/ holding .git/HEAD is a git repository, the rest of work/ is
// outside any, and a repository's .git/ and the folders of installed packages and caches are left out. Applying it writes
// its changes into the machine - merging a repository's text file line by line where the machine changed other lines of
// it - or answers the conflicts, with nothing written.

// keptSandbox is a sandbox as the fake holds it, by its own machine's id.
type keptSandbox struct {
	of      string // the machine it was made from
	agent   *api.SandboxAgent
	doing   *string
	secrets bool
	base    map[string][]byte // the machine's files when it was made, by path
	saves   []keptSave        // oldest first
	// when it is deleted for being quiet, said in the last hour before: nil for none said (DeleteSoon); Keep clears it
	deletesAt *time.Time
	kept      int // how many times it was kept
	log       []string
}

// keptSave is a save of a sandbox: what the API shows of it, and the sandbox's files as they were then.
type keptSave struct {
	api.SandboxSave
	files map[string][]byte
}

func (s *Server) sandboxRoutes(mux *http.ServeMux) {
	for pattern, fn := range map[string]http.HandlerFunc{
		"POST /v1/machines/{id}/sandboxes":            s.createSandbox,
		"GET /v1/machines/{id}/sandboxes":             s.listSandboxes,
		"GET /v1/sandboxes/{id}":                      s.getSandbox,
		"DELETE /v1/sandboxes/{id}":                   s.deleteSandbox,
		"GET /v1/sandboxes/{id}/changes":              s.sandboxChanges,
		"POST /v1/sandboxes/{id}/apply":               s.applySandbox,
		"POST /v1/sandboxes/{id}/saves":               s.saveSandbox,
		"GET /v1/sandboxes/{id}/saves":                s.listSandboxSaves,
		"POST /v1/sandboxes/{id}/rewind":              s.rewindSandbox,
		"POST /v1/sandboxes/{id}/keep":                s.keepSandbox,
		"GET /v1/sandboxes/{id}/log":                  s.sandboxLog,
		"POST /v1/sandboxes/{id}/update":              s.updateSandbox,
		"GET /v1/machines/{id}/applies":               s.listApplies,
		"POST /v1/machines/{id}/applies/{apply}/undo": s.undoApply,
	} {
		mux.HandleFunc(pattern, fn)
	}
}

// DeleteFile takes a file out of a machine, as a command run in it may: for the tests alone.
func (s *Server) DeleteFile(machine, path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.files, machine+" "+path)
}

func (s *Server) createSandbox(w http.ResponseWriter, r *http.Request) {
	src := s.machine(w, r)
	if src == nil {
		return
	}
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in struct {
		Name    *string      `json:"name"`
		Agent   string       `json:"agent"`
		Doing   *string      `json:"doing"`
		Secrets bool         `json:"secrets"`
		Network *api.Network `json:"network"`
		WaitS   *float64     `json:"wait_s"`
		Copy    string       `json:"copy"`
		Root    *bool        `json:"root"`
		DiskGB  *int         `json:"disk_gb"`
	}
	if !decode(w, r, &in, true) || !waitOK(w, r, in.WaitS) {
		return
	}
	switch in.Copy {
	case "", "auto", "files", "live":
	default:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "copy is auto, files or live"})
		return
	}
	disk := 20
	if in.DiskGB != nil {
		if *in.DiskGB < 20 || *in.DiskGB > 100 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "disk_gb is 20 to 100: a sandbox's disk is at least its machine's, 20 GB, and at most 100 GB"})
			return
		}
		disk = *in.DiskGB
	}
	if in.Name != nil && len(*in.Name) > 80 || len(in.Agent) > 40 || in.Doing != nil && len(*in.Doing) > 120 {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "a name is at most 80 characters, an agent 40 and what it is doing 120"})
		return
	}
	if rf := checkPolicy(in.Network); rf != nil {
		refuse(w, r, *rf)
		return
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case s.sandboxes[src.ID] != nil:
			return 0, nil, &Refusal{Status: 409, Code: "conflict", Detail: "This machine is a sandbox itself: make one of the machine it was made from."}
		}
		if s.sandboxes == nil {
			s.sandboxes = map[string]*keptSandbox{}
		}
		name := src.Name + "-sandbox"
		if in.Name != nil {
			name = *in.Name
		}
		m := s.newMachine(name, src.Project, maps.Clone(src.Labels))
		if src.CPUs != nil {
			resize(m, *src.CPUs)
		}
		// the machine's internet, unless another is asked; its secrets only when asked; as root as the machine is, unless asked
		m.Network = normPolicy(api.Network{Internet: src.Network.Internet, Allow: slices.Clone(src.Network.Allow)})
		if in.Network != nil {
			m.Network = normPolicy(*in.Network)
		}
		m.Root = src.Root
		if in.Root != nil {
			m.Root = *in.Root
		}
		sb := &keptSandbox{of: src.ID, secrets: in.Secrets, base: s.filesOf(src.ID)}
		if in.Secrets {
			m.Secrets = slices.Clone(src.Secrets)
		}
		if in.Agent != "" {
			sb.agent = &api.SandboxAgent{Name: in.Agent}
		}
		if in.Doing != nil && *in.Doing != "" {
			doing := *in.Doing
			sb.doing = &doing
		}
		for path, b := range sb.base {
			s.files[m.ID+" "+path] = b
		}
		s.sandboxes[m.ID] = sb
		m.Sandbox = &api.SandboxOf{Machine: src.ID, Agent: sb.agent, Doing: sb.doing}
		out := s.sandboxView(m, sb)
		live, frozen, ready := true, 3.1, 812.4
		out.Live, out.FrozenMS, out.ReadyMS = &live, &frozen, &ready
		// (with its memory, as the API makes one of a machine that is quick to copy - or of its files where asked so)
		copied, how := "live", "made with its memory: the programs it was running go on in it"
		if in.Copy == "files" {
			live, frozen = false, 0
			copied, how = "files", "made from its files: the programs it was running were not copied"
			out.FrozenMS = nil
		}
		out.Copy, out.How = &copied, &how
		out.DiskGB = &disk
		w.Header().Set("Location", "/v1/sandboxes/"+m.ID)
		return 201, out, nil
	})
}

// DeleteSoon says a sandbox is to be deleted at `at` for being quiet, as the API says it in the last hour before, until it is
// kept: for the tests alone.
func (s *Server) DeleteSoon(id string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sb := s.sandboxes[id]; sb != nil {
		sb.deletesAt = &at
		if m := s.find(id); m != nil && m.Sandbox != nil {
			m.Sandbox.DeletesAt = &at
		}
	}
}

// Kept is how many times a sandbox was kept.
func (s *Server) Kept(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sb := s.sandboxes[id]; sb != nil {
		return sb.kept
	}
	return 0
}

func (s *Server) keepSandbox(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, sb := s.sandboxAt(w, r); m != nil {
		sb.kept++
		sb.deletesAt = nil
		if m.Sandbox != nil {
			m.Sandbox.DeletesAt = nil
		}
		reply(w, 200, s.sandboxView(m, sb))
	}
}

// sandboxView is a sandbox as the API answers it. The lock held.
func (s *Server) sandboxView(m *api.Machine, sb *keptSandbox) api.Sandbox {
	return api.Sandbox{DeletesAt: sb.deletesAt, Object: "sandbox", ID: m.ID, Machine: sb.of, Name: m.Name, State: m.State, Agent: sb.agent, Doing: sb.doing,
		Secrets: sb.secrets, Network: normPolicy(m.Network), Root: m.Root, CreatedAt: m.CreatedAt}
}

// sandboxAt is the route's sandbox, with its machine, or nils once a refusal is answered. The lock held.
func (s *Server) sandboxAt(w http.ResponseWriter, r *http.Request) (*api.Machine, *keptSandbox) {
	id := r.PathValue("id")
	m, sb := s.find(id), s.sandboxes[id]
	if m == nil || sb == nil {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such sandbox"})
		return nil, nil
	}
	return m, sb
}

func (s *Server) listSandboxes(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.find(r.PathValue("id"))
	if src == nil {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such machine"})
		return
	}
	out := []api.Sandbox{}
	for i := len(s.machines) - 1; i >= 0; i-- {
		if m := s.machines[i]; s.sandboxes[m.ID] != nil && s.sandboxes[m.ID].of == src.ID {
			out = append(out, s.sandboxView(m, s.sandboxes[m.ID]))
		}
	}
	reply(w, 200, map[string]any{"object": "list", "data": out})
}

func (s *Server) getSandbox(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, sb := s.sandboxAt(w, r); m != nil {
		reply(w, 200, s.sandboxView(m, sb))
	}
}

func (s *Server) deleteSandbox(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, _ := s.sandboxAt(w, r); m != nil {
		s.dropSandbox(m.ID)
		w.WriteHeader(204)
	}
}

// dropSandbox deletes a sandbox: its machine, its files, its ports and its saves. The lock held.
func (s *Server) dropSandbox(id string) {
	s.machines = slices.DeleteFunc(s.machines, func(x *api.Machine) bool { return x.ID == id })
	for k := range s.files {
		if strings.HasPrefix(k, id+" ") {
			delete(s.files, k)
		}
	}
	delete(s.ports, id)
	delete(s.sandboxes, id)
}

func (s *Server) sandboxChanges(w http.ResponseWriter, r *http.Request) {
	diff := true
	switch r.URL.Query().Get("diff") {
	case "", "true":
	case "false":
		diff = false
	default:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "diff is true or false"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, sb := s.sandboxAt(w, r)
	if m == nil {
		return
	}
	if m.State == api.StatePaused {
		m.State = api.StateRunning // a paused sandbox is woken for it
	}
	if m.State != api.StateRunning {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "The sandbox is stopped or archived: start it first."})
		return
	}
	reply(w, 200, s.sandboxChangesOf(m.ID, sb, diff))
}

// sandboxChangesOf is what changed in a sandbox since it was made, as the API answers it. The lock held.
func (s *Server) sandboxChangesOf(id string, sb *keptSandbox, diff bool) api.SandboxChanges {
	now := s.filesOf(id)
	out := api.SandboxChanges{Object: "changes", Sandbox: id, Machine: sb.of, Repositories: []api.ChangedRepository{},
		Files: []api.ChangedFile{}}
	at := map[string]int{} // each repository's place in the answer, by its path
	for _, path := range changedPaths(sb.base, now) {
		old, had := sb.base[path]
		cur, has := now[path]
		f := api.ChangedFile{Path: path, Change: changeOf(had, has), Binary: notText(old, cur)}
		repo := repoOf(path, sb.base, now)
		if repo == "" {
			out.Files = append(out.Files, f)
			continue
		}
		i, ok := at[repo]
		if !ok {
			_, before := sb.base[repo+"/.git/HEAD"]
			i, at[repo] = len(out.Repositories), len(out.Repositories)
			out.Repositories = append(out.Repositories, api.ChangedRepository{Path: repo, Branch: branchOf(now[repo+"/.git/HEAD"]), New: !before,
				Commits: []api.SandboxCommit{}, Files: []api.ChangedFile{}})
		}
		rp := &out.Repositories[i]
		if !f.Binary {
			removed, added := hunk(textLines(old), textLines(cur))
			f.LinesAdded, f.LinesRemoved = api.Ptr(len(added)), api.Ptr(len(removed))
			if diff {
				rp.Diff += diffOf(strings.TrimPrefix(path, repo+"/"), had, has, removed, added)
			}
		}
		rp.Files = append(rp.Files, f)
	}
	return out
}

func (s *Server) applySandbox(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OnConflict string            `json:"on_conflict"`
		Choose     map[string]string `json:"choose"`
		DryRun     bool              `json:"dry_run"`
		Keep       bool              `json:"keep"`
	}
	if !decode(w, r, &in, true) {
		return
	}
	ways := []string{api.ConflictMachine, api.ConflictSandbox, api.ConflictBoth}
	if in.OnConflict != "" && in.OnConflict != api.ConflictStop && !slices.Contains(ways, in.OnConflict) {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "on_conflict is stop, machine, sandbox or both"})
		return
	}
	for _, way := range in.Choose {
		if !slices.Contains(ways, way) {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "a choice is machine, sandbox or both"})
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, sb := s.sandboxAt(w, r)
	if m == nil {
		return
	}
	if s.find(sb.of) == nil {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "The machine it was made from is gone."})
		return
	}
	now, machine := s.filesOf(m.ID), s.filesOf(sb.of)
	out := api.SandboxApplied{Object: "applied", Sandbox: m.ID, Machine: sb.of, State: api.ApplyApplied, Applied: []api.AppliedFile{},
		Conflicts: []api.SandboxConflict{}}
	writes, gone := map[string][]byte{}, map[string]bool{}
	write := func(path string, b []byte, kept bool, change string, merged bool) {
		if kept {
			writes[path] = b
		} else {
			gone[path] = true
		}
		out.Applied = append(out.Applied, api.AppliedFile{Path: path, Change: change, Merged: merged})
	}
	held := false
	for _, path := range changedPaths(sb.base, now) {
		old, had := sb.base[path]
		cur, has := now[path]
		mine, there := machine[path]
		change := changeOf(had, has)
		switch {
		case there == had && bytes.Equal(mine, old):
			// the machine's file is as it was: the sandbox's change is written as it is
			write(path, cur, has, change, false)
			continue
		case there == has && bytes.Equal(mine, cur):
			// both made the same change: nothing to write
			continue
		}
		inRepo := repoOf(path, sb.base, now) != ""
		if had && has && there && inRepo && !notText(old, cur, mine) {
			if merged, ok := merge3(old, mine, cur); ok {
				write(path, merged, true, api.ChangeModified, true)
				continue
			}
		}
		x := api.SandboxConflict{Path: path, Why: "both changed the same lines"}
		switch {
		case !had:
			x.Why = "both made it, each its own"
		case !has || !there:
			x.Why = "one deleted it, and the other changed it"
		case notText(old, cur, mine):
			x.Why = "both changed it, and it is not text"
		case !inRepo:
			x.Why = "both changed it, outside a repository"
		}
		way := in.Choose[path]
		if way == "" {
			way = in.OnConflict
		}
		switch way {
		case api.ConflictMachine:
		case api.ConflictSandbox:
			write(path, cur, has, change, false)
		case api.ConflictBoth:
			switch {
			case has && there && !notText(cur, mine):
				write(path, withMarkers(mine, cur), true, api.ChangeModified, false)
			case has:
				write(path+".sandbox", cur, true, api.ChangeAdded, false)
			}
		default:
			held = true
			out.Conflicts = append(out.Conflicts, x)
			continue
		}
		settled := way
		x.Settled = &settled
		out.Conflicts = append(out.Conflicts, x)
	}
	switch {
	case in.DryRun:
		out.State = api.ApplyChecked
	case held:
		out.State, out.Applied = api.ApplyConflicts, []api.AppliedFile{}
		// (as the API does: the sandbox brought up to date, and the agent told the clashing region and the machine's own change)
		diff := "--- a/work/app/README.md\n+++ b/work/app/README.md\n@@ -1 +1 @@\n-hello\n+hello from the machine"
		out.Clash = &api.ApplyClash{SandboxUpdated: true, CameIn: []string{"work/app/cart.py"}, Next: "Fix the marked lines in app/README.md, then apply again.",
			Files: []api.ClashFile{{Path: "work/app/README.md", Why: "both changed the same lines", Marked: true, MachineDiff: &diff,
				Regions: []api.ClashRegion{{Line: 1, EndLine: 5, Sandbox: []string{"hello from the sandbox"}, Machine: []string{"hello from the machine"}}}}}}
	default:
		for path, b := range writes {
			s.files[sb.of+" "+path] = b
		}
		for path := range gone {
			delete(s.files, sb.of+" "+path)
		}
		if !in.Keep {
			s.dropSandbox(m.ID)
			out.SandboxDeleted = true
		}
	}
	ms := 41.0
	out.MS = &ms
	reply(w, 200, out)
}

func (s *Server) saveSandbox(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, sb := s.sandboxAt(w, r)
	if m == nil {
		return
	}
	if m.State != api.StateRunning {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "The sandbox is not running: start it first."})
		return
	}
	reply(w, 201, s.keepSave(m.ID, sb, false).SandboxSave)
}

// keepSave saves a sandbox's files as they are now. The lock held.
func (s *Server) keepSave(id string, sb *keptSandbox, beforeRewind bool) keptSave {
	frozen := 2.4
	sv := keptSave{SandboxSave: api.SandboxSave{Object: "save", ID: s.newID("sv_"), Sandbox: id, CreatedAt: s.Now().UTC(),
		BeforeRewind: beforeRewind, FrozenMS: &frozen}, files: s.filesOf(id)}
	sb.saves = append(sb.saves, sv)
	return sv
}

func (s *Server) listSandboxSaves(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, sb := s.sandboxAt(w, r)
	if sb == nil {
		return
	}
	out := []api.SandboxSave{}
	for _, sv := range sb.saves {
		out = append(out, sv.SandboxSave)
	}
	reply(w, 200, map[string]any{"object": "list", "data": out})
}

func (s *Server) rewindSandbox(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Save string `json:"save"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, sb := s.sandboxAt(w, r)
	if m == nil {
		return
	}
	at := slices.IndexFunc(sb.saves, func(sv keptSave) bool { return sv.ID == in.Save })
	if at < 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such save of this sandbox"})
		return
	}
	to := sb.saves[at]
	before := s.keepSave(m.ID, sb, true)
	for k := range s.files {
		if strings.HasPrefix(k, m.ID+" ") {
			delete(s.files, k)
		}
	}
	for path, b := range to.files {
		s.files[m.ID+" "+path] = b
	}
	ms := 12.0
	reply(w, 200, api.SandboxRewound{Object: "rewound", Sandbox: m.ID, Save: to.ID, Before: before.SandboxSave, MS: &ms})
}

// changedPaths is every path of work/ a sandbox added, changed or deleted, in order, but those its changes leave out.
func changedPaths(base, now map[string][]byte) []string {
	var paths []string
	for path, b := range now {
		if old, ok := base[path]; (!ok || !bytes.Equal(old, b)) && counted(path) {
			paths = append(paths, path)
		}
	}
	for path := range base {
		if _, ok := now[path]; !ok && counted(path) {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return paths
}

// counted says whether a sandbox's changes count a path: one in work/, but not in a repository's .git/, nor in a folder of
// installed packages or caches.
func counted(path string) bool {
	if !strings.HasPrefix(path, "work/") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		switch part {
		case ".git", "node_modules", ".venv", "__pycache__":
			return false
		}
	}
	return true
}

// repoOf is the repository a path is in - the folder of work/ it is in, when that holds .git/HEAD - or "" for none.
func repoOf(path string, base, now map[string][]byte) string {
	dir, _, inDir := strings.Cut(strings.TrimPrefix(path, "work/"), "/")
	if !inDir {
		return ""
	}
	repo := "work/" + dir
	_, before := base[repo+"/.git/HEAD"]
	_, after := now[repo+"/.git/HEAD"]
	if before || after {
		return repo
	}
	return ""
}

// branchOf is the branch a repository's HEAD names; nil for none.
func branchOf(head []byte) *string {
	name, ok := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: refs/heads/")
	if !ok || name == "" {
		return nil
	}
	return &name
}

func changeOf(had, has bool) string {
	switch {
	case !had:
		return api.ChangeAdded
	case !has:
		return api.ChangeDeleted
	}
	return api.ChangeModified
}

// notText says whether any of these is not text: it holds a zero byte.
func notText(files ...[]byte) bool {
	for _, b := range files {
		if bytes.IndexByte(b, 0) >= 0 {
			return true
		}
	}
	return false
}

// textLines is a text's lines, without their ends.
func textLines(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// hunk is a change of lines as one block: what the old and the new have alike at their start and at their end is left out.
func hunk(old, cur []string) (removed, added []string) {
	i := 0
	for i < len(old) && i < len(cur) && old[i] == cur[i] {
		i++
	}
	j := 0
	for j < len(old)-i && j < len(cur)-i && old[len(old)-1-j] == cur[len(cur)-1-j] {
		j++
	}
	return old[i : len(old)-j], cur[i : len(cur)-j]
}

// diffOf is a file's change as git shows it, in short: its names, then its lines removed and added.
func diffOf(rel string, had, has bool, removed, added []string) string {
	from, to := "a/"+rel, "b/"+rel
	if !had {
		from = "/dev/null"
	}
	if !has {
		to = "/dev/null"
	}
	var b strings.Builder
	b.WriteString("diff --git a/" + rel + " b/" + rel + "\n--- " + from + "\n+++ " + to + "\n")
	for _, line := range removed {
		b.WriteString("-" + line + "\n")
	}
	for _, line := range added {
		b.WriteString("+" + line + "\n")
	}
	return b.String()
}

// merge3 merges the machine's change of a text and the sandbox's, line by line, as git does where they changed different
// lines. It merges only texts of as many lines as their base: any other, or a line both changed apart, is a conflict.
func merge3(base, machine, sandbox []byte) ([]byte, bool) {
	b, m, x := textLines(base), textLines(machine), textLines(sandbox)
	if len(m) != len(b) || len(x) != len(b) {
		return nil, false
	}
	out := make([]string, len(b))
	for i := range b {
		switch {
		case m[i] == b[i]:
			out[i] = x[i]
		case x[i] == b[i] || x[i] == m[i]:
			out[i] = m[i]
		default:
			return nil, false
		}
	}
	return []byte(strings.Join(out, "\n") + "\n"), true
}

// withMarkers is a text file with both sides of its conflict, between the markers git writes.
func withMarkers(machine, sandbox []byte) []byte {
	var b bytes.Buffer
	for _, side := range []struct {
		head string
		text []byte
	}{{"<<<<<<< machine\n", machine}, {"=======\n", sandbox}} {
		b.WriteString(side.head)
		b.Write(side.text)
		if len(side.text) > 0 && !bytes.HasSuffix(side.text, []byte("\n")) {
			b.WriteString("\n")
		}
	}
	b.WriteString(">>>>>>> sandbox\n")
	return b.Bytes()
}

// SaySandboxLog sets the lines a sandbox's record says, for the tests alone.
func (s *Server) SaySandboxLog(id string, lines ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sb := s.sandboxes[id]; sb != nil {
		sb.log = lines
	}
}

func (s *Server) sandboxLog(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, sb := s.sandboxAt(w, r); m != nil {
		lines := sb.log
		if lines == nil {
			lines = []string{}
		}
		reply(w, 200, map[string]any{"object": "sandbox_log", "sandbox": m.ID, "lines": lines})
	}
}

// updateSandbox answers an update that found the machine's files already in the sandbox.
func (s *Server) updateSandbox(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, sb := s.sandboxAt(w, r); m != nil {
		reply(w, 200, map[string]any{"object": "update", "sandbox": m.ID, "machine": sb.of, "clean": true, "updated": []any{}, "clashes": []any{},
			"message": "The sandbox is up to date: the machine has not changed since it was made or last updated."})
	}
}

// listApplies answers a machine's applies: one, which can be undone.
func (s *Server) listApplies(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	reply(w, 200, map[string]any{"object": "list", "data": []any{map[string]any{"object": "apply", "id": "ap_0123456789abcdef01234567", "sandbox": "m_0",
		"machine": m.ID, "agent": map[string]any{"name": "codex", "logo": "codex"}, "state": "applied", "files": []any{}, "commits": []any{},
		"summary": "Applied 2 files", "can_undo": true, "undo_until": "2026-11-29T10:00:00Z", "undone_at": nil, "created_at": "2026-11-28T10:00:00Z"}}})
}

// undoApply answers an undo that put everything back.
func (s *Server) undoApply(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	reply(w, 200, map[string]any{"object": "undo", "apply": r.PathValue("apply"), "machine": m.ID, "state": "undone", "restored": []string{"work/a.txt"},
		"left": []any{}, "message": "Undone: 1 file put back."})
}
