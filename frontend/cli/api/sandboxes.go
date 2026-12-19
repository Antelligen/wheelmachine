package api

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// A sandbox is a fork of a machine for an agent to work in, made in a few seconds, without the machine's secrets.
// Its id is a machine's: Exec, ReadFile, WriteFile and OpenTerminal work in it as in any machine. What changes in it is
// read (GetSandboxChanges) and copied into the machine it was made from (ApplySandbox), which deletes it; it can be
// saved (SaveSandbox) and rewound to a save (RewindSandbox).

// SandboxCreate is how a sandbox differs from the machine it is made of; every field may be left out.
type SandboxCreate struct {
	Name string `json:"name,omitempty"` // the machine's name with -sandbox after it when left out
	// Agent is who works in it, as people know it, such as "codex": the dashboard shows its mark beside the sandbox.
	Agent string `json:"agent,omitempty"`
	Doing string `json:"doing,omitempty"` // what it is doing, in a few words, shown beside the sandbox
	// Secrets gives it the machine's secrets too, as a fork gets them; it gets none of them otherwise.
	Secrets bool     `json:"secrets,omitempty"`
	Network *Network `json:"network,omitempty"` // what it may reach on the internet; the machine's when left out
	// WaitS is how long the API waits for it to run; nil leaves it to the API (60 seconds). Still being made then, it is
	// answered with State "starting", and goes on being made.
	WaitS *float64 `json:"wait_s,omitempty"`
	// Copy is how it is made: "auto" (or empty) with the machine's memory too, its programs running on, when that is quick, and
	// from its files alone when that would hold a large or busy machine still for long; "live" with its memory however long it
	// takes; "files" from its files alone.
	Copy string `json:"copy,omitempty"`
	// Root says whether its commands and terminals run as root unless one asks for its user; nil: as its machine's do.
	Root *bool `json:"root,omitempty"`
	// DiskGB is its disk in GB: at least its machine's (20 GB) and at most 100; 0: its machine's.
	DiskGB int `json:"disk_gb,omitempty"`

	IdempotencyKey string `json:"-"` // made for the call when empty
}

// SandboxAgent is who works in a sandbox, as people know it, and the mark the dashboard shows for it (nil when it does
// not know the agent).
type SandboxAgent struct {
	Name string  `json:"name"`
	Logo *string `json:"logo"`
}

// SandboxOf is, on a machine that is a sandbox (Machine.Sandbox), the machine it was made from, who works in it and what
// it is doing.
type SandboxOf struct {
	Machine string        `json:"machine"`
	Agent   *SandboxAgent `json:"agent"`
	Doing   *string       `json:"doing"`
	// DeletesAt is when it is deleted if nothing is done in it, said in the last hour before; nil before that.
	DeletesAt *time.Time `json:"deletes_at"`
}

// Sandbox is a fork of a machine for an agent to work in. Its ID is its own machine's. Live, FrozenMS, ReadyMS, Copy, How and
// DiskGB come on the answer that made it: whether it was made with the machine's memory, its programs running on (false when
// only its files were copied), how long the machine stood still while it was copied, how long making it took, which it was
// ("live" or "files"), how, in one short line, and its disk in GB. One still being made as its wait ended has State
// "starting".
type Sandbox struct {
	Object  string `json:"object"`
	ID      string `json:"id"`
	Machine string `json:"machine"` // the machine it was made from; empty for one made from the template
	// Template is the template it was made from, for one made with no machine (CreateSandboxFromTemplate): "default".
	Template  string        `json:"template,omitempty"`
	Name      string        `json:"name"`
	State     string        `json:"state"`
	Agent     *SandboxAgent `json:"agent"`
	Doing     *string       `json:"doing"`
	Secrets   bool          `json:"secrets"` // it got the machine's secrets
	Network   Network       `json:"network"`
	Root      bool          `json:"root"` // its commands and terminals run as root unless one asks for its user
	Live      *bool         `json:"live,omitempty"`
	FrozenMS  *float64      `json:"frozen_ms,omitempty"`
	ReadyMS   *float64      `json:"ready_ms,omitempty"`
	Copy      *string       `json:"copy,omitempty"`
	How       *string       `json:"how,omitempty"`
	DiskGB    *int          `json:"disk_gb,omitempty"`
	CreatedAt time.Time     `json:"created_at"`
	// DeletesAt is when it is deleted if nothing is done in it for 24 hours, said in the last hour before; nil before that.
	// KeepSandbox gives it 24 hours more.
	DeletesAt *time.Time `json:"deletes_at"`
}

