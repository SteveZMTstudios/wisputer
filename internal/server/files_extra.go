package server

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxArchiveFiles = 2000
	maxArchiveBytes = 512 << 20 // 512 MiB uncompressed cap
)

type fileShortcut struct {
	Label    string
	Path     string
	Kind     string // home, dir, volume, readonly, unmounted
	Writable bool
	Avail    uint64
	Device   string
	FSType   string
	Size     uint64
}

var readOnlySystemRoots = []string{"/tmp", "/var/log", "/etc"}

type allowedRoot struct {
	Path     string
	Writable bool
}

func (s *Server) allowedFileRoots() []allowedRoot {
	if s.fileRoots != nil {
		return s.fileRoots
	}
	home := filepath.Clean(s.P.Home)
	roots := []allowedRoot{{Path: home, Writable: true}}
	if s.Sys != nil {
		for _, v := range s.Sys.ListMountedVolumes() {
			roots = append(roots, allowedRoot{Path: filepath.Clean(v.Mount), Writable: v.Writable})
		}
	}
	for _, r := range readOnlySystemRoots {
		if fi, err := os.Stat(r); err == nil && fi.IsDir() {
			roots = append(roots, allowedRoot{Path: filepath.Clean(r), Writable: false})
		}
	}
	return roots
}

func (s *Server) buildFileShortcuts(ctx context.Context) []fileShortcut {
	home := filepath.Clean(s.P.Home)
	out := []fileShortcut{{Label: "Home", Path: home, Kind: "home", Writable: true}}
	for _, sub := range []string{"Downloads", "Pictures", "Videos"} {
		p := filepath.Join(home, sub)
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			out = append(out, fileShortcut{Label: sub, Path: p, Kind: "dir", Writable: true})
		}
	}
	if s.Sys != nil {
		for _, v := range s.Sys.ListMountedVolumes() {
			out = append(out, fileShortcut{
				Label:    v.Label,
				Path:     v.Mount,
				Kind:     "volume",
				Writable: v.Writable,
				Avail:    v.Avail,
			})
		}
		for _, v := range s.Sys.ListUnmountedVolumes(ctx) {
			out = append(out, fileShortcut{
				Label:    v.Label,
				Kind:     "unmounted",
				Writable: true,
				Device:   v.Name,
				FSType:   v.FSType,
				Size:     v.Size,
			})
		}
	}
	for _, r := range []string{"/tmp", "/var/log"} {
		if fi, err := os.Stat(r); err == nil && fi.IsDir() {
			out = append(out, fileShortcut{Label: r, Path: r, Kind: "readonly", Writable: false})
		}
	}
	return out
}

// resolveReadFile resolves raw against the user's home, mounted volumes and
// read-only troubleshooting directories (/tmp, /var/log, /etc). Symlinks are
// followed and checked against the matched root. Returns whether the matched
// root allows writes.
func (s *Server) resolveReadFile(raw string) (string, bool, error) {
	return s.resolvePathInRoots(raw, false)
}

// isAllowedRoot reports whether path is the exact home or mounted/system root.
func (s *Server) isAllowedRoot(path string) bool {
	p := filepath.Clean(path)
	for _, ar := range s.allowedFileRoots() {
		if p == ar.Path {
			return true
		}
		if r, err := filepath.EvalSymlinks(ar.Path); err == nil && p == r {
			return true
		}
	}
	return false
}

