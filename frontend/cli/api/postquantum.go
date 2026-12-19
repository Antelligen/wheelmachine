package api

import "crypto/tls"

// The TLS the CLI speaks to Wheelmachine: the hybrid post-quantum key exchanges first - X25519MLKEM768 (ML-KEM-768 with
// X25519) above all - so that what a person's commands, keys and terminals carry, recorded today, cannot be opened by a
// quantum computer later; then the classical ones, for a network in between that has none. Go offers them by default since
// 1.24; said here in so many words, so that no default, no GODEBUG and no older go line can take them away unseen.
func postQuantumTLS(serverName string) *tls.Config {
	return &tls.Config{ServerName: serverName, MinVersion: tls.VersionTLS12, CurvePreferences: []tls.CurveID{
		tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.SecP384r1MLKEM1024, tls.X25519, tls.CurveP256, tls.CurveP384}}
}
