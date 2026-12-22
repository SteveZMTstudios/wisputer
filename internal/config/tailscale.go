package config

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// TailscaleCertResult reports what EnsureTailscaleCert did.
type TailscaleCertResult struct {
	Domain      string
	NotAfter    time.Time
	Fingerprint string
	Changed     bool
}

type tailscaleStatus struct {
	BackendState string   `json:"BackendState"`
	CertDomains  []string `json:"CertDomains"`
	Self         struct {
		DNSName string `json:"DNSName"`
	} `json:"Self"`
}

// ParseTailscaleStatus extracts the MagicDNS name for certificate issuance
// from `tailscale status --json` output.
func ParseTailscaleStatus(data []byte) (string, error) {
	var st tailscaleStatus
	if err := json.Unmarshal(data, &st); err != nil {
		return "", fmt.Errorf("parse tailscale status: %w", err)
	}
	if st.BackendState != "Running" {
		return "", fmt.Errorf("tailscale is not connected (state %q)", st.BackendState)
	}
	domain := strings.TrimSuffix(strings.TrimSpace(st.Self.DNSName), ".")
	if domain == "" && len(st.CertDomains) > 0 {
		domain = strings.TrimSuffix(strings.TrimSpace(st.CertDomains[0]), ".")
	}
	if domain == "" || strings.ContainsAny(domain, " \t\r\n/") || !strings.Contains(domain, ".") {
		return "", errors.New("tailscale has no MagicDNS name or HTTPS certificate domain")
	}
	return domain, nil
}

func tailscaleBinary() string {
	if p := os.Getenv("WISPUTER_TAILSCALE"); p != "" {
		return p
	}
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	return "/usr/bin/tailscale"
}

func certNeedsRenewal(certPath, keyPath, domain string, minValidity time.Duration, now time.Time) bool {
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil || len(cert.Certificate) == 0 {
		return true
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return true
	}
	if domain != "" {
		if err := leaf.VerifyHostname(domain); err != nil {
			return true
		}
	}
	if now.Add(minValidity).After(leaf.NotAfter) {
		return true
	}
	// Not yet valid (clock skew beyond the 5-minute allowance).
	return now.Add(5 * time.Minute).Before(leaf.NotBefore)
}

func cleanedOutput(b []byte) string {
	s := strings.TrimSpace(string(b))
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	r := []rune(s)
	if len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}

