package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"wheelmachine/frontend/cli/api"
)

const codeHelp = `Usage: wm code [command]

  (none)                                      the code hosts connected, and the repositories your teams are given
  connect github                              where to install Wheelmachine's GitHub App (open it signed in to Wheelmachine)
  connect gitlab <token> [address]            connect a GitLab group by its access token (address: https://gitlab.com)
  connect bitbucket                           where to connect Bitbucket (on the dashboard, signed in: one approval)
  disconnect <connection>                     take a connection away, with every repository given of it
  repos <connection>                          the repositories a connection reaches
  grant <team> <connection> <repo> <read|write>   give a team a repository, to read or to push too
  grant <team> <connection> every <read|write>    give a team every repository the connection reaches, now and later
  revoke <team> <grant>                       take a repository from a team, or every repository it was given
  make <connection> <name> [--team <team>] [--public] [--read] [--description <words>]
                                              make a repository there and give it to a team at once, to push too

A machine reaches its team's repositories with plain git (git clone https://github.com/acme/api.git) and never holds
a token. A fetch works only for a repository its team may read, and a push only for one it may write.
Owners and admins connect GitHub, GitLab and Bitbucket; a team's full managers, owners and admins give it repositories.
A member asks them for another: wm requests ask repo <owner/name> --team <team> [--write].
Owners and admins, or you in your own account, make a new one on GitHub or GitLab with wm code make: private
unless --public, given to the team named (left out, your one team) to push too unless --read. An agent's key makes
private ones alone.
In your own account, a connection you make gives your teams every repository it reaches, to push too.
Where a team is given a repository alone and every repository too, the one that gives more holds.
Bitbucket's repositories are given to read: Wheelmachine pushes nothing to Bitbucket.

wm machines repos <machine> says what one machine reaches; wm machines pull-request opens a pull request from it.
` + codeModeHelp

// wm code: code access - the GitHub, GitLab and Bitbucket an account connects, and the repositories its teams are given.
func (a *app) codeCmd(ctx context.Context, args []string) error {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(a.stdout, codeHelp)
		return nil
	}
	if len(args) > 0 && codeModeWords[args[0]] {
		return a.codeModeCmd(ctx, args)
	}
	if len(args) > 0 && args[0] == "make" {
		return a.codeMake(ctx, args[1:])
	}
	fs := a.flags("code", "wm code [command]", "The code hosts connected, and the repositories your teams are given.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	if len(words) == 0 {
		code, err := c.Code(ctx)
		if err != nil {
			return err
		}
		if a.json {
			return a.printJSON(code)
		}
		names := map[string]string{}
		t := a.table("CONNECTION", "ID", "HOST", "")
		for _, cn := range code.Connections {
			names[cn.ID] = cn.Name
			note := ""
			if cn.Suspended {
				note = "suspended on GitHub"
			}
			t.row(cn.Name, cn.ID, cn.Host, note)
		}
		t.flush()
		if len(code.Grants) > 0 {
			fmt.Fprintln(a.stdout)
			g := a.table("TEAM", "REPOSITORY", "ACCESS", "GRANT")
			for _, gr := range code.Grants {
				access := "read"
				if gr.Access == "write" {
					access = "read and push"
				}
				g.row(gr.Project, grantWhat(gr, names), access, gr.ID)
			}
			g.flush()
		}
		return nil
	}
	switch words[0] {
	case "connect":
		if len(words) >= 2 && words[1] == "github" && len(words) == 2 {
			link, err := c.GitHubInstallURL(ctx)
			if err != nil {
				return err
			}
			fmt.Fprintln(a.stdout, link)
			return nil
		}
		if len(words) >= 3 && words[1] == "gitlab" && len(words) <= 4 {
			address := ""
			if len(words) == 4 {
				address = words[3]
			}
			cn, err := c.ConnectGitLab(ctx, address, words[2])
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(cn)
			}
			fmt.Fprintf(a.stdout, "connected %s (%s): %s\n", cn.Name, cn.Host, cn.ID)
			return nil
		}
		if len(words) == 2 && words[1] == "bitbucket" {
			// (approved on Bitbucket in the browser that set out, signed in to the dashboard: a key cannot take that way)
			code, err := c.Code(ctx)
			if err != nil {
				return err
			}
			if !code.Bitbucket {
				return errors.New("Bitbucket can't be connected yet: it opens later")
			}
			fmt.Fprintln(a.stdout, "connect Bitbucket signed in to the dashboard, on its Code page: https://app.wheelmachine.ai/code")
			return nil
		}
		return usagef("%s", "wm code connect github | wm code connect gitlab <token> [address] | wm code connect bitbucket")
	case "disconnect":
		if len(words) != 2 {
			return usagef("%s", "wm code disconnect <connection>")
		}
		return c.DisconnectCode(ctx, words[1])
	case "repos":
		if len(words) != 2 {
			return usagef("%s", "wm code repos <connection>")
		}
		repos, err := c.CodeRepos(ctx, words[1])
		if err != nil {
			return err
		}
		if a.json {
			return a.printJSON(repos)
		}
		for _, r := range repos {
			fmt.Fprintln(a.stdout, r.Repo)
		}
		return nil
	case "grant":
		if len(words) != 5 || words[4] != "read" && words[4] != "write" {
			return usagef("%s", "wm code grant <team> <connection> <repo|every> <read|write>")
		}
		repo := words[3]
		if repo == "every" {
			repo = api.EveryRepo
		}
		gr, err := c.GrantCode(ctx, words[1], words[2], repo, words[4])
		if err != nil {
			return err
		}
		if a.json {
			return a.printJSON(gr)
		}
		fmt.Fprintf(a.stdout, "%s given %s to %s: %s\n", gr.Project, grantWhat(*gr, nil), gr.Access, gr.ID)
		return nil
	case "revoke":
		if len(words) != 3 {
			return usagef("%s", "wm code revoke <team> <grant>")
		}
		return c.RevokeCode(ctx, words[1], words[2])
	}
	return usagef("%s", "wm code [connect|disconnect|repos|grant|revoke|make]: see wm code -h")
}

