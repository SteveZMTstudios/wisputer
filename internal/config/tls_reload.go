package config

import (
	"crypto/tls"
	"errors"
	"os"
	"sync"
	"time"
)

// LoadTLSReloading loads certPath/keyPath and returns a TLS config that
// re-reads both files on the next handshake after either file changes. The
// certificate refresh timer can therefore replace a Tailscale certificate on
// disk without restarting the daemon.
func LoadTLSReloading(certPath, keyPath string) (*tls.Config, error) {
	if certPath == "" || keyPath == "" {
		return nil, errors.New("tls.cert and tls.key are required")
	}
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	cur := &cert
	stat := func() (cMod time.Time, cSize int64, kMod time.Time, kSize int64) {
		if fi, err := os.Stat(certPath); err == nil {
			cMod, cSize = fi.ModTime(), fi.Size()
		}
		if fi, err := os.Stat(keyPath); err == nil {
			kMod, kSize = fi.ModTime(), fi.Size()
		}
		return
	}
	cMod, cSize, kMod, kSize := stat()
	tc := &tls.Config{
		MinVersion: tls.VersionTLS12,
		NextProtos: []string{"h2", "http/1.1"},
	}
	tc.GetCertificate = func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		cm, cs, km, ks := stat()
		mu.Lock()
		defer mu.Unlock()
		if !cm.Equal(cMod) || cs != cSize || !km.Equal(kMod) || ks != kSize {
			next, err := tls.LoadX509KeyPair(certPath, keyPath)
			if err == nil {
				cur = &next
				cMod, cSize, kMod, kSize = cm, cs, km, ks
			}
		}
		return cur, nil
	}
	return tc, nil
}
