// wisputer is a self-hosted web + terminal admin panel for Gh0st OS on the
// M5Stack Cardputer Zero. One binary provides the daemon (`serve`), the
// device/SSH terminal UI (`tui`) and setup helpers.
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"wisputer/internal/config"
	"wisputer/internal/gh0st"
	"wisputer/internal/i18n"
	"wisputer/internal/server"
	"wisputer/internal/tui"
)

var version = "dev"

const usage = `wisputer - Gh0st OS web + terminal admin panel

Usage:
  wisputer serve [--config FILE]                 run the daemon (systemd)
  wisputer tui   [--socket PATH] [--lang zh|en] [--compact]
                                                 terminal UI (device or SSH)
  wisputer passwd [--config FILE] [--stdin] [--clear]
                                                 set/clear the standalone admin password
  wisputer gen-cert [--host a,b] [--cert FILE] [--key FILE]
                                                 generate a self-signed TLS certificate
  wisputer cert  [--tailscale] [--domain NAME] [--cert FILE] [--key FILE] [--force]
                                                 fetch or renew the Tailscale HTTPS certificate
  wisputer doctor [--config FILE]                read-only deployment self-check
  wisputer version                               print version
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "wisputer:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	switch args[0] {
	case "serve":
		return cmdServe(args[1:])
	case "tui":
		return cmdTUI(args[1:])
	case "passwd":
		return cmdPasswd(args[1:])
	case "gen-cert":
		return cmdGenCert(args[1:])
	case "cert":
		return cmdCert(args[1:])
	case "doctor":
		return cmdDoctor(args[1:])
	case "version", "--version", "-v":
		fmt.Println("wisputer " + version)
		return nil
	case "help", "--help", "-h":
		fmt.Print(usage)
		return nil
	default:
		fmt.Print(usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func defaultConfigPath() string {
	if v := os.Getenv("WISPUTER_CONFIG"); v != "" {
		return v
	}
	return "/etc/wisputer/config.json"
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	cfgPath := fs.String("config", defaultConfigPath(), "configuration file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	paths := gh0st.DefaultPaths()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: levelFrom(cfg.Logging.Level)}))
	srv, err := server.New(server.Options{
		Config: cfg, ConfigPath: *cfgPath, Paths: paths, Version: version, Logger: logger,
	})
	if err != nil {
		return err
	}
	if cfg.Auth.DeviceUser == "" {
		cfg.Auth.DeviceUser = "steve"
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// With tls.tailscale enabled, obtain or renew the publicly trusted
	// Tailscale certificate for the device's MagicDNS name before binding.
	if cfg.TLS.Enabled && cfg.TLS.Tailscale {
		res, err := config.EnsureTailscaleCert(ctx, cfg.TLS.Cert, cfg.TLS.Key, "", cfg.TLS.MinValidity(), false, time.Now())
		if err != nil {
			srv.Close()
			stop()
			return fmt.Errorf("tailscale certificate: %w (set tls.tailscale=false and provide tls.cert/tls.key, or use listen 0.0.0.0:8080 with tls.enabled=false)", err)
		}
		if res.Changed {
			logger.Info("tailscale certificate ready", "domain", res.Domain, "not_after", res.NotAfter.Format(time.RFC3339))
		}
	}

	// Local Unix socket for the TUI. Failure is logged but does not stop the
	// web panel.
	localDone := make(chan error, 1)
	go func() { localDone <- srv.ServeLocal(ctx) }()

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		stop()
		return fmt.Errorf("listen %s: %w", cfg.Listen, err)
	}
	tlsEnabled := cfg.TLS.Enabled
	if tlsEnabled {
		tc, err := srv.TLSConfig()
		if err != nil {
			_ = ln.Close()
			stop()
			return fmt.Errorf("tls: %w", err)
		}
		ln = tls.NewListener(ln, tc)
	}
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()
	scheme := "http"
	if tlsEnabled {
		scheme = "https"
	}
	logger.Info("wisputer listening", "addr", cfg.Listen, "scheme", scheme, "version", version,
		"root_mode", gh0st.IsRoot(), "lan_only", cfg.LanOnly, "socket", paths.SocketPath())

	select {
	case <-ctx.Done():
	case err := <-errCh:
		if err != nil {
			logger.Error("http server", "err", err)
		}
		stop()
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutCtx)
	select {
	case err := <-localDone:
		if err != nil && ctx.Err() == nil {
			logger.Warn("local socket", "err", err)
		}
	case <-time.After(2 * time.Second):
	}
	srv.Close()
	return nil
}

func levelFrom(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}

func cmdTUI(args []string) error {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	paths := gh0st.DefaultPaths()
	socket := fs.String("socket", paths.SocketPath(), "daemon Unix control socket")
	langFlag := fs.String("lang", "", "interface language: zh, en (default: auto)")
	compactFlag := fs.Bool("compact", false, "force the 53-column gh0st-term layout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	lang := i18n.Normalize(*langFlag)
	if lang == "" {
		lang = tui.DetectLang()
	}
	compact := *compactFlag || tui.CompactFromEnv()
	client := tui.NewClient(*socket)
	model := tui.NewModel(client, lang, compact)
	p := tea.NewProgram(model, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func cmdPasswd(args []string) error {
	fs := flag.NewFlagSet("passwd", flag.ContinueOnError)
	cfgPath := fs.String("config", defaultConfigPath(), "configuration file")
	fromStdin := fs.Bool("stdin", false, "read the new password from the first stdin line")
	clear := fs.Bool("clear", false, "remove the standalone admin password")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	paths := gh0st.DefaultPaths()
	if *clear {
		cfg.Auth.AdminPasswordHash = ""
	} else {
		var pw []byte
		if *fromStdin {
			rd := bufio.NewReader(os.Stdin)
			line, err := rd.ReadString('\n')
			if err != nil && line == "" {
				return fmt.Errorf("read password from stdin: %w", err)
			}
			pw = []byte(strings.TrimRight(line, "\r\n"))
		} else {
			if !term.IsTerminal(int(os.Stdin.Fd())) {
				return errors.New("stdin is not a terminal; use --stdin")
			}
			fmt.Fprint(os.Stderr, "New admin password: ")
			a, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			if err != nil {
				return err
			}
			fmt.Fprint(os.Stderr, "Repeat new admin password: ")
			b, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			if err != nil {
				return err
			}
			if string(a) != string(b) {
				return errors.New("passwords do not match")
			}
			pw = a
		}
		if len(pw) < 8 {
			return errors.New("the admin password needs at least 8 characters")
		}
		hash, err := config.HashPassword(pw)
		for i := range pw {
			pw[i] = 0
		}
		if err != nil {
			return err
		}
		cfg.Auth.AdminPasswordHash = hash
	}
	if err := cfg.Save(*cfgPath); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	// The web UI keeps its own override at StateDir/admin.json; remove it so
	// this change takes effect.
	override := filepath.Join(paths.StateDir, "admin.json")
	if _, err := os.Stat(override); err == nil {
		if err := os.Remove(override); err != nil {
			return fmt.Errorf("remove web admin-password override %s: %w", override, err)
		}
	}
	if *clear {
		fmt.Println("standalone admin password cleared; restart wisputer.service if it is running")
	} else {
		fmt.Println("standalone admin password updated; restart wisputer.service if it is running")
	}
	return nil
}

func cmdGenCert(args []string) error {
	fs := flag.NewFlagSet("gen-cert", flag.ContinueOnError)
	hosts := fs.String("host", "", "comma-separated DNS names and IP addresses")
	certPath := fs.String("cert", "/etc/wisputer/tls.crt", "certificate output path")
	keyPath := fs.String("key", "/etc/wisputer/tls.key", "private key output path")
	days := fs.Int("days", 825, "validity in days")
	if err := fs.Parse(args); err != nil {
		return err
	}
	list := []string{}
	for _, h := range strings.Split(*hosts, ",") {
		h = strings.TrimSpace(h)
		if h != "" {
			list = append(list, h)
		}
	}
	host, _ := os.Hostname()
	if host != "" {
		list = append(list, host)
	}
	list = append(list, "localhost", "127.0.0.1", "::1")
	certPEM, keyPEM, fp, err := config.SelfSigned(list, *days)
	if err != nil {
		return err
	}
	if err := config.WriteAtomic(*certPath, certPEM, 0o644); err != nil {
		return err
	}
	if err := config.WriteAtomic(*keyPath, keyPEM, 0o600); err != nil {
		return err
	}
	fmt.Printf("certificate: %s\nkey:         %s\nSHA-256:     %s\n\nEnable in the config file:\n  \"tls\": {\"enabled\": true, \"cert\": %q, \"key\": %q}\n", *certPath, *keyPath, fp, *certPath, *keyPath)
	return nil
}

func cmdCert(args []string) error {
	fs := flag.NewFlagSet("cert", flag.ContinueOnError)
	cfgPath := fs.String("config", defaultConfigPath(), "configuration file (for default cert/key paths)")
	domain := fs.String("domain", "", "Tailscale MagicDNS name (default: from tailscale status)")
	certPath := fs.String("cert", "", "certificate output (default: tls.cert from config)")
	keyPath := fs.String("key", "", "private key output (default: tls.key from config)")
	minHours := fs.Int("min-validity-hours", 0, "renew when fewer hours remain (0 = config/default 720)")
	force := fs.Bool("force", false, "fetch a new certificate even if the current one is still valid")
	quiet := fs.Bool("quiet", false, "print only errors")
	tailscale := fs.Bool("tailscale", true, "use tailscale cert (the only supported source)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*tailscale {
		return errors.New("cert supports only --tailscale; use gen-cert for a self-signed certificate")
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	cp, kp := *certPath, *keyPath
	if cp == "" {
		cp = cfg.TLS.Cert
	}
	if kp == "" {
		kp = cfg.TLS.Key
	}
	if cp == "" {
		cp = config.DefaultTLSCert
	}
	if kp == "" {
		kp = config.DefaultTLSKey
	}
	minValidity := cfg.TLS.MinValidity()
	if *minHours > 0 {
		minValidity = time.Duration(*minHours) * time.Hour
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	res, err := config.EnsureTailscaleCert(ctx, cp, kp, strings.TrimSpace(*domain), minValidity, *force, time.Now())
	if err != nil {
		return err
	}
	if !*quiet {
		state := "up to date"
		if res.Changed {
			state = "updated"
		}
		fmt.Printf("Tailscale certificate %s: %s\nvalid until: %s\nSHA-256: %s\ncert: %s\nkey:  %s\n",
			state, res.Domain, res.NotAfter.Format(time.RFC3339), res.Fingerprint, cp, kp)
	}
	return nil
}

func cmdDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	cfgPath := fs.String("config", defaultConfigPath(), "configuration file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	paths := gh0st.DefaultPaths()
	fmt.Println("wisputer", version)
	platformName := "stock Cardputer Zero (APPLaunch)"
	if paths.IsGh0stOS() {
		platformName = "Gh0st OS"
	}
	fmt.Println("platform:", platformName)
	fmt.Println("root mode:", gh0st.IsRoot())
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Println("config: ERROR:", err)
		return err
	}
	fmt.Printf("config: ok (%s) listen=%s lan_only=%v tls=%v idle=%dm abs=%dh\n", *cfgPath, cfg.Listen, cfg.LanOnly, cfg.TLS.Enabled, cfg.Session.IdleMinutes, cfg.Session.AbsoluteHours)
	if cfg.TLS.Enabled {
		fmt.Printf("tls: cert=%s key=%s tailscale=%v renew_before=%s\n", cfg.TLS.Cert, cfg.TLS.Key, cfg.TLS.Tailscale, cfg.TLS.MinValidity())
	}
	fmt.Printf("device user: %s uid=%d allow_device_password=%v admin_hash=%v\n", cfg.Auth.DeviceUser, gh0st.DeviceUID(cfg.Auth.DeviceUser), cfg.Auth.AllowDevicePassword, cfg.Auth.AdminPasswordHash != "")
	check := func(label, path string) {
		st := "missing"
		if fi, err := os.Stat(path); err == nil {
			if fi.IsDir() {
				st = "dir"
			} else {
				st = fmt.Sprintf("file mode %o", fi.Mode().Perm())
			}
		}
		fmt.Printf("%-18s %s (%s)\n", label+":", path, st)
	}
	check("gh0st-helper", paths.Helper)
	check("pkexec", paths.Pkexec)
	check("sudo", paths.Sudo)
	check("unix_chkpwd", paths.Chkpwd)
	check("gh0st binary", paths.Gh0stBin)
	check("state dir", paths.StateDir)
	check("runtime dir", paths.RuntimeDir)
	check("settings.json", paths.Settings)
	check("config.json", paths.Config)
	check("pinned", paths.Pins)
	check("unsandboxed", paths.Unsandboxed)
	check("store catalog", filepath.Join(paths.StoreDir, "catalog"))
	ctl := gh0st.ShellCtlSocket()
	if _, err := os.Stat(ctl); err == nil {
		fmt.Printf("shell ctl:         %s (available)\n", ctl)
	} else {
		fmt.Printf("shell ctl:         %s (not installed: app open/stop read-only)\n", ctl)
	}
	if out, err := exec.Command(paths.Gh0stBin, "--version").Output(); err == nil {
		fmt.Printf("gh0st:             %s\n", strings.TrimSpace(string(out)))
	}
	return nil
}
