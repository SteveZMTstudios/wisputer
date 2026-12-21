package config

import (
	"crypto/tls"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseTailscaleStatus(t *testing.T) {
	good := []byte(`{"BackendState":"Running","CertDomains":["cardputer.tailnet.ts.net"],"Self":{"DNSName":"cardputer.tailnet.ts.net."}}`)
	if d, err := ParseTailscaleStatus(good); err != nil || d != "cardputer.tailnet.ts.net" {
		t.Errorf("good status = %q, %v", d, err)
	}
	fallback := []byte(`{"BackendState":"Running","CertDomains":["fallback.tailnet.ts.net"],"Self":{"DNSName":""}}`)
	if d, err := ParseTailscaleStatus(fallback); err != nil || d != "fallback.tailnet.ts.net" {
		t.Errorf("fallback domain = %q, %v", d, err)
	}
	for _, bad := range [][]byte{
		[]byte(`{"BackendState":"Stopped","Self":{"DNSName":"x.ts.net."}}`),
		[]byte(`{"BackendState":"Running","Self":{"DNSName":""}}`),
		[]byte(`{"BackendState":"Running","Self":{"DNSName":"bad name/x"}}`),
		[]byte(`not json`),
	} {
		if d, err := ParseTailscaleStatus(bad); err == nil {
			t.Errorf("bad status %s accepted as %q", bad, d)
		}
	}
}

func TestCertNeedsRenewal(t *testing.T) {
	dir := t.TempDir()
	certPEM, keyPEM, _, err := SelfSigned([]string{"cardputer.tailnet.ts.net"}, 90)
	if err != nil {
		t.Fatal(err)
	}
	cp, kp := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	if err := WriteAtomic(cp, certPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(kp, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if certNeedsRenewal(cp, kp, "cardputer.tailnet.ts.net", 720*time.Hour, now) != false {
		t.Error("fresh 90-day cert should suffice for 30-day threshold")
	}
	if certNeedsRenewal(cp, kp, "cardputer.tailnet.ts.net", 95*24*time.Hour, now) != true {
		t.Error("cert with 90 days left should renew for a 95-day threshold")
	}
	if certNeedsRenewal(cp, kp, "other.tailnet.ts.net", time.Hour, now) != true {
		t.Error("wrong-domain cert should be renewed")
	}
	if certNeedsRenewal(cp, kp, "cardputer.tailnet.ts.net", time.Hour, now.Add(91*24*time.Hour)) != true {
		t.Error("expired cert should be renewed")
	}
	if certNeedsRenewal(filepath.Join(dir, "missing.crt"), kp, "x", time.Hour, now) != true {
		t.Error("missing cert should be renewed")
	}
}

func TestLoadTLSReloadingPicksUpNewCert(t *testing.T) {
	dir := t.TempDir()
	cp, kp := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	c1, k1, _, err := SelfSigned([]string{"cardputer.tailnet.ts.net"}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cp, c1, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kp, k1, 0o600); err != nil {
		t.Fatal(err)
	}
	tc, err := LoadTLSReloading(cp, kp)
	if err != nil {
		t.Fatal(err)
	}
	if tc.MinVersion != tls.VersionTLS12 || tc.GetCertificate == nil {
		t.Fatalf("tls config = %+v", tc)
	}
	got1, err := tc.GetCertificate(nil)
	if err != nil || got1 == nil || len(got1.Certificate) == 0 {
		t.Fatalf("first cert: %v", err)
	}
	// Replace the files with a different certificate; the callback must load
	// the new pair without rebuilding the tls.Config.
	c2, k2, _, err := SelfSigned([]string{"cardputer.tailnet.ts.net"}, 60)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	if err := os.WriteFile(kp, k2, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cp, c2, 0o644); err != nil {
		t.Fatal(err)
	}
	got2, err := tc.GetCertificate(nil)
	if err != nil || got2 == nil {
		t.Fatalf("reloaded cert: %v", err)
	}
	if string(got1.Certificate[0]) == string(got2.Certificate[0]) {
		t.Error("certificate was not reloaded after the files changed")
	}
	if _, err := LoadTLSReloading("", ""); err == nil {
		t.Error("empty paths accepted")
	}
}

func TestEnsureTailscaleCertValidation(t *testing.T) {
	if _, err := EnsureTailscaleCert(nil, "", "", "", time.Hour, false, time.Now()); err == nil {
		t.Error("empty paths accepted")
	}
}

func TestTLSDefaultJSONShape(t *testing.T) {
	data, err := json.Marshal(Default().TLS)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"enabled", "cert", "key", "tailscale", "tailscale_min_validity_hours"} {
		if _, ok := m[k]; !ok {
			t.Errorf("TLS JSON missing %q: %s", k, data)
		}
	}
}
