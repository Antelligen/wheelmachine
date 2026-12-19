package fakeapi

import (
	"cmp"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A deployment's TCP ports, as the API answers them: closed until TCPOpen - listed with the words they open later in, an add
// refused in them - then added at a public port from 20000 on, or the one asked for, listed by the port inside and taken off.

// TCPOpen opens TCP ports, or closes them again.
func (s *Server) TCPOpen(open bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tcpOpen = open
}

func (s *Server) tcpRoutes(mux *http.ServeMux) {
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /v1/deployments/{deployment_id}/tcp-ports":           s.listTCPPorts,
		"POST /v1/deployments/{deployment_id}/tcp-ports":          s.addTCPPort,
		"DELETE /v1/deployments/{deployment_id}/tcp-ports/{port}": s.removeTCPPort,
	} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			s.mu.Lock()
			closed := s.Deploy.Closed
			s.mu.Unlock()
			if closed {
				refuse(w, r, Refusal{Status: 501, Code: "not_open", Detail: "Deploy is not open yet"})
				return
			}
			if s.held(w, r, pattern) {
				return
			}
			fn(w, r)
		})
	}
}

// The words TCP ports are shown with before they open, and those an add is refused in then.
const (
	tcpSoon  = "Opens later"
	tcpLater = "TCP ports open later."
)

// A TCP port as the API says it: reached at the deployment's own name. The caller holds s.mu.
func (s *Server) tcpPortView(d *api.Deployment, x api.TCPPort) api.TCPPort {
	host := "shop.run.wheelmachine.ai"
	if d.URL != nil {
		if u, err := url.Parse(*d.URL); err == nil && u.Hostname() != "" {
			host = u.Hostname()
		}
	}
	x.Object, x.Deployment, x.Host, x.Open = "tcp_port", d.ID, host, s.tcpOpen
	x.Address = net.JoinHostPort(host, strconv.Itoa(x.PublicPort))
	return x
}

func (s *Server) listTCPPorts(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	out := []api.TCPPort{}
	for _, x := range s.tcpPorts[d.ID] {
		out = append(out, s.tcpPortView(d, x))
	}
	var later *string
	if !s.tcpOpen {
		later = api.Ptr(tcpSoon)
	}
	reply(w, 200, map[string]any{"object": "list", "data": out, "next": nil, "open": s.tcpOpen, "opens_later": later})
}

func (s *Server) addTCPPort(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Port       *int `json:"port"`
		PublicPort *int `json:"public_port"`
	}
	if !decode(w, r, &body, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	if !s.tcpOpen {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: tcpLater})
		return
	}
	if body.Port == nil || *body.Port < 1 || *body.Port > 65535 {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "port is the port its app listens on: a number from 1 to 65535"})
		return
	}
	if body.PublicPort != nil && *body.PublicPort < 1024 {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "public ports below 1024 are not given: pick one from 20000 to 29999, or leave public_port out"})
		return
	}
	if s.tcpPorts == nil {
		s.tcpPorts = map[string][]api.TCPPort{}
	}
	public, taken := 20000, map[int]bool{}
	for _, list := range s.tcpPorts {
		for _, x := range list {
			taken[x.PublicPort] = true
		}
	}
	for _, x := range s.tcpPorts[d.ID] {
		if x.Port == *body.Port {
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "port " + strconv.Itoa(x.Port) + " has a TCP port already: " +
				s.tcpPortView(d, x).Address})
			return
		}
	}
	if len(s.tcpPorts[d.ID]) >= 5 {
		refuse(w, r, Refusal{Status: 429, Code: "limit_reached", Detail: "a deployment has at most 5 TCP ports, and an account 20: take one off first"})
		return
	}
	if body.PublicPort != nil {
		if public = *body.PublicPort; taken[public] {
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "public port " + strconv.Itoa(public) + " is taken: pick another, or leave public_port out"})
			return
		}
	}
	for taken[public] {
		public++
	}
	x := api.TCPPort{Port: *body.Port, PublicPort: public, CreatedAt: s.Now().UTC()}
	s.tcpPorts[d.ID] = append(s.tcpPorts[d.ID], x)
	slices.SortFunc(s.tcpPorts[d.ID], func(a, b api.TCPPort) int { return cmp.Compare(a.Port, b.Port) })
	reply(w, 201, s.tcpPortView(d, x))
}

func (s *Server) removeTCPPort(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	port, err := strconv.Atoi(r.PathValue("port"))
	for i, x := range s.tcpPorts[d.ID] {
		if err == nil && x.Port == port && !strings.HasPrefix(r.PathValue("port"), "0") {
			s.tcpPorts[d.ID] = append(s.tcpPorts[d.ID][:i], s.tcpPorts[d.ID][i+1:]...)
			w.WriteHeader(204)
			return
		}
	}
	refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such TCP port on this deployment"})
}