// wm code make: a repository made on a connection's host and given to a team at once.
func (a *app) codeMake(ctx context.Context, args []string) error {
	fs := a.flags("code make", "wm code make <connection> <name> [--team <team>] [--public] [--read] [--description <words>]",
		"Make a repository on a connected GitHub account or GitLab group, and give it to a team at once, so its machines and agents "+
			"work on it straight away. It is private unless --public, with a README on its default branch. In an organisation, its "+
			"owners and admins make repositories; in your own account, you do. An agent's key makes private ones alone.")
	team := fs.String("team", "", "the team given it, by its id or its name; left out, your one team")
	public := fs.Bool("public", false, "make it public, not private")
	read := fs.Bool("read", false, "give the team it to read alone, not to push too")
	description := fs.String("description", "", "one line shown with it on GitHub or GitLab")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which connection and the new repository's name"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	made, err := c.MakeRepository(ctx, words[0], api.RepoCreate{Name: words[1], Public: *public, Description: *description, Project: *team, Read: *read})
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(made)
	}
	if made.Grant == nil {
		fmt.Fprintln(a.stdout, made.URL)
		if made.Note != nil && !a.quiet {
			fmt.Fprintln(a.stderr, *made.Note)
		}
		return nil
	}
	access := "read"
	if made.Grant.Access == "write" {
		access = "read and push"
	}
	fmt.Fprintln(a.stdout, made.URL)
	if !a.quiet {
		fmt.Fprintf(a.stderr, "made %s, given to %s to %s: %s\n", made.Repo, made.Grant.Project, access, made.Grant.ID)
	}
	return nil
}

// What a grant gives, as wm says it: a repository by its host and path, or every repository of a connection, by its name where
// it is known.
func grantWhat(gr api.CodeGrant, names map[string]string) string {
	if gr.Repo != api.EveryRepo {
		return gr.Host + "/" + gr.Repo
	}
	if name := names[gr.Connection]; name != "" {
		return "every repository of " + name + " (" + gr.Host + ")"
	}
	return "every repository of " + gr.Connection + " (" + gr.Host + ")"
}

