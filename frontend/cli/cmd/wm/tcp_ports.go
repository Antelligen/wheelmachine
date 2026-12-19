package main

import (
	"context"
	"fmt"
	"strconv"
)

// A deployment's TCP ports: an app that speaks something other than HTTP - a database, a message broker, a game's server -
// reached from anywhere at a public port of its own, every byte both ways as it is sent.

const tcpPortsHelp = `Usage: wm deployments tcp-ports <command> [arguments] [flags]

  ls <deployment>          its TCP ports: the address that reaches each, and what is open at it
  add <deployment> <port>  reach the port its app listens on from anywhere, at a public port of its own
  rm <deployment> <port>   take a TCP port off: what is open at it is closed

Run wm deployments tcp-ports <command> -h for a command's flags.
`

var tcpPortCommands = map[string]subcommand{
	"ls":  (*app).tcpPortsList,
	"add": (*app).tcpPortsAdd,
	"rm":  (*app).tcpPortsRemove,
}

func (a *app) deploymentsTCPPorts(ctx context.Context, args []string) error {
	return a.group(ctx, "deployments tcp-ports", tcpPortsHelp, tcpPortCommands, args)
}

// The deployment and the port inside it a command names.
func tcpPortWords(words []string) (string, int, error) {
	if err := count(words, 2, 2, "which deployment, and which port"); err != nil {
		return "", 0, err
	}
	port, err := strconv.Atoi(words[1])
	if err != nil || port < 1 || port > 65535 {
		return "", 0, usagef("a port is a number from 1 to 65535, not %q", words[1])
	}
	return words[0], port, nil
}

func (a *app) tcpPortsList(ctx context.Context, args []string) error {
	fs := a.flags("deployments tcp-ports ls", "wm deployments tcp-ports ls <deployment>", "List a deployment's TCP ports: the "+
		"port its app listens on, the address that reaches it, the connections open now, the times one woke its app and those refused.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	list, err := c.ListTCPPorts(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(list.Data)
	case a.quiet:
		for _, x := range list.Data {
			fmt.Fprintln(a.stdout, x.Address)
		}
		return nil
	}
	if !list.Open {
		a.say("TCP ports open later.")
	}
	now := a.now()
	t := a.table("PORT", "ADDRESS", "OPEN", "WOKE", "REFUSED", "LAST REFUSED")
	for _, x := range list.Data {
		last := "-"
		if x.LastRefused != nil {
			last = age(x.LastRefused.At, now) + " ago: " + clean(x.LastRefused.Why)
		}
		open := strconv.Itoa(x.Connections)
		if !x.Open {
			open = "not taking connections"
		}
		t.row(strconv.Itoa(x.Port), x.Address, open, strconv.Itoa(x.Woke), strconv.Itoa(x.Refused), last)
	}
	return t.flush()
}

func (a *app) tcpPortsAdd(ctx context.Context, args []string) error {
	fs := a.flags("deployments tcp-ports add", "wm deployments tcp-ports add <deployment> <port> [--public <port>]",
		"Reach a port a deployment's app listens on from anywhere - for an app that speaks something other than HTTP, such as a "+
			"database, a message broker or a game's server - at a public port of its own, every byte both ways as it is sent: "+
			"nothing added, no TLS added (use the app's own). Its public port is picked from 20000 to 29999 unless you ask for "+
			"one. At the port it is given as PORT, it follows each new version, which is then checked by whether it listens there "+
			"unless it has a health path. A connection to it asleep wakes it, whoever connects; the app is not told the address a "+
			"connection comes from. A Production app only; at most 5 a deployment, and 20 an account. Only the person who deployed it can.")
	public := fs.Int("public", 0, "the public `port` to reach it at, from 20000 to 29999, where no other service has it")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	deployment, port, err := tcpPortWords(words)
	if err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, deployment)
	if err != nil {
		return err
	}
	x, err := c.AddTCPPort(ctx, id, port, *public)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(x)
	case a.quiet:
		fmt.Fprintln(a.stdout, x.Address)
		return nil
	}
	a.say("Added TCP port %d. Reach it at:", x.Port)
	fmt.Fprintln(a.stdout, x.Address)
	return nil
}

func (a *app) tcpPortsRemove(ctx context.Context, args []string) error {
	fs := a.flags("deployments tcp-ports rm", "wm deployments tcp-ports rm <deployment> <port>", "Take a TCP port off a "+
		"deployment, by the port its app listens on: what is open at it is closed, and its address takes nothing more. Its public "+
		"port is kept for the deployment 30 days - a week at the least, where no other is free: adding the same port again then gets it "+
		"back. Only the person who deployed it can.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	deployment, port, err := tcpPortWords(words)
	if err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, deployment)
	if err != nil {
		return err
	}
	if err := c.RemoveTCPPort(ctx, id, port); err != nil {
		return err
	}
	a.say("Took TCP port %d off.", port)
	return nil
}