// SandboxList is a machine's sandboxes not yet applied or deleted, newest first.
type SandboxList struct {
	Object string    `json:"object"`
	Data   []Sandbox `json:"data"`
}

// The ways a file changed in a sandbox.
const (
	ChangeAdded    = "added"
	ChangeModified = "modified"
	ChangeDeleted  = "deleted"
)

// ChangedFile is a file changed in a sandbox: where it is, as the files routes name it (work/app/src/main.py), how it
// changed, and its lines added and removed - nil for a binary file, and for a file outside a repository.
type ChangedFile struct {
	Path         string `json:"path"`
	Change       string `json:"change"` // ChangeAdded, ChangeModified or ChangeDeleted
	Binary       bool   `json:"binary"`
	LinesAdded   *int   `json:"lines_added"`
	LinesRemoved *int   `json:"lines_removed"`
}

// SandboxCommit is a commit made in a sandbox: its id and its title.
type SandboxCommit struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// ChangedRepository is a git repository in a sandbox's work folder and what changed in it: its branch there (nil for
// none), whether it was made in the sandbox (New: its files are copied, not its history), the commits made in it,
// oldest first and at most 50, its files changed, committed or not, and the lines changed as git shows them (Diff:
// empty when they were not asked for).
type ChangedRepository struct {
	Path    string          `json:"path"`
	Branch  *string         `json:"branch"`
	New     bool            `json:"new,omitempty"`
	Commits []SandboxCommit `json:"commits"`
	Files   []ChangedFile   `json:"files"`
	Diff    string          `json:"diff"`
}

// SandboxChanges is what changed in a sandbox since it was made: each git repository in its work folder, and the files
// changed outside any repository. Truncated says the lines changed were more than 4 MiB, or the files more than
// 10,000, and were cut there.
type SandboxChanges struct {
	Object       string              `json:"object"`
	Sandbox      string              `json:"sandbox"`
	Machine      string              `json:"machine"`
	Repositories []ChangedRepository `json:"repositories"`
	Files        []ChangedFile       `json:"files"`
	Truncated    bool                `json:"truncated"`
}

// What a conflict comes to when a sandbox is applied (SandboxApply). ConflictStop writes nothing while there is one;
// ConflictMachine keeps the machine's file as it is; ConflictSandbox writes the sandbox's over it; ConflictBoth gives a
// text file both sides between conflict markers, and keeps any other file the machine's, with the sandbox's beside it
// as <name>.sandbox.
const (
	ConflictStop    = "stop"
	ConflictMachine = "machine"
	ConflictSandbox = "sandbox"
	ConflictBoth    = "both"
)

// SandboxApply is how a sandbox's changes are copied into the machine; every field may be left out. Choose says, by a
// file's path, what its conflict comes to, before OnConflict ("" is the API's own: ConflictStop).
type SandboxApply struct {
	OnConflict string            `json:"on_conflict,omitempty"`
	Choose     map[string]string `json:"choose,omitempty"`
	DryRun     bool              `json:"dry_run,omitempty"` // write nothing; say what would be done
	Keep       bool              `json:"keep,omitempty"`    // keep the sandbox once applied
}

// The states an apply ends in: written, held back by its conflicts (nothing was written), or a dry run.
const (
	ApplyApplied   = "applied"
	ApplyConflicts = "conflicts"
	ApplyChecked   = "checked"
)

// AppliedFile is a file written into the machine, or that would be: how it changed, and whether it was merged with the
// machine's own changes to it.
type AppliedFile struct {
	Path         string `json:"path"`
	Change       string `json:"change"`
	Merged       bool   `json:"merged"`
	LinesAdded   *int   `json:"lines_added"`   // nil for a file that is not text
	LinesRemoved *int   `json:"lines_removed"` // nil for a file that is not text
}