// handleFileArchive streams one directory or a set of paths as a .zip without
// buffering a temporary archive on disk or in RAM.
func (s *Server) handleFileArchive(w http.ResponseWriter, r *http.Request) {
	rawPaths := r.URL.Query()["paths"]
	if p := strings.TrimSpace(r.URL.Query().Get("path")); p != "" {
		rawPaths = append(rawPaths, p)
	}
	if len(rawPaths) == 0 {
		http.Error(w, "missing path", http.StatusBadRequest)
		return
	}
	var resolved []string
	for _, rp := range rawPaths {
		p, _, err := s.resolveReadFile(rp)
		if err != nil {
			http.Error(w, "not allowed", http.StatusForbidden)
			return
		}
		resolved = append(resolved, p)
	}
	zipName := "files.zip"
	if len(resolved) == 1 {
		base := filepath.Base(resolved[0])
		if base != "" && base != "." && base != "/" {
			zipName = base + ".zip"
		}
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": zipName}))
	w.Header().Set("X-Content-Type-Options", "nosniff")

	zw := zip.NewWriter(w)
	defer zw.Close()

	var filesAdded int
	var bytesAdded int64
	addFile := func(fullPath, arcName string, fi os.FileInfo) error {
		if filesAdded >= maxArchiveFiles || bytesAdded+fi.Size() > maxArchiveBytes {
			return fmt.Errorf("archive limit exceeded")
		}
		f, err := os.Open(fullPath)
		if err != nil {
			return nil
		}
		defer f.Close()
		hdr, err := zip.FileInfoHeader(fi)
		if err != nil {
			return nil
		}
		hdr.Name = filepath.ToSlash(arcName)
		hdr.Method = zip.Deflate
		// Avoid re-compressing already-compressed media/archives.
		switch strings.ToLower(filepath.Ext(fullPath)) {
		case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".mp4", ".webm", ".mkv", ".mov", ".mp3", ".ogg", ".zip", ".gz", ".xz", ".bz2", ".zst", ".deb":
			hdr.Method = zip.Store
		}
		ew, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		n, err := io.Copy(ew, io.LimitReader(f, maxArchiveBytes-bytesAdded))
		filesAdded++
		bytesAdded += n
		return err
	}

	for _, root := range resolved {
		fi, err := os.Lstat(root)
		if err != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if fi.Mode().IsRegular() {
			if err := addFile(root, filepath.Base(root), fi); err != nil {
				return
			}
			continue
		}
		if !fi.IsDir() {
			continue
		}
		baseName := filepath.Base(root)
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			info, ierr := d.Info()
			if ierr != nil {
				return nil
			}
			rel, rerr := filepath.Rel(root, p)
			if rerr != nil {
				return nil
			}
			arcName := filepath.Join(baseName, rel)
			return addFile(p, arcName, info)
		})
	}
}

func previewContentType(name string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".png":
		return "image/png", true
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".gif":
		return "image/gif", true
	case ".webp":
		return "image/webp", true
	case ".svg":
		return "image/svg+xml", true
	case ".mp4":
		return "video/mp4", true
	case ".webm":
		return "video/webm", true
	case ".mov":
		return "video/quicktime", true
	case ".mp3":
		return "audio/mpeg", true
	case ".ogg", ".oga":
		return "audio/ogg", true
	case ".wav":
		return "audio/wav", true
	case ".m4a":
		return "audio/mp4", true
	case ".txt", ".md", ".log", ".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".csv", ".go", ".py", ".js", ".css", ".sh":
		return "text/plain; charset=utf-8", true
	default:
		return "", false
	}
}

// handleFilePreview serves supported media and plain text files inline with
// Range support and a strict CSP sandbox to block script execution (e.g. SVG).
func (s *Server) handleFilePreview(w http.ResponseWriter, r *http.Request) {
	path, _, err := s.resolveReadFile(r.URL.Query().Get("path"))
	if err != nil {
		http.Error(w, "not allowed", http.StatusForbidden)
		return
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	ct, ok := previewContentType(path)
	if !ok {
		http.Error(w, "preview not supported for this file type", http.StatusUnsupportedMediaType)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "cannot open file", http.StatusForbidden)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=60")
	mod := fi.ModTime()
	if mod.IsZero() {
		mod = time.Now()
	}
	http.ServeContent(w, r, filepath.Base(path), mod, f)
}

func (s *Server) handleFilesBatch(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	if err := r.ParseForm(); err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("请求格式无效", "Invalid request"))
		return
	}
	backDir := filepath.Clean(s.P.Home)
	if d, _, err := s.resolveReadFile(r.PostForm.Get("dir")); err == nil {
		backDir = d
	}
	action := strings.TrimSpace(r.PostForm.Get("action"))
	paths := r.PostForm["paths"]
	if len(paths) == 0 {
		s.redirectFlash(w, r, s.filesRedirect(backDir), "warning", tr.T("选择至少一个文件", "Select at least one file"))
		return
	}
	if action == "delete" {
		deleted := 0
		failed := 0
		for _, raw := range paths {
			target, err := s.resolveWriteEntry(raw)
			if err != nil || s.isAllowedRoot(target) {
				failed++
				continue
			}
			if err := os.RemoveAll(target); err != nil {
				failed++
				continue
			}
			deleted++
		}
		if failed > 0 {
			s.redirectFlash(w, r, s.filesRedirect(backDir), "warning", tr.Tf("已删除 %d 项，失败 %d 项", "Deleted %d, failed %d", deleted, failed))
		} else {
			s.redirectFlash(w, r, s.filesRedirect(backDir), "success", tr.Tf("已删除 %d 项", "Deleted %d items", deleted))
		}
		return
	}
	s.redirectFlash(w, r, s.filesRedirect(backDir), "danger", tr.T("未知操作", "Unknown action"))
}
