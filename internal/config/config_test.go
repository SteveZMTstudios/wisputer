package config

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestDefaultsAndValidation(t *testing.T) {
	c := Default()
	if err := c.Validate(); err != nil {
		t.Fatalf("default invalid: %v", err)
	}
	if c.Listen != "0.0.0.0:443" || !c.LanOnly || c.Limits.LoginFailures != 3 ||
		c.Session.RememberDays != DefaultRememberDays || c.Session.TemporaryHours != DefaultTemporaryHours {
		t.Errorf("unexpected defaults: %+v", c)
	}
	// Remember-me stays within 30-90 days and temporary sessions default to 3h.
	clamped := Default()
	clamped.Session.RememberDays = 1
	clamped.Session.TemporaryHours = 0
	if err := clamped.Validate(); err != nil {
		t.Fatal(err)
	}
	if clamped.Session.RememberDays != MinRememberDays || clamped.Session.TemporaryHours != DefaultTemporaryHours {
		t.Errorf("clamped session config = %+v", clamped.Session)
	}
	clamped = Default()
	clamped.Session.RememberDays = 365
	clamped.Session.TemporaryHours = 100000
	if err := clamped.Validate(); err != nil {
		t.Fatal(err)
	}
	if clamped.Session.RememberDays != MaxRememberDays {
		t.Errorf("remember days = %d, want %d", clamped.Session.RememberDays, MaxRememberDays)
	}
	if clamped.Session.TemporaryHours > clamped.Session.RememberDays*24 {
		t.Errorf("temporary hours = %d, exceeds persistent window", clamped.Session.TemporaryHours)
	}
	if !c.TLS.Enabled || !c.TLS.Tailscale || c.TLS.Cert != DefaultTLSCert() || c.TLS.Key != DefaultTLSKey() || c.TLS.MinValidity() != 720*time.Hour {
		t.Errorf("unexpected TLS defaults: %+v", c.TLS)
	}
	bad := *c
	bad.AllowedCIDRs = []string{"not-a-cidr"}
	if err := bad.Validate(); err == nil {
		t.Error("bad CIDR accepted")
	}
	bad = *c
	bad.TLS = TLSConfig{Enabled: true}
	if err := bad.Validate(); err == nil {
		t.Error("tls enabled without cert accepted")
	}
	bad = *c
	bad.Auth.DeviceUser = "bad user"
	if err := bad.Validate(); err == nil {
		t.Error("invalid device user accepted")
	}
}

func TestLoadMissingAndPartial(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(filepath.Join(dir, "missing.json"))
	if err != nil || c.Listen != "0.0.0.0:443" {
		t.Fatalf("missing config: %+v %v", c, err)
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"listen":"127.0.0.1:9000","auth":{"device_user":"alice"}}`), 0o640); err != nil {
		t.Fatal(err)
	}
	c, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:9000" || c.Auth.DeviceUser != "alice" || !c.LanOnly || c.Auth.AllowDevicePassword != true {
		t.Errorf("partial merge wrong: %+v", c)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Error("broken config accepted")
	}
}

func TestSaveAndWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "config.json")
	c := Default()
	c.Listen = "127.0.0.1:1234"
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o640 {
			t.Errorf("mode = %o, want 640", fi.Mode().Perm())
		}
	}
	c2, err := Load(path)
	if err != nil || c2.Listen != "127.0.0.1:1234" {
		t.Fatalf("reload: %+v %v", c2, err)
	}
	// A symlink at the destination is replaced, never followed.
	outside := filepath.Join(dir, "outside.txt")
	_ = os.WriteFile(outside, []byte("orig"), 0o644)
	link := filepath.Join(dir, "link.txt")
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, link); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}
		if err := WriteAtomic(link, []byte("new"), 0o600); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(outside); string(b) != "orig" {
			t.Errorf("WriteAtomic followed symlink")
		}
		if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink != 0 {
			t.Errorf("symlink not replaced")
		}
	}
	// Existing mode is preserved.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := WriteAtomic(path, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
			t.Errorf("existing mode not preserved: %o", fi.Mode().Perm())
		}
	}
}

func TestSelfSignedCertificate(t *testing.T) {
	certPEM, keyPEM, fp, err := SelfSigned([]string{"cardputer.lan", "192.168.1.148", "::1"}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(fp) != 64 {
		t.Errorf("fingerprint = %q", fp)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("no cert PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if cert.Subject.CommonName != "wisputer" {
		t.Errorf("CN = %q", cert.Subject.CommonName)
	}
	foundDNS, foundIP := false, false
	for _, n := range cert.DNSNames {
		if n == "cardputer.lan" {
			foundDNS = true
		}
	}
	for _, ip := range cert.IPAddresses {
		if ip.Equal(net.ParseIP("192.168.1.148")) {
			foundIP = true
		}
	}
	if !foundDNS || !foundIP {
		t.Errorf("SANs missing: dns=%v ips=%v", cert.DNSNames, cert.IPAddresses)
	}
	dir := t.TempDir()
	cp, kp := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	if err := os.WriteFile(cp, certPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kp, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	tc, err := LoadTLS(TLSConfig{Enabled: true, Cert: cp, Key: kp})
	if err != nil {
		t.Fatalf("LoadTLS: %v", err)
	}
	if len(tc.Certificates) != 1 || tc.MinVersion != tls.VersionTLS12 {
		t.Errorf("tls config wrong: %+v", tc)
	}
	if gotFP, err := CertFingerprint(cp); err != nil || gotFP != fp {
		t.Errorf("fingerprint mismatch: %q vs %q (%v)", gotFP, fp, err)
	}
	if tlsCfg, err := LoadTLS(TLSConfig{}); err == nil && tlsCfg != nil {
		t.Errorf("expected error for empty cert path")
	}
}

func TestCIDRWhitelist(t *testing.T) {
	nets, err := ParseCIDRs(DefaultAllowedCIDRs)
	if err != nil {
		t.Fatal(err)
	}
	allowed := []string{"127.0.0.1", "192.168.1.50", "10.0.0.5", "172.16.5.5", "100.78.129.114", "169.254.1.2", "::1", "fd7a:115c:a1e0::1", "fe80::1"}
	for _, s := range allowed {
		if !IPAllowed(net.ParseIP(s), nets) {
			t.Errorf("%s should be allowed", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111", "100.128.0.1", ""} {
		if IPAllowed(net.ParseIP(s), nets) {
			t.Errorf("%s should be refused", s)
		}
	}
	if IPAllowed(nil, nets) {
		t.Error("nil ip allowed")
	}
	if _, err := ParseCIDRs([]string{"10.0.0.1"}); err != nil {
		t.Errorf("bare IP should be accepted: %v", err)
	}
}
