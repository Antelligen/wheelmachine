package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/term"
)

// wm ssh <machine> opens an interactive shell in a machine - a terminal of its own, over the API's terminal stream.
// With `-- <command>` it runs one command on a terminal instead of a shell. The local terminal goes into raw mode so
// keys reach the machine as they are typed, follows window changes, and is put back on exit; wm exits with the
// command's own exit code.
func (a *app) ssh(ctx context.Context, args []string) error {
	fs := a.flags("ssh", "wm ssh <machine> [flags] [-- <command> [args...]]", "Open an interactive shell in a machine, or "+
		"run one command on a terminal. The local terminal is put into raw mode and follows window changes; wm exits with "+
		"the command's exit code.")
	root := fs.Bool("root", false, "open it as root inside the machine; --root=false as its user; left out, as the machine runs its "+
		"terminals: as root on a machine made with --root, else as its user")
	cwd := fs.String("cwd", "", "where it starts, an absolute `path`; the work folder when left out")
	termKind := fs.String("term", "", "the terminal's kind (TERM); the local $TERM when left out")
	machine, command, err := parseHead(fs, args)
	if err != nil {
		return err
	}
	c, id, err := a.machine(ctx, machine)
	if err != nil {
		return err
	}
	opts := api.TerminalOptions{Command: command, Cwd: *cwd, Term: or(*termKind, a.getenv("TERM")), User: userAsked(fs, *root)}
	return a.onTerminal(ctx, func(cols, rows int) (*api.Terminal, error) {
		opts.Cols, opts.Rows = cols, rows
		return c.OpenTerminal(ctx, id, opts)
	})
}

// onTerminal drives a terminal that `open` opens, with the local window's size where there is one (0 and 0 where there is none):
// the local terminal in raw mode and following window changes while it is open, what is typed sent to it and what it shows
// written out until it ends; then wm's exit is its command's exit code, or 1 with why it closed.
func (a *app) onTerminal(ctx context.Context, open func(cols, rows int) (*api.Terminal, error)) error {
	return a.onTerminalFrom(ctx, a.stdin, open)
}

// onTerminalFrom is onTerminal with what is typed read from keys, in place of stdin itself: wm run reads stdin through a
// reader of its own, so that what is typed once the terminal has ended reaches the question it asks then.
func (a *app) onTerminalFrom(ctx context.Context, keys io.Reader, open func(cols, rows int) (*api.Terminal, error)) error {
	stdin, stdinIsTTY := a.stdin.(*os.File)
	stdout, stdoutIsTTY := a.stdout.(*os.File)
	interactive := stdinIsTTY && term.IsTerminal(stdin) && stdoutIsTTY && term.IsTerminal(stdout)
	cols, rows := 0, 0
	if interactive {
		if c, r, err := term.Size(stdout); err == nil {
			cols, rows = c, r
		}
	}

	t, err := open(cols, rows)
	if err != nil {
		return err
	}
	defer t.Close()

	if interactive {
		restore, err := term.Raw(stdin)
		if err == nil {
			defer restore()
			stop := term.OnResize(stdout, func(cols, rows int) { _ = t.Resize(cols, rows) })
			defer stop()
		}
	}

	// keystrokes to the machine, until stdin ends or the context is cancelled
	typing := make(chan error, 1)
	go func() { typing <- pumpStdin(ctx, keys, t) }()

	// the program's output to the screen, until it ends
	out := a.stdout.(io.Writer)
	for {
		data, err := t.Receive()
		if err != nil {
			if api.IsTerminalEnd(err) {
				break
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if len(data) > 0 {
			if _, werr := out.Write(data); werr != nil {
				return werr
			}
		}
	}
	select {
	case <-typing:
	default:
	}

	end := t.End()
	switch {
	case end == nil:
		return errors.New("the terminal ended without saying how")
	case end.ExitCode != nil:
		if *end.ExitCode != 0 {
			return &exitError{code: exitCode(*end.ExitCode)}
		}
		return nil
	default:
		// closed, not ended by the program: say why, and exit non-zero
		fmt.Fprintf(a.stderr, "wm: %s\n", or(end.Message, "the terminal closed"))
		return &exitError{code: 1}
	}
}

// pumpStdin sends what is typed to the terminal until stdin ends or the context is cancelled.
func pumpStdin(ctx context.Context, in io.Reader, t *api.Terminal) error {
	buf := make([]byte, 32*1024)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, err := in.Read(buf)
		if n > 0 {
			if serr := t.Send(buf[:n]); serr != nil {
				return serr
			}
		}
		if err != nil {
			return err
		}
	}
}
