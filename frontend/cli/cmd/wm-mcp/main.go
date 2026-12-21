// Command wm-mcp is the Wheelmachine API as an MCP server over standard input and output: JSON-RPC 2.0, a message
// a line. It logs to standard error only; standard output carries nothing but messages.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"wheelmachine/frontend/cli/api"
)

const help = `wm-mcp - the Wheelmachine API as an MCP server, over standard input and output

An MCP client starts it and speaks JSON-RPC 2.0 with it, one message a line. It speaks MCP
2026-07-28, where every request carries its version, and 2025-11-25, 2025-06-18, 2025-03-26 and
2024-11-05, which begin with initialize. It writes its log to standard error.

The API key comes from WHEELMACHINE_API_KEY, else from the one wm login kept; the API is at
WHEELMACHINE_BASE_URL, else https://api.wheelmachine.ai.

search_docs looks in the docs, and needs no key: it reads them from WHEELMACHINE_DOCS_URL, else
https://docs.wheelmachine.ai, and keeps a copy of them in this computer's cache folder.

Tools: search_docs, list_machines, create_machine, get_machine, run_command, read_file, write_file,
pause_machine, start_machine, stop_machine, fork_machine, backup_machine, list_backups,
delete_machine, list_regions, list_sizes, list_secrets, give_secrets, set_network, list_apps, list_new_machine_apps, set_new_machine_app,
turn_app_on, turn_app_off, show_app, open_app, take_screenshot, use_screen, list_repositories,
open_pull_request, list_code, list_team_repositories, ask_for_repository, make_repository, whoami.
`

func main() {
	for _, arg := range os.Args[1:] {
		switch strings.TrimLeft(arg, "-") {
		case "version", "v":
			fmt.Println("wm-mcp " + api.Version)
			return
		case "help", "h":
			fmt.Print(help)
			if deployListed {
				fmt.Print("\nA folder is sent only from inside the folder it was started in, or those " + envDeployRoots + " names.\n")
			}
			return
		}
		fmt.Fprintf(os.Stderr, "wm-mcp: it takes no %q; see wm-mcp -h\n", arg)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := log.New(os.Stderr, "wm-mcp: ", log.LstdFlags)
	s := newServer(logger, func() (*api.Client, error) {
		return api.NewFromEnv(os.Getenv, clientOptions()...)
	})
	// (CI's tools listed where CI is open to its key, as the API says once: tools_ci.go)
	s.askCI(ctx)
	logger.Printf("%s ready: MCP %s, and %s after initialize", api.Version, latestVersion, strings.Join(handshakeVersions, ", "))
	if err := s.serve(ctx, os.Stdin, os.Stdout); err != nil {
		logger.Printf("stopped: %v", err)
		os.Exit(1)
	}
}

// What every client of this server's is made with: its name in the User-Agent, and each of its calls marked as an agent's
// (api.WithAgentMark), so that the API holds it to its person's rules for agents on Deploy - a delete, a limit raised, waiting for
// their OK - as it holds the hosted server's. A mark only adds rules to a call; wm's own calls carry none.
func clientOptions() []api.Option {
	return []api.Option{api.WithUserAgent("wm-mcp/" + api.Version), api.WithAgentMark("wm-mcp")}
}
