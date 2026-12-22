// Package tui is wisputer's terminal client. It talks only to the local
// daemon over the Unix control socket and follows the interaction conventions
// of the CardputerZero Peers terminal app: a title row, a list/detail body,
// an action bar over keys 4-8 on gh0st-term, 4=back, 5-7=actions, 8=menu,
// F/X or arrows to move, Enter to open, / to filter, ? for help.
package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"wisputer/internal/gh0st"
	"wisputer/internal/system"
)

// Client is a tiny JSON client over the daemon's Unix socket.
type Client struct {
	hc *http.Client
}

// NewClient connects to the local control socket at socketPath.
func NewClient(socketPath string) *Client {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 3 * time.Second}
			return d.DialContext(ctx, "unix", socketPath)
		},
		DisableKeepAlives: true,
	}
	return &Client{hc: &http.Client{Transport: tr, Timeout: 15 * time.Second}}
}

// APIError is an error reply from the daemon.
type APIError struct {
	Status    int
	Code      string
	Message   string
	RetryIn   int
	LockedFor int
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Code != "" {
		return e.Code
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

type envelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RetryIn   int    `json:"retry_in"`
		LockedFor int    `json:"locked_for"`
	} `json:"error"`
}

func (c *Client) do(ctx context.Context, method, path, lang string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://wisputer.local"+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if lang != "" {
		req.Header.Set("Accept-Language", lang)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("daemon reply (%d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode >= 400 || !env.OK {
		ae := &APIError{Status: resp.StatusCode}
		if env.Error != nil {
			ae.Code, ae.Message, ae.RetryIn, ae.LockedFor = env.Error.Code, env.Error.Message, env.Error.RetryIn, env.Error.LockedFor
		}
		return ae
	}
	if out != nil && len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return err
		}
	}
	return nil
}

// Get fetches path and decodes data into out.
func (c *Client) Get(ctx context.Context, path, lang string, out any) error {
	return c.do(ctx, http.MethodGet, path, lang, nil, out)
}

// Post sends body as JSON and decodes the reply.
func (c *Client) Post(ctx context.Context, path, lang string, body, out any) error {
	return c.do(ctx, http.MethodPost, path, lang, body, out)
}

// --- payloads (mirror the daemon's JSON API) ---------------------------------

type apiWebStatus struct {
	Enabled bool   `json:"enabled"`
	Running bool   `json:"running"`
	Listen  string `json:"listen"`
	Scheme  string `json:"scheme"`
	TLS     bool   `json:"tls"`
	Error   string `json:"error,omitempty"`
}

type apiCertStatus struct {
	Fingerprint string   `json:"fingerprint"`
	NotAfter    int64    `json:"not_after"`
	DNSNames    []string `json:"dns_names"`
	Subject     string   `json:"subject"`
	Error       string   `json:"error"`
}

type apiSystem struct {
	Hostname     string            `json:"hostname"`
	Version      string            `json:"version"`
	RootMode     bool              `json:"root_mode"`
	Gh0stOS      bool              `json:"gh0st_os"`
	DeviceUser   string            `json:"device_user"`
	Web          apiWebStatus      `json:"web"`
	AdminEnabled bool              `json:"admin_enabled"`
	AdminSource  string            `json:"admin_source"`
	Sessions     int               `json:"sessions"`
	TLSTailscale bool              `json:"tls_tailscale"`
	TLSCert      *apiCertStatus    `json:"tls_cert"`
	Overview     system.Overview   `json:"overview"`
	Update       gh0st.UpdateState `json:"update"`
	UpdateText   string            `json:"update_text"`
	UpdateTone   string            `json:"update_tone"`
	Progress     *gh0st.Progress   `json:"progress"`
	CtlAvailable bool              `json:"ctl_available"`
	CtlPath      string            `json:"ctl_path"`
	Listen       string            `json:"listen"`
	TLS          bool              `json:"tls"`
	Lang         string            `json:"lang"`
}

type apiApps struct {
	Snapshot     gh0st.Snapshot `json:"snapshot"`
	CtlAvailable bool           `json:"ctl_available"`
	CtlPath      string         `json:"ctl_path"`
	Gh0stOS      bool           `json:"gh0st_os"`
}

type apiStore struct {
	View        gh0st.StoreView `json:"view"`
	Snapshot    gh0st.Snapshot  `json:"snapshot"`
	Mirror      string          `json:"mirror"`
	OutcomeText string          `json:"outcome_text"`
	Gh0stOS     bool            `json:"gh0st_os"`
}

type apiPackage struct {
	Name          string `json:"name"`
	Version       string `json:"version"`
	Summary       string `json:"summary"`
	Protected     bool   `json:"protected"`
	Reason        string `json:"reason"`
	Removable     bool   `json:"removable"`
	InstalledSize int64  `json:"installed_size_kb"`
}

type apiJob struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	Title    string     `json:"title"`
	State    string     `json:"state"`
	ExitCode int        `json:"exit_code"`
	Error    string     `json:"error"`
	Lines    []string   `json:"lines"`
	Started  time.Time  `json:"started"`
	Ended    *time.Time `json:"ended"`
}

type apiSession struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	Created   time.Time `json:"created"`
	LastSeen  time.Time `json:"last_seen"`
}

type apiPackages struct {
	Gh0stOS        bool              `json:"gh0st_os"`
	Packages       []apiPackage      `json:"packages"`
	TotalInstalled int               `json:"total_installed"`
	Update         gh0st.UpdateState `json:"update"`
	UpdateText     string            `json:"update_text"`
	Progress       *gh0st.Progress   `json:"progress"`
	Jobs           []apiJob          `json:"jobs"`
}

func logsPath(source string, lines int) string {
	return "/api/logs?source=" + url.QueryEscape(source) + "&lines=" + strconv.Itoa(lines)
}

// isAPIError reports whether err is an APIError with the given code.
func isAPIError(err error, code string) (*APIError, bool) {
	var ae *APIError
	if errors.As(err, &ae) && (code == "" || ae.Code == code) {
		return ae, true
	}
	return nil, false
}