// EnsureTailscaleCert makes sure certPath/keyPath hold a valid certificate for
// the device's Tailscale MagicDNS name, obtaining or renewing it with
// `tailscale cert` when needed. Tailscale issues publicly trusted Let's
// Encrypt certificates; tailscaled handles renewal before expiry.
func EnsureTailscaleCert(ctx context.Context, certPath, keyPath, domain string, minValidity time.Duration, force bool, now time.Time) (TailscaleCertResult, error) {
	if certPath == "" || keyPath == "" {
		return TailscaleCertResult{}, errors.New("certificate and key paths are required")
	}
	if minValidity <= 0 {
		minValidity = 720 * time.Hour
	}
	ts := tailscaleBinary()
	if err := os.MkdirAll(filepath.Dir(certPath), 0o700); err != nil {
		return TailscaleCertResult{}, fmt.Errorf("create certificate directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		return TailscaleCertResult{}, fmt.Errorf("create key directory: %w", err)
	}

	if domain == "" {
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		out, err := exec.CommandContext(sctx, ts, "status", "--json").Output()
		cancel()
		if err != nil {
			msg := cleanedOutput(out)
			if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
				msg = cleanedOutput(ee.Stderr)
			}
			if msg == "" {
				msg = err.Error()
			}
			return TailscaleCertResult{}, fmt.Errorf("tailscale status: %s", msg)
		}
		domain, err = ParseTailscaleStatus(out)
		if err != nil {
			return TailscaleCertResult{}, err
		}
	}
	if !force && !certNeedsRenewal(certPath, keyPath, domain, minValidity, now) {
		res := TailscaleCertResult{Domain: domain, Changed: false}
		if fp, err := CertFingerprint(certPath); err == nil {
			res.Fingerprint = fp
		}
		if _, leaf, err := readCertLeaf(certPath); err == nil {
			res.NotAfter = leaf.NotAfter
		}
		return res, nil
	}

	dir := filepath.Dir(certPath)
	tmpCert, err := os.CreateTemp(dir, ".tls.crt.*.tmp")
	if err != nil {
		return TailscaleCertResult{}, err
	}
	tmpCertName := tmpCert.Name()
	tmpCert.Close()
	os.Remove(tmpCertName)
	defer os.Remove(tmpCertName)
	tmpKeyName := tmpCertName + ".key"
	defer os.Remove(tmpKeyName)

	args := []string{"cert", "--cert-file", tmpCertName, "--key-file", tmpKeyName}
	if minValidity > 0 {
		args = append(args, "--min-validity", minValidity.String())
	}
	args = append(args, domain)
	fctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	out, err := exec.CommandContext(fctx, ts, args...).CombinedOutput()
	cancel()
	if err != nil {
		return TailscaleCertResult{}, fmt.Errorf("tailscale cert %s: %s", domain, cleanedOutput(out))
	}
	certPEM, err := os.ReadFile(tmpCertName)
	if err != nil {
		return TailscaleCertResult{}, fmt.Errorf("read issued certificate: %w", err)
	}
	keyPEM, err := os.ReadFile(tmpKeyName)
	if err != nil {
		return TailscaleCertResult{}, fmt.Errorf("read issued key: %w", err)
	}
	// Validate the pair and read metadata before installing it.
	kp, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil || len(kp.Certificate) == 0 {
		return TailscaleCertResult{}, fmt.Errorf("tailscale returned an invalid certificate pair: %v", err)
	}
	leaf, err := x509.ParseCertificate(kp.Certificate[0])
	if err != nil {
		return TailscaleCertResult{}, fmt.Errorf("parse issued certificate: %w", err)
	}
	now2 := now
	if now2.IsZero() {
		now2 = time.Now()
	}
	if !now2.Add(minValidity).Before(leaf.NotAfter) || now2.Add(5*time.Minute).Before(leaf.NotBefore) {
		return TailscaleCertResult{}, fmt.Errorf("issued certificate is not valid for %s (not before %s, not after %s)", domain, leaf.NotBefore.Format(time.RFC3339), leaf.NotAfter.Format(time.RFC3339))
	}
	if err := leaf.VerifyHostname(domain); err != nil {
		return TailscaleCertResult{}, fmt.Errorf("issued certificate is for %s: %w", strings.Join(leaf.DNSNames, ","), err)
	}
	// Private key first (0600), then certificate (0644). WriteAtomic keeps an
	// existing owner when running as root and replaces symlinks.
	if err := WriteAtomic(keyPath, keyPEM, 0o600); err != nil {
		return TailscaleCertResult{}, fmt.Errorf("install key: %w", err)
	}
	if err := WriteAtomic(certPath, certPEM, 0o644); err != nil {
		return TailscaleCertResult{}, fmt.Errorf("install certificate: %w", err)
	}
	if err := os.Chmod(keyPath, 0o600); err != nil {
		return TailscaleCertResult{}, err
	}
	res := TailscaleCertResult{Domain: domain, NotAfter: leaf.NotAfter, Changed: true}
	if fp, err := CertFingerprint(certPath); err == nil {
		res.Fingerprint = fp
	}
	return res, nil
}

func readCertLeaf(certPath string) ([]byte, *x509.Certificate, error) {
	data, err := os.ReadFile(certPath)
	if err != nil {
		return nil, nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, nil, errors.New("no PEM certificate found")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, nil, err
	}
	return data, leaf, nil
}

// CertSummary describes a PEM certificate for status pages.
type CertSummary struct {
	Fingerprint string
	NotAfter    time.Time
	DNSNames    []string
	Subject     string
}

// CertDetails reads certPath and returns its fingerprint, expiry and names.
func CertDetails(certPath string) (CertSummary, error) {
	_, leaf, err := readCertLeaf(certPath)
	if err != nil {
		return CertSummary{}, err
	}
	sum := sha256.Sum256(leaf.Raw)
	return CertSummary{
		Fingerprint: hex.EncodeToString(sum[:]),
		NotAfter:    leaf.NotAfter,
		DNSNames:    append([]string(nil), leaf.DNSNames...),
		Subject:     leaf.Subject.CommonName,
	}, nil
}
