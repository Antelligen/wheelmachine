package api

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

// A deployment's TCP ports: an app that speaks something other than HTTP - a database, a message broker, a game's server -
// reached from anywhere at a public port of its own, every byte both ways as it is sent.

// TCPPort is one of a deployment's TCP ports: the port its app listens on, and the address that reaches it.
type TCPPort struct {
	Object      string          `json:"object"`
	Deployment  string          `json:"deployment"`
	Port        int             `json:"port"`
	PublicPort  int             `json:"public_port"`
	Host        string          `json:"host"`
	Address     string          `json:"address"`
	Open        bool            `json:"open"`
	Connections int             `json:"connections"`
	Taken       int             `json:"taken"`
	Woke        int             `json:"woke"`
	LastWokeAt  *time.Time      `json:"last_woke_at"`
	Refused     int             `json:"refused"`
	LastRefused *TCPPortRefusal `json:"last_refused"`
	CreatedAt   time.Time       `json:"created_at"`
}

// TCPPortRefusal is a connection a TCP port refused or closed, and why.
type TCPPortRefusal struct {
	At  time.Time `json:"at"`
	Why string    `json:"why"`
}

// TCPPorts is a deployment's TCP ports, and whether they are open yet: OpensLater says so until they are.
type TCPPorts struct {
	Data       []TCPPort `json:"data"`
	Open       bool      `json:"open"`
	OpensLater *string   `json:"opens_later"`
}

func tcpPortsPath(deployment string) (string, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return "", err
	}
	return "/v1/deployments/" + id + "/tcp-ports", nil
}

// ListTCPPorts gives a deployment's TCP ports, by the port its app listens on.
func (c *Client) ListTCPPorts(ctx context.Context, deployment string) (*TCPPorts, error) {
	path, err := tcpPortsPath(deployment)
	if err != nil {
		return nil, err
	}
	var out TCPPorts
	if err := c.decode(ctx, call{method: http.MethodGet, path: path, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	if out.Data == nil {
		out.Data = []TCPPort{}
	}
	return &out, nil
}

// AddTCPPort adds a TCP port at the port a deployment's app listens on; public, where it is not 0, is the public port asked for.
func (c *Client) AddTCPPort(ctx context.Context, deployment string, port, public int) (*TCPPort, error) {
	path, err := tcpPortsPath(deployment)
	if err != nil {
		return nil, err
	}
	in := map[string]int{"port": port}
	if public != 0 {
		in["public_port"] = public
	}
	var out TCPPort
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: path, in: in, create: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RemoveTCPPort takes a deployment's TCP port at that port off: what is open at it is closed.
func (c *Client) RemoveTCPPort(ctx context.Context, deployment string, port int) error {
	path, err := tcpPortsPath(deployment)
	if err != nil {
		return err
	}
	return c.decodeHeld(ctx, call{method: http.MethodDelete, path: path + "/" + strconv.Itoa(port), timeout: callTimeout}, nil)
}
