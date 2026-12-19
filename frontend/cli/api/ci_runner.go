package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// A runner's computer's link (contracts/openapi.yaml, linkCIRunner): the WebSocket a computer of a person's own keeps open to the
// API, with its runner's token for a key, over which the runs of the runner's repository give it shares of their steps. The
// computer says what it is (a hello) and is welcomed; then the API asks, each ask with an id - a command run, a file of its
// folder read or written, all it started ended - and the computer answers each by that id. The API's last word, as it ends
// the link, is a bye: whether to link again is in its code. wm ci runner is the computer's side.

// RunnerHello is what a computer says of itself as its link opens.
type RunnerHello struct {
	// its own id among its runner's computers, the same across its links: a computer linked again ends its older link
	Computer   string `json:"computer"`
	Version    string `json:"version"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	CPUs       int    `json:"cpus"`
	MemoryMB   int64  `json:"memory_mb"`
	DiskFreeMB int64  `json:"disk_free_mb"`
	// the folder it works in, which every path the API names is under
	Home string `json:"home"`
}

// RunnerWelcome is the API's answer to a hello: the runner its token is, and the repository whose runs it takes.
type RunnerWelcome struct {
	Runner   string `json:"runner"`
	Name     string `json:"name"`
	Repo     string `json:"repo"`
	Computer string `json:"computer"`
}

// RunnerAsk is one thing the API asks of the computer, by its id - or, with Bye, its last word.
type RunnerAsk struct {
	ID    uint64       `json:"id"`
	Exec  *RunnerExec  `json:"exec,omitempty"`
	Read  *RunnerRead  `json:"read,omitempty"`
	Write *RunnerWrite `json:"write,omitempty"`
	Stop  *struct{}    `json:"stop,omitempty"`
	Bye   *RunnerBye   `json:"bye,omitempty"`
}

// RunnerExec is a command to run in the computer's folder, as its runner's own user.
type RunnerExec struct {
	Cmd      []string          `json:"cmd"`
	Env      map[string]string `json:"env,omitempty"`
	TimeoutS float64           `json:"timeout_s,omitempty"`
	// whether the command is given the runner's token, as WM_RUNNER_TOKEN, to fetch its repository's code with: no other is
	Token bool `json:"token,omitempty"`
}

// RunnerRead is a file of the folder to read: from the byte From on, Most bytes at most.
type RunnerRead struct {
	Path string `json:"path"`
	Most int64  `json:"most"`
	From int64  `json:"from,omitempty"`
}

// RunnerWrite is a file of the folder to write, whole.
type RunnerWrite struct {
	Path string `json:"path"`
	Data []byte `json:"data"`
}

// RunnerBye is the API's last word on a link: its code says whether to link again (RunnerByeEnded) or not.
type RunnerBye struct {
	Code  string `json:"code"`
	Words string `json:"words"`
}

// The codes of a bye.
const (
	// the link ended on its way: link again
	RunnerByeEnded = "ended"
	// this computer linked again, and its newer link stands
	RunnerByeReplaced = "replaced"
	// the runner was withdrawn: its token is good for nothing now
	RunnerByeWithdrawn = "withdrawn"
	// the runner has its most computers linked
	RunnerByeFull = "full"
	// the computer did not say what it is as a link must
	RunnerByeHello = "hello"
)

// RunnerAnswer is the computer's answer to one ask, by its id: Error where it could not do what was asked.
type RunnerAnswer struct {
	ID    uint64             `json:"id"`
	Error string             `json:"error,omitempty"`
	Exec  *RunnerExecAnswer  `json:"exec,omitempty"`
	Read  *RunnerReadAnswer  `json:"read,omitempty"`
	Write *RunnerWriteAnswer `json:"write,omitempty"`
	Stop  *RunnerStopAnswer  `json:"stop,omitempty"`
}

// RunnerExecAnswer is how a command ended: its exit code, what it wrote, how long it took, and whether its output was cut to its
// last part.
type RunnerExecAnswer struct {
	Code   *int   `json:"code"`
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	MS     int64  `json:"ms"`
	Cut    bool   `json:"cut"`
}

// RunnerReadAnswer is a file read: whether it is there, its bytes from where the read began, and its whole size.
type RunnerReadAnswer struct {
	Found bool   `json:"found"`
	Data  []byte `json:"data"`
	Size  int64  `json:"size"`
}

// RunnerWriteAnswer says a file was written.
type RunnerWriteAnswer struct {
	OK bool `json:"ok"`
}

// RunnerStopAnswer says how many of what the computer started were ended.
type RunnerStopAnswer struct {
	Ended int `json:"ended"`
}

// RunnerByeError is a link the API would not open: its bye in place of a welcome.
type RunnerByeError struct {
	Bye RunnerBye
}

func (e *RunnerByeError) Error() string { return e.Bye.Words }

// RunnerLinkEnded is a link that ended with no bye: the API's close, or the connection lost.
type RunnerLinkEnded struct {
	Why string
}

func (e *RunnerLinkEnded) Error() string { return "the link ended: " + e.Why }

// RunnerLink is a computer's open link.
type RunnerLink struct {
	ws      *wsConn
	Welcome RunnerWelcome
}

const (
	// the most one message from the API carries: a file it writes in the folder, as base64 in JSON
	runnerLinkMost = 64 << 20
	// how long the API may say nothing on a link - it pings every 20 seconds - before the link is taken as lost
	runnerLinkIdle = 90 * time.Second
)

// LinkCIRunner opens a runner's computer's link, the Client's key being the runner's token (wmcr_...), says hello, and returns
// the link once the API has welcomed it. A bye in place of a welcome comes back as *RunnerByeError; a token the API does not
// take, as *Error. ctx bounds the opening alone.
func (c *Client) LinkCIRunner(ctx context.Context, hello RunnerHello) (*RunnerLink, error) {
	u := *c.base
	u.Scheme = map[string]string{"https": "wss", "http": "ws"}[c.base.Scheme]
	u.Path = strings.TrimRight(c.base.Path, "/") + "/v1/ci/runners/link"
	u.RawQuery = ""
	header := http.Header{
		"Authorization": {"Bearer " + string(c.key)},
		"User-Agent":    {c.userAgent},
	}
	ws, res, err := wsDial(ctx, u.String(), header)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &ConnError{Host: c.base.Host, Err: err}
	}
	if ws == nil {
		defer res.Body.Close()
		return nil, errorFrom(res, c.now())
	}
	ws.most, ws.idle = runnerLinkMost, runnerLinkIdle
	// (the opening ends with ctx: its connection is shut where ctx ends before the welcome comes)
	stop := context.AfterFunc(ctx, func() { _ = ws.conn.Close() })
	defer stop()
	body, err := json.Marshal(map[string]RunnerHello{"hello": hello})
	if err != nil {
		_ = ws.close()
		return nil, err
	}
	if err := ws.writeMessage(wsText, body); err != nil {
		_ = ws.close()
		return nil, linkErr(ctx, c.base.Host, err)
	}
	_, msg, err := ws.readMessage()
	if err != nil {
		_ = ws.close()
		return nil, linkErr(ctx, c.base.Host, err)
	}
	var first struct {
		Welcome *RunnerWelcome `json:"welcome"`
		Bye     *RunnerBye     `json:"bye"`
	}
	if err := json.Unmarshal(msg, &first); err != nil || first.Welcome == nil && first.Bye == nil {
		_ = ws.close()
		return nil, errors.New("the API answered the hello with neither a welcome nor a bye")
	}
	if first.Bye != nil {
		_ = ws.close()
		return nil, &RunnerByeError{Bye: *first.Bye}
	}
	if !stop() {
		// ctx ended just as the welcome came, and its connection was shut
		_ = ws.close()
		return nil, ctx.Err()
	}
	return &RunnerLink{ws: ws, Welcome: *first.Welcome}, nil
}

// Why an opening link failed: ctx's end, the API's close, or the connection lost.
func linkErr(ctx context.Context, host string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var closed *wsClosed
	if asClosed(err, &closed) {
		return &RunnerLinkEnded{Why: closedWords(closed)}
	}
	return &ConnError{Host: host, Err: err}
}

func closedWords(c *wsClosed) string {
	if c.reason != "" {
		return fmt.Sprintf("%s (%d)", c.reason, c.code)
	}
	return fmt.Sprintf("closed (%d)", c.code)
}

// Next waits for the API's next ask. Its last word comes back as an ask with Bye set; a link that ends without one, as
// *RunnerLinkEnded.
func (l *RunnerLink) Next() (RunnerAsk, error) {
	for {
		op, msg, err := l.ws.readMessage()
		if err != nil {
			var closed *wsClosed
			if asClosed(err, &closed) {
				return RunnerAsk{}, &RunnerLinkEnded{Why: closedWords(closed)}
			}
			return RunnerAsk{}, &RunnerLinkEnded{Why: err.Error()}
		}
		if op != wsText {
			continue
		}
		var a RunnerAsk
		if err := json.Unmarshal(msg, &a); err != nil {
			return RunnerAsk{}, fmt.Errorf("the API said what is not an ask: %w", err)
		}
		return a, nil
	}
}

// Answer sends the answer to an ask. Answers may be sent from several goroutines at once.
func (l *RunnerLink) Answer(a RunnerAnswer) error {
	body, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return l.ws.writeMessage(wsText, body)
}

// Close ends the link.
func (l *RunnerLink) Close() error { return l.ws.close() }
