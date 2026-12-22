// Package config holds wisputer's daemon configuration, password hashing and
// self-signed certificate helpers. Nothing here imports unix-only packages so
// it can be unit tested on any desktop.
package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

// DefaultAllowedCIDRs lets loopback, private LAN ranges, link-local, Tailscale
// (CGNAT 100.64.0.0/10) and IPv6 ULA/link-local clients reach the panel.
var DefaultAllowedCIDRs = []string{
	"127.0.0.0/8", "::1/128",
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16",
	"100.64.0.0/10",
	"fc00::/7", "fe80::/10",
}

type TLSConfig struct {
	Enabled bool   `json:"enabled"`
	Cert    string `json:"cert"`
	Key     string `json:"key"`
	// Tailscale obtains a publicly trusted certificate for the device's
	// Tailscale MagicDNS name via `tailscale cert` and renews it when fewer
	// than TailscaleMinValidityHours remain.
	Tailscale                 bool `json:"tailscale"`
	TailscaleMinValidityHours int  `json:"tailscale_min_validity_hours"`
}

// DefaultStateDir is the per-user state directory ($HOME/.local/state/wisputer).
func DefaultStateDir() string {
	if v := os.Getenv("WISPUTER_STATE_DIR"); v != "" {
		return v
	}
	home := ""
	if uid := os.Getuid(); uid >= 0 {
		if u, err := user.LookupId(strconv.Itoa(uid)); err == nil && u.HomeDir != "" {
			home = u.HomeDir
		}
	}
	if home == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home == "" {
		home = "."
	}
	return filepath.Join(home, ".local", "state", "wisputer")
}

// DefaultTLSCert and DefaultTLSKey are where the TLS certificate lives inside
// the user's state directory.
func DefaultTLSCert() string { return filepath.Join(DefaultStateDir(), "tls", "tls.crt") }
func DefaultTLSKey() string  { return filepath.Join(DefaultStateDir(), "tls", "tls.key") }

// MinValidity returns how long a certificate must remain valid before it is
// renewed.
func (t TLSConfig) MinValidity() time.Duration {
	h := t.TailscaleMinValidityHours
	if h <= 0 {
		h = 720
	}
	return time.Duration(h) * time.Hour
}

type AuthConfig struct {
	DeviceUser          string `json:"device_user"`
	AllowDevicePassword bool   `json:"allow_device_password"`
	AdminPasswordHash   string `json:"admin_password_hash"`
}

type SessionConfig struct {
	IdleMinutes   int `json:"idle_minutes"`
	AbsoluteHours int `json:"absolute_hours"`
}

type LimitsConfig struct {
	MaxUploadMB         int `json:"max_upload_mb"`
	MaxTerminalSessions int `json:"max_terminal_sessions"`
	LoginFailures       int `json:"login_failures"`
	LoginBackoffSeconds int `json:"login_backoff_seconds"`
	LoginBackoffMax     int `json:"login_backoff_max_seconds"`
	MaxBodyKB           int `json:"max_body_kb"`
}

type LoggingConfig struct {
	Level string `json:"level"`
}

type Config struct {
	Listen       string        `json:"listen"`
	LanOnly      bool          `json:"lan_only"`
	AllowedCIDRs []string      `json:"allowed_cidrs"`
	TLS          TLSConfig     `json:"tls"`
	Auth         AuthConfig    `json:"auth"`
	Session      SessionConfig `json:"session"`
	Limits       LimitsConfig  `json:"limits"`
	Logging      LoggingConfig `json:"logging"`
}

// Default returns the documented defaults.
func Default() *Config {
	return &Config{
		Listen:       "0.0.0.0:443",
		LanOnly:      true,
		AllowedCIDRs: append([]string(nil), DefaultAllowedCIDRs...),
		TLS: TLSConfig{
			Enabled:                   true,
			Cert:                      DefaultTLSCert(),
			Key:                       DefaultTLSKey(),
			Tailscale:                 true,
			TailscaleMinValidityHours: 720,
		},
		Auth: AuthConfig{
			DeviceUser:          "steve",
			AllowDevicePassword: true,
		},
		Session: SessionConfig{IdleMinutes: 30, AbsoluteHours: 12},
		Limits: LimitsConfig{
			MaxUploadMB:         256,
			MaxTerminalSessions: 4,
			LoginFailures:       3,
			LoginBackoffSeconds: 5,
			LoginBackoffMax:     300,
			MaxBodyKB:           64,
		},
		Logging: LoggingConfig{Level: "info"},
	}
}