// wm machines repos: the repositories a machine reaches, and whether a push will go.
func (a *app) machinesRepos(ctx context.Context, args []string) error {
	fs := a.flags("machines repos", "wm machines repos <machine>", "The GitHub, GitLab and Bitbucket repositories a machine reaches now, each to read "+
		"or to push too, and whether a push will go: its holder's own account linked there. The branches no machine pushes to are said below them.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which machine"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	list, err := c.MachineRepositories(ctx, id)
	if err != nil {
		return err
	}
	if list.Data == nil {
		list.Data = []api.MachineRepository{}
	}
	switch {
	case a.json:
		return a.printJSON(list)
	case a.quiet:
		for _, r := range list.Data {
			fmt.Fprintln(a.stdout, r.Repository)
		}
		return nil
	}
	t := a.table("REPOSITORY", "HOST", "ACCESS", "A PUSH")
	for _, r := range list.Data {
		access, push := "read", "not to this one"
		if r.Access == "write" {
			access, push = "read and push", "goes"
			if !r.CanPush {
				push = "needs its holder's own account linked: the Code page, Your accounts"
			}
		}
		t.row(r.Repository, r.Host, access, push)
	}
	t.flush()
	if len(list.Data) > 0 && len(list.Protected) > 0 {
		fmt.Fprintf(a.stdout, "\nNo machine pushes to %s: changes reach them through a pull request, or a merge request on GitLab.\n", strings.Join(list.Protected, ", "))
	}
	return nil
}

// wm machines pull-request: a pull request from a machine, or on GitLab the line of git that opens one.
func (a *app) machinesPullRequest(ctx context.Context, args []string) error {
	fs := a.flags("machines pull-request", "wm machines pull-request <machine> <repository> --head <branch> --base <branch> --title <words>",
		"Open a pull request from a branch of a repository the machine may push to. Only the person who holds the machine may ask. This does not "+
			"merge, approve or close anything: people do. On GitHub it opens under the holder's own linked account. On GitLab it prints the line of "+
			"git to run in the clone in the machine, which opens a merge request as it pushes; a body with a line beginning with / is refused there, "+
			"as GitLab would run that line as a command.")
	head := fs.String("head", "", "the branch with the changes")
	base := fs.String("base", "", "the branch to merge them into; it may be a protected one")
	title := fs.String("title", "", "one line saying what it changes")
	body := fs.String("body", "", "what it changes and how it was tested")
	bodyFile := fs.String("body-file", "", "read the body from this file; - for standard input")
	draft := fs.Bool("draft", false, "open it as a draft")
	host := fs.String("host", "", "the repository's host, only where the same path is on two of them")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which machine and which repository"); err != nil {
		return err
	}
	if *head == "" || *base == "" || *title == "" {
		return usagef("%s", "wm machines pull-request needs --head, --base and --title")
	}
	if *body != "" && *bodyFile != "" {
		return usagef("%s", "give --body or --body-file, not both")
	}
	text := *body
	if *bodyFile != "" {
		var read []byte
		if *bodyFile == "-" {
			read, err = io.ReadAll(a.stdin)
		} else {
			read, err = os.ReadFile(*bodyFile)
		}
		if err != nil {
			return err
		}
		text = string(read)
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	p, err := c.OpenPullRequest(ctx, id, api.PullRequestCreate{Repository: words[1], Host: *host, Head: *head, Base: *base, Title: *title, Body: text, Draft: *draft})
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(p)
	case p.Opened && p.URL != nil:
		fmt.Fprintln(a.stdout, *p.URL)
	case p.Run != nil:
		if p.Note != nil && !a.quiet {
			fmt.Fprintln(a.stderr, *p.Note)
		}
		fmt.Fprintln(a.stdout, *p.Run)
	}
	return nil
}
