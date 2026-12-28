package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"wisputer/internal/config"
	"wisputer/internal/gh0st"
)

func newID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().String()))[:n*2]
	}
	return hex.EncodeToString(b)
}

// Upload is one staged .deb file plus its inspection result.
type Upload struct {
	ID        string           `json:"id"`
	FileName  string           `json:"file_name"` // original client name, display only
	Path      string           `json:"-"`
	Size      int64            `json:"size"`
	SHA256    string           `json:"sha256"`
	Control   gh0st.DebControl `json:"control"`
	Plan      gh0st.AptPlan    `json:"plan"`
	PlanError string           `json:"plan_error,omitempty"`
	Created   time.Time        `json:"created"`
}

// UploadStore keeps staged uploads under a private directory. Only random IDs
// are used as file names; client file names are never used in paths.
type UploadStore struct {
	mu       sync.Mutex
	dir      string
	maxBytes int64
	items    map[string]*Upload
}

type uploadMeta struct {
	ID        string           `json:"id"`
	FileName  string           `json:"file_name"`
	Size      int64            `json:"size"`
	SHA256    string           `json:"sha256"`
	Control   gh0st.DebControl `json:"control"`
	Plan      gh0st.AptPlan    `json:"plan"`
	PlanError string           `json:"plan_error,omitempty"`
	Created   time.Time        `json:"created"`
}

func NewUploadStore(dir string, maxMB int) *UploadStore {
	if maxMB <= 0 {
		maxMB = 256
	}
	u := &UploadStore{dir: dir, maxBytes: int64(maxMB) << 20, items: map[string]*Upload{}}
	_ = os.MkdirAll(dir, 0o700)
	u.loadMeta()
	return u
}

func (u *UploadStore) loadMeta() {
	ents, err := os.ReadDir(u.dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	for _, e := range ents {
		name := e.Name()
		if filepath.Ext(name) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(u.dir, name))
		if err != nil {
			continue
		}
		var m uploadMeta
		if json.Unmarshal(data, &m) != nil || m.ID == "" {
			continue
		}
		deb := filepath.Join(u.dir, m.ID+".deb")
		if st, err := os.Stat(deb); err != nil || st.Size() != m.Size {
			_ = os.Remove(filepath.Join(u.dir, name))
			_ = os.Remove(deb)
			continue
		}
		if m.Created.Before(cutoff) {
			_ = os.Remove(filepath.Join(u.dir, name))
			_ = os.Remove(deb)
			continue
		}
		u.items[m.ID] = &Upload{ID: m.ID, FileName: m.FileName, Path: deb, Size: m.Size, SHA256: m.SHA256,
			Control: m.Control, Plan: m.Plan, PlanError: m.PlanError, Created: m.Created}
	}
}

// MaxBytes is the configured upload limit.
func (u *UploadStore) MaxBytes() int64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.maxBytes
}

// SetMaxBytes updates the per-upload limit for subsequent uploads.
func (u *UploadStore) SetMaxBytes(n int64) {
	if n <= 0 {
		n = 256 << 20
	}
	u.mu.Lock()
	u.maxBytes = n
	u.mu.Unlock()
}

// Create stages a streamed upload into a random file. The caller closes the
// returned cleanup function's file by returning; Create itself copies from r.
func (u *UploadStore) Create(r io.Reader, clientName string) (*Upload, error) {
	id := newID(16)
	maxBytes := u.MaxBytes()
	path := filepath.Join(u.dir, id+".deb")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, maxBytes+1))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(path)
		if copyErr != nil {
			return nil, copyErr
		}
		return nil, closeErr
	}
	if n > maxBytes {
		_ = os.Remove(path)
		return nil, errors.New("upload exceeds the configured maximum size")
	}
	if n == 0 {
		_ = os.Remove(path)
		return nil, errors.New("empty upload")
	}
	if len(clientName) > 160 {
		clientName = clientName[:160]
	}
	up := &Upload{ID: id, FileName: filepath.Base(clientName), Path: path, Size: n,
		SHA256: hex.EncodeToString(h.Sum(nil)), Created: time.Now()}
	if err := u.saveMeta(up); err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	u.CleanupOlderThan(24 * time.Hour)
	u.mu.Lock()
	u.items[id] = up
	u.mu.Unlock()
	return up, nil
}

func (u *UploadStore) saveMeta(up *Upload) error {
	m := uploadMeta{ID: up.ID, FileName: up.FileName, Size: up.Size, SHA256: up.SHA256,
		Control: up.Control, Plan: up.Plan, PlanError: up.PlanError, Created: up.Created}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteAtomic(filepath.Join(u.dir, up.ID+".json"), data, 0o600)
}

// SetInspection stores validation/simulation results.
func (u *UploadStore) SetInspection(id string, ctrl gh0st.DebControl, plan gh0st.AptPlan, planErr string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if up, ok := u.items[id]; ok {
		up.Control = ctrl
		up.Plan = plan
		up.PlanError = planErr
		return u.saveMeta(up)
	}
	return nil
}

// Get returns a copy of the upload record.
func (u *UploadStore) Get(id string) (*Upload, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	up, ok := u.items[id]
	if !ok {
		return nil, false
	}
	cp := *up
	return &cp, true
}

// Discard removes the staged file and metadata.
func (u *UploadStore) Discard(id string) {
	u.mu.Lock()
	_, ok := u.items[id]
	delete(u.items, id)
	u.mu.Unlock()
	if !ok {
		return
	}
	if !validUploadID(id) {
		return
	}
	_ = os.Remove(filepath.Join(u.dir, id+".deb"))
	_ = os.Remove(filepath.Join(u.dir, id+".json"))
}

func validUploadID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// CleanupOlderThan drops stale uploads.
func (u *UploadStore) CleanupOlderThan(age time.Duration) {
	cut := time.Now().Add(-age)
	u.mu.Lock()
	var ids []string
	for id, up := range u.items {
		if up.Created.Before(cut) {
			ids = append(ids, id)
		}
	}
	u.mu.Unlock()
	for _, id := range ids {
		u.Discard(id)
	}
}
