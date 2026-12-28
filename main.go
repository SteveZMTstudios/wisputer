// wisputer is a self-hosted web + terminal admin panel for Cardputer Zero and
// generic Linux (Ubuntu/Debian) servers. One binary provides the daemon
// (`serve`), the device/SSH terminal UI (`tui`) and setup helpers.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wisputer/internal/config"
	"wisputer/internal/gh0st"
	"wisputer/internal/i18n"
	"wisputer/internal/server"
	"wisputer/internal/tui"
)

var version = "dev"

const usage = `wisputer - Cardputer Zero / Linux web + terminal admin panel

Usage:
  wisputer serve [--config FILE]                 run the daemon (systemd)
  wisputer tui   [--socket PATH] [--lang zh|en] [--compact]
                                                 terminal UI (device or SSH)
  wisputer pair   [--socket PATH]                 create a one-time browser pairing code
  wisputer gen-cert [--host a,b] [--cert FILE] [--key FILE]
                                                 generate a self-signed TLS certificate
  wisputer cert  [--tailscale] [--domain NAME] [--cert FILE] [--key FILE] [--force]
                                                 fetch or renew the Tailscale HTTPS certificate
  wisputer web   [status|on|off] [--socket PATH]  show or switch the background web panel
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
	case "pair":
		return cmdPair(args[1:])
	case "gen-cert":
		return cmdGenCert(args[1:])
	case "cert":
		return cmdCert(args[1:])
	case "web":
		return cmdWeb(args[1:])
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
	return gh0st.DefaultPaths().ConfigFile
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
	deviceUser, err := gh0st.ResolveDeviceUser(cfg.Auth.DeviceUser)
	if err != nil {
		return fmt.Errorf("resolve device user: %w", err)
	}
	cfg.Auth.DeviceUser = deviceUser
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: levelFrom(cfg.Logging.Level)}))
	if err := gh0st.DropAmbientCaps(); err != nil {
		logger.Warn("drop ambient capabilities", "err", err)
	}
	srv, err := server.New(server.Options{
		Config: cfg, ConfigPath: *cfgPath, Paths: paths, Version: version, Logger: logger,
	})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Local socket first: the TUI can show and switch the web panel even when
	// the browser listener failed to start (for example without a Tailscale
	// certificate or when the port is busy).
	localDone := make(chan error, 1)
	go func() { localDone <- srv.ServeLocal(ctx) }()
	select {
	case err := <-localDone:
		srv.Close()
		if err != nil {
			return fmt.Errorf("local socket: %w", err)
		}
		return errors.New("local socket stopped unexpectedly")
	case <-time.After(150 * time.Millisecond):
	}
	localStopped := make(chan struct{})
	go func() {
		defer close(localStopped)
		if err := <-localDone; err != nil && ctx.Err() == nil {
			logger.Error("local socket stopped", "err", err)
		}
	}()

	// Start the browser listener according to the persisted web switch. A
	// start failure is reported in logs and WebStatus instead of stopping
	// the daemon.
	srv.StartWeb(ctx)
	st := srv.WebStatus()
	logger.Info("wisputer started", "version", version, "root_mode", gh0st.IsRoot(), "lan_only", cfg.LanOnly,
		"platform", platformName(paths), "web_enabled", st.Enabled, "web_running", st.Running,
		"web_scheme", st.Scheme, "web_listen", st.Listen, "socket", paths.SocketPath(), "web_error", st.Error)

	<-ctx.Done()
	srv.Close()
	select {
	case <-localStopped:
	case <-time.After(2 * time.Second):
	}
	return nil
}

func platformName(paths gh0st.Paths) string {
	switch paths.Platform() {
	case gh0st.PlatformGh0st:
		return "gh0st-os"
	case gh0st.PlatformStock:
		return "stock-cardputer-zero"
	default:
		return "linux"
	}
}

type webCLIStatus struct {
	Enabled bool   `json:"enabled"`
	Running bool   `json:"running"`
	Listen  string `json:"listen"`
	Scheme  string `json:"scheme"`
	Error   string `json:"error"`
}

func printWebCLIStatus(st webCLIStatus) {
	state := "stopped"
	if st.Running {
		state = "running"
	} else if st.Enabled && st.Error != "" {
		state = "failed"
	}
	fmt.Printf("web panel: %s\nenabled: %v\nlisten: %s://%s\n", state, st.Enabled, st.Scheme, st.Listen)
	if st.Error != "" {
		fmt.Printf("error: %s\n", st.Error)
	}
}

func readWebState(dir string) bool {
	return config.ReadWebState(filepath.Join(dir, "web.json"))
}

func writeWebState(dir string, enabled bool) error {
	return config.WriteWebState(filepath.Join(dir, "web.json"), enabled)
}

// cmdWeb shows or switches the browser-facing web panel over the local
// control socket. When the daemon is not running, it saves the switch state
// for the next start.
func cmdWeb(args []string) error {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	paths := gh0st.DefaultPaths()
	socket := fs.String("socket", paths.SocketPath(), "daemon control socket")
	action := "status"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action = strings.ToLower(args[0])
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if len(fs.Args()) > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Args()[0])
	}
	if action != "status" && action != "on" && action != "off" {
		return fmt.Errorf("unknown web action %q (use status, on or off)", action)
	}
	client := tui.NewClient(*socket)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	var st webCLIStatus
	if action == "status" {
		if err := client.Get(ctx, "/api/web", "", &st); err != nil {
			on := readWebState(paths.StateDir)
			state := "off"
			if on {
				state = "on"
			}
			fmt.Printf("web panel: daemon not reachable (%v)\nsaved switch state: %s (applies on next start)\n", err, state)
			return nil
		}
		printWebCLIStatus(st)
		return nil
	}
	want := action == "on"
	var out struct {
		Message string `json:"message"`
	}
	if err := client.Post(ctx, "/api/web/toggle", "", map[string]any{"enabled": want}, &out); err != nil {
		var ae *tui.APIError
		if errors.As(err, &ae) {
			return err
		}
		if werr := writeWebState(paths.StateDir, want); werr != nil {
			return fmt.Errorf("%v; saving switch state also failed: %v", err, werr)
		}
		state := "off"
		if want {
			state = "on"
		}
		fmt.Printf("daemon not reachable (%v); saved web panel switch: %s (applies on next start)\n", err, state)
		return nil
	}
	fmt.Println(out.Message)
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
	var model *tui.Model
	if *langFlag != "" {
		model = tui.NewModelFixedLang(client, lang, compact)
	} else {
		model = tui.NewModel(client, lang, compact)
	}
	model.SetLive(true)
	p := tea.NewProgram(model, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func cmdPair(args []string) error {
	fs := flag.NewFlagSet("pair", flag.ContinueOnError)
	paths := gh0st.DefaultPaths()
	socket := fs.String("socket", paths.SocketPath(), "daemon control socket")
	if err := fs.Parse(args); err != nil {
		return err
	}
	client := tui.NewClient(*socket)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out struct {
		Code      string `json:"code"`
		ExpiresIn int    `json:"expires_in"`
		LoginURL  string `json:"login_url"`
		Message   string `json:"message"`
	}
	if err := client.Post(ctx, "/api/pair/new", "", map[string]any{}, &out); err != nil {
		return fmt.Errorf("ask the daemon for a pairing code: %w", err)
	}
	mins := (out.ExpiresIn + 59) / 60
	fmt.Printf("Browser pairing code: %s\nValid for: %d min (one use)\nOpen: %s\n", out.Code, mins, out.LoginURL)
	return nil
}

func cmdGenCert(args []string) error {
	fs := flag.NewFlagSet("gen-cert", flag.ContinueOnError)
	hosts := fs.String("host", "", "comma-separated DNS names and IP addresses")
	certPath := fs.String("cert", config.DefaultTLSCert(), "certificate output path")
	keyPath := fs.String("key", config.DefaultTLSKey(), "private key output path")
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
		cp = config.DefaultTLSCert()
	}
	if kp == "" {
		kp = config.DefaultTLSKey()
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
	platformLabel := "Linux"
	switch paths.Platform() {
	case gh0st.PlatformGh0st:
		platformLabel = "Gh0st OS"
	case gh0st.PlatformStock:
		platformLabel = "stock Cardputer Zero (APPLaunch)"
	}
	fmt.Println("platform:", platformLabel)
	fmt.Println("root mode:", gh0st.IsRoot())
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Println("config: ERROR:", err)
		return err
	}
	fmt.Printf("config: ok (%s) listen=%s lan_only=%v tls=%v remember=%dd temp=%dh\n", *cfgPath, cfg.Listen, cfg.LanOnly, cfg.TLS.Enabled, cfg.Session.RememberDays, cfg.Session.TemporaryHours)
	if cfg.TLS.Enabled {
		fmt.Printf("tls: cert=%s key=%s tailscale=%v renew_before=%s\n", cfg.TLS.Cert, cfg.TLS.Key, cfg.TLS.Tailscale, cfg.TLS.MinValidity())
	}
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
	if out, err := exec.Command(paths.Gh0stBin, "--version").Output(); err == nil {
		fmt.Printf("gh0st:             %s\n", strings.TrimSpace(string(out)))
	}
	return nil
}