// AppliedCommits is what became of the commits a sandbox made in one repository: they came as commits, on the branch KeptAs of
// the machine's repository (nil where they could not, with Note saying why), and Moved says the machine's own branch was taken
// up to them, which happens where it had not moved since the sandbox was made and held nothing staged.
type AppliedCommits struct {
	Repository string          `json:"repository"`
	Branch     *string         `json:"branch"`
	KeptAs     *string         `json:"kept_as"`
	Moved      bool            `json:"moved"`
	Count      int             `json:"count"`
	Commits    []SandboxCommit `json:"commits"`
	Note       *string         `json:"note"`
}

// SandboxConflict is a file both the sandbox and the machine changed that could not be merged: why, and how it was
// settled (ConflictMachine, ConflictSandbox or ConflictBoth) - nil while it holds the rest back.
type SandboxConflict struct {
	Path    string  `json:"path"`
	Why     string  `json:"why"`
	Settled *string `json:"settled"`
}

// SandboxApplied is what applying a sandbox came to: State ApplyApplied, with the files written; ApplyConflicts, where
// nothing was written and each conflict that held it back is listed; or ApplyChecked, a dry run, with what would be
// written. SandboxDeleted says the sandbox is gone with it.
type SandboxApplied struct {
	Object  string `json:"object"`
	Sandbox string `json:"sandbox"`
	Machine string `json:"machine"`
	State   string `json:"state"`
	// Apply names what landed, for the machine's person to undo until UndoUntil (24 hours); nil where nothing landed.
	Apply     *string    `json:"apply"`
	UndoUntil *time.Time `json:"undo_until"`
	// Message says in one line what happened, and where files clashed, what to do.
	Message string `json:"message"`
	// Clash is set where files clashed and nothing landed: what the agent needs to fix them and apply again.
	Clash          *ApplyClash       `json:"clash"`
	Commits        []AppliedCommits  `json:"commits"`
	Applied        []AppliedFile     `json:"applied"`
	Conflicts      []SandboxConflict `json:"conflicts"`
	SandboxDeleted bool              `json:"sandbox_deleted"`
	MS             *float64          `json:"ms,omitempty"`
}

// ClashRegion is one place two sides changed the same lines of a file: where its first mark is in the file as it now stands (Line to
// EndLine), and the sandbox's lines and the machine's, each cut at 30 lines (Cut).
type ClashRegion struct {
	Line    int      `json:"line"`
	EndLine int      `json:"end_line"`
	Sandbox []string `json:"sandbox"`
	Machine []string `json:"machine"`
	Cut     bool     `json:"cut"`
}

// ClashFile is a file that clashed: why, and where its clashing lines are marked in the sandbox (Marked), each region, and the
// machine's own change to it since the sandbox was made as a unified diff (at most 200 lines, MachineDiffCut where it was cut). Never
// the file whole.
type ClashFile struct {
	Path           string        `json:"path"`
	Why            string        `json:"why"`
	Marked         bool          `json:"marked"`
	Regions        []ClashRegion `json:"regions"`
	RegionsCut     bool          `json:"regions_cut"`
	MachineDiff    *string       `json:"machine_diff"`
	MachineDiffCut bool          `json:"machine_diff_cut"`
}

// ApplyClash is what an apply that clashed hands its agent, its sandbox already brought up to date with the machine: each clashing
// file, the files that came in from the machine, and the next step in one line. Nil where the update could not be made: update the
// sandbox yourself.
type ApplyClash struct {
	SandboxUpdated bool        `json:"sandbox_updated"`
	Files          []ClashFile `json:"files"`
	CameIn         []string    `json:"came_in"`
	Next           string      `json:"next"`
}

