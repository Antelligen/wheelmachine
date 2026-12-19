package api

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The CLI's lines to Wheelmachine end on X25519MLKEM768 where the other end has it - its requests (defaultHTTPClient) and its
// terminals' WebSockets (postQuantumTLS, as ws.go dials) alike - and still on a classical exchange where the other end has
// none, as a network in between may: X25519, or P-256 for one held to FIPS.
func TestTheCLIsLinesArePostQuantumWhereTheOtherEndIs(t *testing.T) {
	for _, c := range []struct {
		who    string
		server []tls.CurveID
		want   tls.CurveID
	}{
		{"an end with the hybrid", nil, tls.X25519MLKEM768},
		{"an end with X25519 alone", []tls.CurveID{tls.X25519}, tls.X25519},
		{"an end held to P-256", []tls.CurveID{tls.CurveP256}, tls.CurveP256},
	} {
		seen := make(chan tls.CurveID, 1)
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen <- r.TLS.CurveID
			w.WriteHeader(http.StatusNoContent)
		}))
		srv.TLS = &tls.Config{CurvePreferences: c.server}
		srv.StartTLS()
		roots := x509.NewCertPool()
		roots.AddCert(srv.Certificate())
		// its requests
		client := defaultHTTPClient()
		client.Transport.(*http.Transport).TLSClientConfig.RootCAs = roots
		res, err := client.Get(srv.URL)
		if err != nil {
			srv.Close()
			t.Fatalf("%s: %v", c.who, err)
		}
		_ = res.Body.Close()
		if got := <-seen; got != c.want {
			t.Errorf("%s, a request: %v, want %v", c.who, got, c.want)
		}
		// its terminals' lines, as ws.go begins one
		raw, err := net.DialTimeout("tcp", srv.Listener.Addr().String(), 10*time.Second)
		if err != nil {
			srv.Close()
			t.Fatal(err)
		}
		cfg := postQuantumTLS("127.0.0.1")
		cfg.RootCAs = roots
		conn := tls.Client(raw, cfg)
		if err := conn.Handshake(); err != nil {
			srv.Close()
			t.Fatalf("%s, a terminal's line: %v", c.who, err)
		}
		if got := conn.ConnectionState().CurveID; got != c.want {
			t.Errorf("%s, a terminal's line: %v, want %v", c.who, got, c.want)
		}
		_ = conn.Close()
		srv.Close()
	}
}
