package main

import (
	"context"

	"wheelmachine/frontend/cli/api"
)

// A deployment's TCP ports, a tool for each thing done with them. The hosted server's are its own copies of these, in the
// same words (tools.json).

// opens a port anyone on the internet may connect to
var opensTCPPorts = annotations{OpenWorldHint: true}

const pTCPPort = `"port":{"type":"integer","minimum":1,"maximum":65535,"description":"The port its app listens on."}`

func tcpPortTools() []tool {
	return []tool{
		define("list_tcp_ports", "List a deployment's TCP ports",
			"A deployment's TCP ports, for an app that speaks something other than HTTP - a database, a message broker, a game's "+
				"server: each port its app listens on, and the address and public port it is reached at. Until TCP ports open, open "+
				"is false and opens_later says so. Answers "+`{"object":"list","data":[tcp_port...],"next":null,"open":true,"opens_later":null}.`,
			object([]string{"deployment"}, pDeployment),
			reads, listTCPPorts),
		define("add_tcp_port", "Add a TCP port to a deployment",
			"Reach a port a deployment's app listens on from anywhere, at address, <name>.run.wheelmachine.ai:<public_port>: every "+
				"byte both ways as it is sent, no TLS added. Its public port is picked from 20000 to 29999 unless public_port asks for "+
				"one. At the port it is given as PORT it follows each new version, then checked by whether it listens there unless it "+
				"has a health path. A Production app only; at most 5 a deployment, and 20 an account. Only the person who deployed it "+
				"can. Until TCP ports open, it is refused.",
			object([]string{"deployment", "port"}, pDeployment, pTCPPort,
				`"public_port":{"type":"integer","minimum":20000,"maximum":29999,"description":"The public port to reach it at, where no other service has it; picked when left out."}`),
			opensTCPPorts, addTCPPort),
		define("delete_tcp_port", "Take a TCP port off a deployment",
			"Close one of a deployment's TCP ports, by the port its app listens on: what is open at it is closed, and its public "+
				"port is let go. Only the person who deployed it can.",
			object([]string{"deployment", "port"}, pDeployment, pTCPPort),
			destroys, deleteTCPPort),
	}
}

type listTCPPortsArgs struct {
	Deployment string `json:"deployment"`
}

func (a *listTCPPortsArgs) check() error { return needDeployment(a.Deployment) }

type addTCPPortArgs struct {
	Deployment string `json:"deployment"`
	Port       int    `json:"port"`
	PublicPort int    `json:"public_port"`
}

func (a *addTCPPortArgs) check() error { return checkTCPPort(a.Deployment, a.Port, "add") }

type deleteTCPPortArgs struct {
	Deployment string `json:"deployment"`
	Port       int    `json:"port"`
}

func (a *deleteTCPPortArgs) check() error { return checkTCPPort(a.Deployment, a.Port, "delete") }

func checkTCPPort(deployment string, port int, doing string) error {
	if err := needDeployment(deployment); err != nil {
		return err
	}
	if port < 1 || port > 65535 {
		return inputf("say which port to %s: the port its app listens on, from 1 to 65535", doing)
	}
	return nil
}

func listTCPPorts(ctx context.Context, c *api.Client, a *listTCPPortsArgs) (any, error) {
	id, err := c.FindDeployment(ctx, a.Deployment)
	if err != nil {
		return nil, err
	}
	list, err := c.ListTCPPorts(ctx, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"object": "list", "data": list.Data, "next": nil, "open": list.Open, "opens_later": list.OpensLater}, nil
}

func addTCPPort(ctx context.Context, c *api.Client, a *addTCPPortArgs) (any, error) {
	id, err := c.FindDeployment(ctx, a.Deployment)
	if err != nil {
		return nil, err
	}
	return c.AddTCPPort(ctx, id, a.Port, a.PublicPort)
}

func deleteTCPPort(ctx context.Context, c *api.Client, a *deleteTCPPortArgs) (any, error) {
	id, err := c.FindDeployment(ctx, a.Deployment)
	if err != nil {
		return nil, err
	}
	if err := c.RemoveTCPPort(ctx, id, a.Port); err != nil {
		return nil, err
	}
	return map[string]any{"deployment": id, "port": a.Port, "removed": true}, nil
}