// SandboxUpdated is a sandbox brought up to the machine's latest files (UpdateSandbox): the files that came in, and the files whose
// clashing lines are marked in the sandbox, for its agent to fix before it applies again. Clean says none clashed.
type SandboxUpdated struct {
	Object  string `json:"object"`
	Sandbox string `json:"sandbox"`
	Machine string `json:"machine"`
	Clean   bool   `json:"clean"`
	Updated []struct {
		Path   string `json:"path"`
		Change string `json:"change"`
		Merged bool   `json:"merged"`
	} `json:"updated"`
	Clashes []ClashFile `json:"clashes"`
	Message string      `json:"message"`
	MS      *float64    `json:"ms,omitempty"`
}

// MachineApply is one apply of a sandbox to a machine: what landed, and whether its person can still undo it.
type MachineApply struct {
	Object    string           `json:"object"`
	ID        string           `json:"id"`
	Sandbox   string           `json:"sandbox"`
	Machine   string           `json:"machine"`
	Agent     *SandboxAgent    `json:"agent"`
	State     string           `json:"state"` // applied, partly (undone but for files changed since) or undone
	Files     []AppliedFile    `json:"files"`
	Commits   []AppliedCommits `json:"commits"`
	Summary   string           `json:"summary"`
	CanUndo   bool             `json:"can_undo"`
	UndoUntil time.Time        `json:"undo_until"`
	UndoneAt  *time.Time       `json:"undone_at"`
	CreatedAt time.Time        `json:"created_at"`
}

// MachineApplyList is a machine's applies, newest first.
type MachineApplyList struct {
	Object string         `json:"object"`
	Data   []MachineApply `json:"data"`
}

// ApplyUndone is an apply undone: the files put back, and those left as they are because they changed since.
type ApplyUndone struct {
	Object   string   `json:"object"`
	Apply    string   `json:"apply"`
	Machine  string   `json:"machine"`
	State    string   `json:"state"` // undone, or partly
	Restored []string `json:"restored"`
	Left     []struct {
		Path string `json:"path"`
		Why  string `json:"why"`
	} `json:"left"`
	Message string `json:"message"`
}

// SandboxSave is a sandbox saved as it was, its memory and its files, to rewind it to. BeforeRewind marks one a rewind
// made just before it: rewinding to it undoes that rewind.
type SandboxSave struct {
	Object       string    `json:"object"`
	ID           string    `json:"id"`
	Sandbox      string    `json:"sandbox"`
	CreatedAt    time.Time `json:"created_at"`
	BeforeRewind bool      `json:"before_rewind"`
	FrozenMS     *float64  `json:"frozen_ms,omitempty"` // how long it stood still while it was saved
}

// SandboxSaveList is a sandbox's saves, oldest first.
type SandboxSaveList struct {
	Object string        `json:"object"`
	Data   []SandboxSave `json:"data"`
}

// SandboxRewound is a sandbox rewound to a save, and the save made of it just before (Before): rewind to that one to
// undo it.
type SandboxRewound struct {
	Object  string      `json:"object"`
	Sandbox string      `json:"sandbox"`
	Save    string      `json:"save"`
	Before  SandboxSave `json:"before"`
	MS      *float64    `json:"ms,omitempty"`
}