// Load reads path, filling defaults for omitted fields. A missing file yields
// defaults and no error.
func Load(path string) (*Config, error) {
	c := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	if err := json.Unmarshal(data, c); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// Validate checks semantic constraints before the daemon starts.
func (c *Config) Validate() error {
	if strings.TrimSpace(c.Listen) == "" {
		return errors.New("listen address is empty")
	}
	if c.Auth.DeviceUser == "" || strings.ContainsAny(c.Auth.DeviceUser, ":/ \t\n") {
		return errors.New("auth.device_user is invalid")
	}
	if c.Session.IdleMinutes <= 0 || c.Session.AbsoluteHours <= 0 {
		return errors.New("session timeouts must be positive")
	}
	if c.Limits.MaxUploadMB <= 0 || c.Limits.MaxTerminalSessions <= 0 {
		return errors.New("limits must be positive")
	}
	if c.Limits.LoginFailures <= 0 {
		c.Limits.LoginFailures = 3
	}
	if c.Limits.LoginBackoffSeconds <= 0 {
		c.Limits.LoginBackoffSeconds = 5
	}
	if c.Limits.LoginBackoffMax <= 0 {
		c.Limits.LoginBackoffMax = 300
	}
	if c.Limits.MaxBodyKB <= 0 {
		c.Limits.MaxBodyKB = 64
	}
	if _, err := ParseCIDRs(c.AllowedCIDRs); err != nil {
		return err
	}
	if c.TLS.Enabled {
		if c.TLS.Tailscale && c.TLS.TailscaleMinValidityHours <= 0 {
			c.TLS.TailscaleMinValidityHours = 720
		}
		if c.TLS.Cert == "" || c.TLS.Key == "" {
			return errors.New("tls.enabled requires tls.cert and tls.key")
		}
	}
	return nil
}

// Save writes c atomically with mode 0640 and preserves an existing mode.
func (c *Config) Save(path string) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return WriteAtomic(path, data, 0o640)
}

// WriteAtomic writes data through a temp file in the same directory, fsyncs
// it and renames it over path. Existing file permissions are kept; new files
// get mode. Symlinks are replaced, never followed.
func WriteAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	if st, err := os.Lstat(path); err == nil && st.Mode().IsRegular() {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// When running as root (optional root deployment), keep user files owned
	// by the device user instead of turning them root-owned.
	adoptOwner(name, path)
	return os.Rename(name, path)
}

// ParseCIDRs parses and compiles a list of CIDR prefixes.
func ParseCIDRs(list []string) ([]*net.IPNet, error) {
	out := make([]*net.IPNet, 0, len(list))
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !strings.Contains(s, "/") {
			ip := net.ParseIP(s)
			if ip == nil {
				return nil, fmt.Errorf("invalid allowed_cidrs entry %q", s)
			}
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			s = fmt.Sprintf("%s/%d", ip.String(), bits)
		}
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			return nil, fmt.Errorf("invalid allowed_cidrs entry %q", s)
		}
		out = append(out, n)
	}
	return out, nil
}

// IPAllowed reports whether ip is covered by the compiled whitelist.
func IPAllowed(ip net.IP, nets []*net.IPNet) bool {
	if ip == nil {
		return false
	}
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// --- password hashing (Argon2id) -------------------------------------------

const (
	argonTime    uint32 = 3
	argonMemory  uint32 = 32 * 1024
	argonThreads uint8  = 2
	argonKeyLen  uint32 = 32
)

// HashPassword encodes pw as an Argon2id PHC string with a random salt.
func HashPassword(pw []byte) (string, error) {
	if len(pw) == 0 {
		return "", errors.New("password is empty")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey(pw, salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword checks pw against an encoded Argon2id hash in constant time.
func VerifyPassword(encoded string, pw []byte) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var memory, iterations uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &threads); err != nil {
		return false
	}
	if memory == 0 || memory > 1024*1024 || iterations == 0 || iterations > 50 || threads == 0 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 || len(want) > 64 {
		return false
	}
	got := argon2.IDKey(pw, salt, iterations, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// --- self-signed TLS certificate -------------------------------------------

// SelfSigned creates a self-signed ECDSA P-256 certificate for the given DNS
// names and IP addresses. It returns PEM certificate and key bytes and the
// lowercase hex SHA-256 fingerprint of the DER certificate.
func SelfSigned(hosts []string, validDays int) (certPEM, keyPEM []byte, fingerprint string, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, "", err
	}
	now := time.Now()
	if validDays <= 0 {
		validDays = 825
	}
	tpl := x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "wisputer"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(0, 0, validDays),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	if len(hosts) == 0 {
		hosts = []string{"localhost"}
	}
	for _, h := range hosts {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		if ip := net.ParseIP(h); ip != nil {
			tpl.IPAddresses = append(tpl.IPAddresses, ip)
		} else {
			tpl.DNSNames = append(tpl.DNSNames, h)
		}
	}
	if len(tpl.DNSNames) == 0 && len(tpl.IPAddresses) == 0 {
		tpl.DNSNames = []string{"localhost"}
		tpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
	}
	der, err := x509.CreateCertificate(rand.Reader, &tpl, &tpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, "", err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, "", err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	sum := sha256.Sum256(der)
	return certPEM, keyPEM, hex.EncodeToString(sum[:]), nil
}

// CertFingerprint returns the SHA-256 fingerprint of a PEM certificate file.
func CertFingerprint(certPath string) (string, error) {
	block, _ := pem.Decode(mustRead(certPath))
	if block == nil {
		return "", errors.New("no PEM certificate found")
	}
	sum := sha256.Sum256(block.Bytes)
	return hex.EncodeToString(sum[:]), nil
}

func mustRead(path string) []byte {
	b, _ := os.ReadFile(path)
	return b
}

// LoadTLS loads cert and key after validating they form a key pair.
func LoadTLS(c TLSConfig) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(c.Cert, c.Key)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"h2", "http/1.1"},
	}, nil
}