// CreateSandbox makes a sandbox of a machine, as it is now, and answers once it runs. In an organisation the person who
// holds the machine makes one, and holds it.
func (c *Client) CreateSandbox(ctx context.Context, machine string, s SandboxCreate) (*Sandbox, error) {
	id, err := segment("machine", machine)
	if err != nil {
		return nil, err
	}
	var out Sandbox
	cl := call{method: http.MethodPost, path: "/v1/machines/" + id + "/sandboxes", in: s, create: true, idemKey: s.IdempotencyKey,
		timeout: readyTimeout(s.WaitS)}
	if err := c.decode(ctx, cl, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SandboxFromTemplate is how a sandbox with no machine first is made (CreateSandboxFromTemplate).
type SandboxFromTemplate struct {
	Template string `json:"template,omitempty"` // "default", the one there is, when left out
	Project  string `json:"project,omitempty"`  // the key's own, or the account's first, when left out
	Name     string `json:"name,omitempty"`     // "sandbox" when left out
	// Agent is who works in it, as people know it, such as "codex": the dashboard shows its mark beside the sandbox.
	Agent   string   `json:"agent,omitempty"`
	Doing   string   `json:"doing,omitempty"`   // what it is doing, in a few words, shown beside the sandbox
	Network *Network `json:"network,omitempty"` // what it may reach on the internet; open when left out
	// WaitS is how long the API waits for it to run; nil leaves it to the API (60 seconds). Still being made then, it is
	// answered with State "starting", and goes on being made.
	WaitS *float64 `json:"wait_s,omitempty"`
	// Root runs its commands and terminals as root unless one asks for its user; false: as its user, as a new machine's run.
	Root bool `json:"root,omitempty"`
	// DiskGB is its disk in GB: at least a machine's (20 GB) and at most 100; 0: a machine's.
	DiskGB int `json:"disk_gb,omitempty"`

	IdempotencyKey string `json:"-"` // made for the call when empty
}

// CreateSandboxFromTemplate makes a sandbox with no machine first: a new machine of the template, for an agent to work in. It
// has nothing to apply its changes to.
func (c *Client) CreateSandboxFromTemplate(ctx context.Context, s SandboxFromTemplate) (*Sandbox, error) {
	var out Sandbox
	cl := call{method: http.MethodPost, path: "/v1/sandboxes", in: s, create: true, idemKey: s.IdempotencyKey, timeout: readyTimeout(s.WaitS)}
	if err := c.decode(ctx, cl, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListTemplateSandboxes is the account's sandboxes made from the template that the key reaches, newest first.
func (c *Client) ListTemplateSandboxes(ctx context.Context) (*SandboxList, error) {
	var out SandboxList
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/sandboxes", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListSandboxes is a machine's sandboxes not yet applied or deleted, newest first.
func (c *Client) ListSandboxes(ctx context.Context, machine string) (*SandboxList, error) {
	id, err := segment("machine", machine)
	if err != nil {
		return nil, err
	}
	var out SandboxList
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/machines/" + id + "/sandboxes", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSandbox is one sandbox as it is now.
func (c *Client) GetSandbox(ctx context.Context, sandbox string) (*Sandbox, error) {
	path, err := sandboxPath(sandbox)
	if err != nil {
		return nil, err
	}
	var out Sandbox
	if err := c.decode(ctx, call{method: http.MethodGet, path: path, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SandboxLog is the last lines of the record of what an agent did in its sandbox, oldest first: one line for each command, job or
// file, with its time, how it ended and the end of what it wrote.
type SandboxLog struct {
	Object  string   `json:"object"`
	Sandbox string   `json:"sandbox"`
	Lines   []string `json:"lines"`
}

// SandboxLog reads what the agent did in a sandbox: its last 200 lines.
func (c *Client) SandboxLog(ctx context.Context, sandbox string) (*SandboxLog, error) {
	path, err := sandboxPath(sandbox)
	if err != nil {
		return nil, err
	}
	var out SandboxLog
	if err := c.decode(ctx, call{method: http.MethodGet, path: path + "/log", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// KeepSandbox gives a sandbox another 24 hours: one nothing is done in for 24 hours is deleted, and says when in the last
// hour before (Sandbox.DeletesAt).
func (c *Client) KeepSandbox(ctx context.Context, sandbox string) (*Sandbox, error) {
	path, err := sandboxPath(sandbox)
	if err != nil {
		return nil, err
	}
	var out Sandbox
	if err := c.decode(ctx, call{method: http.MethodPost, path: path + "/keep", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteSandbox deletes a sandbox, its files and its saves: nothing of it reaches the machine it was made from.
func (c *Client) DeleteSandbox(ctx context.Context, sandbox string) error {
	path, err := sandboxPath(sandbox)
	if err != nil {
		return err
	}
	return c.decode(ctx, call{method: http.MethodDelete, path: path, timeout: callTimeout}, nil)
}

// GetSandboxChanges is what changed in a sandbox since it was made; with diff false, each repository's Diff is left
// empty. A sandbox that is paused is woken for it.
func (c *Client) GetSandboxChanges(ctx context.Context, sandbox string, diff bool) (*SandboxChanges, error) {
	path, err := sandboxPath(sandbox)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if !diff {
		q.Set("diff", "false")
	}
	var out SandboxChanges
	if err := c.decode(ctx, call{method: http.MethodGet, path: path + "/changes", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ApplySandbox copies a sandbox's changes into the machine it was made from, and deletes the sandbox unless
// SandboxApply.Keep. A conflict it is not told how to settle writes nothing at all: the answer's State is then
// ApplyConflicts, with each one listed. The call is never sent twice once it may have reached the API, as it writes into
// the machine; it is given as long as an archive.
func (c *Client) ApplySandbox(ctx context.Context, sandbox string, a SandboxApply) (*SandboxApplied, error) {
	path, err := sandboxPath(sandbox)
	if err != nil {
		return nil, err
	}
	var out SandboxApplied
	if err := c.decode(ctx, call{method: http.MethodPost, path: path + "/apply", in: a, timeout: longTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateSandbox brings the machine's latest files into a sandbox, merged with the sandbox's own changes (the clashing lines marked
// as git marks them), and sets the sandbox's start to that point: its agent fixes the marked files, then applies again.
func (c *Client) UpdateSandbox(ctx context.Context, sandbox string) (*SandboxUpdated, error) {
	path, err := sandboxPath(sandbox)
	if err != nil {
		return nil, err
	}
	var out SandboxUpdated
	if err := c.decode(ctx, call{method: http.MethodPost, path: path + "/update", in: struct{}{}, timeout: longTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListApplies is what sandboxes applied to a machine, newest first.
func (c *Client) ListApplies(ctx context.Context, machine string) (*MachineApplyList, error) {
	id, err := segment("machine", machine)
	if err != nil {
		return nil, err
	}
	var out MachineApplyList
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/machines/" + id + "/applies", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UndoApply puts back what an apply wrote into a machine, for 24 hours after it. A file changed in the machine since is left
// as it is, and listed, unless putBack names its path (work/...). A person's call: a key that reaches sandboxes alone is refused.
func (c *Client) UndoApply(ctx context.Context, machine, apply string, putBack []string) (*ApplyUndone, error) {
	id, err := segment("machine", machine)
	if err != nil {
		return nil, err
	}
	ap, err := segment("apply", apply)
	if err != nil {
		return nil, err
	}
	var body any = struct{}{}
	if len(putBack) > 0 {
		body = map[string][]string{"put_back": putBack}
	}
	var out ApplyUndone
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/machines/" + id + "/applies/" + ap + "/undo", in: body, timeout: longTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SaveSandbox saves a sandbox as it is now - its memory and its files, its programs running - to rewind it to later.
func (c *Client) SaveSandbox(ctx context.Context, sandbox string) (*SandboxSave, error) {
	path, err := sandboxPath(sandbox)
	if err != nil {
		return nil, err
	}
	var out SandboxSave
	if err := c.decode(ctx, call{method: http.MethodPost, path: path + "/saves", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListSandboxSaves is a sandbox's saves, oldest first.
func (c *Client) ListSandboxSaves(ctx context.Context, sandbox string) (*SandboxSaveList, error) {
	path, err := sandboxPath(sandbox)
	if err != nil {
		return nil, err
	}
	var out SandboxSaveList
	if err := c.decode(ctx, call{method: http.MethodGet, path: path + "/saves", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RewindSandbox takes a sandbox back to one of its saves, by the save's id: its memory and its files, its programs
// carrying on from there. It is saved first, as it stands (SandboxRewound.Before).
func (c *Client) RewindSandbox(ctx context.Context, sandbox, save string) (*SandboxRewound, error) {
	path, err := sandboxPath(sandbox)
	if err != nil {
		return nil, err
	}
	if _, err := segment("save", save); err != nil {
		return nil, err
	}
	var out SandboxRewound
	if err := c.decode(ctx, call{method: http.MethodPost, path: path + "/rewind", in: map[string]string{"save": save}, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// sandboxPath is the route of one sandbox, by its own machine's id.
func sandboxPath(sandbox string) (string, error) {
	id, err := segment("sandbox", sandbox)
	if err != nil {
		return "", err
	}
	return "/v1/sandboxes/" + id, nil
}
