package server

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"wisputer/internal/i18n"
)

type fileEntry struct {
	Name    string
	Path    string
	IsDir   bool
	IsLink  bool
	Size    int64
	Mode    string
	ModTime time.Time
}

type filesData struct {
	i18n.Translator
	Path    string
	Parent  string
	Home    string
	Entries []fileEntry
	Error   string
	MaxUpMB int
}

func withinHome(home, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(home), filepath.Clean(path))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func validFileName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, "/\\\x00\r\n") {
		return false
	}
	return filepath.Base(name) == name
}

// resolveFile confines every file operation to the running user's home,
// following symlinks in existing path components so a symlinked directory
// cannot escape it.
func (s *Server) resolveFile(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if strings.ContainsRune(raw, 0) {
		return "", errors.New("path contains NUL")
	}
	home := filepath.Clean(s.P.Home)
	if raw == "" {
		raw = home
	} else if !filepath.IsAbs(raw) {
		raw = filepath.Join(home, raw)
	}
	raw = filepath.Clean(raw)
	realHome := home
	if r, err := filepath.EvalSymlinks(home); err == nil {
		realHome = r
	}
	realPath := raw
	if r, err := filepath.EvalSymlinks(raw); err == nil {
		realPath = r
	} else if os.IsNotExist(err) {
		parent := filepath.Dir(raw)
		if rp, perr := filepath.EvalSymlinks(parent); perr == nil {
			realPath = filepath.Join(rp, filepath.Base(raw))
		}
	} else {
		return "", err
	}
	if !withinHome(realHome, realPath) {
		return "", errors.New("path is outside the home directory")
	}
	return realPath, nil
}

func (s *Server) filesRedirect(path string) string {
	return "/files?path=" + url.QueryEscape(path)
}

func (s *Server) buildFilesData(r *http.Request, path string) filesData {
	tr := s.langForReq(r)
	d := filesData{Translator: tr, Path: path, Home: s.P.Home, MaxUpMB: s.Config().Limits.MaxUploadMB}
	if path != filepath.Clean(s.P.Home) {
		d.Parent = filepath.Dir(path)
	}
	ents, err := os.ReadDir(path)
	if err != nil {
		d.Error = err.Error()
		return d
	}
	for _, e := range ents {
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		fe := fileEntry{
			Name: e.Name(), Path: filepath.Join(path, e.Name()), IsDir: e.IsDir(),
			IsLink: info.Mode()&os.ModeSymlink != 0, Size: info.Size(), Mode: info.Mode().String(),
			ModTime: info.ModTime(),
		}
		if fe.IsLink {
			fe.IsDir = false
		}
		d.Entries = append(d.Entries, fe)
	}
	sort.SliceStable(d.Entries, func(i, j int) bool {
		a, b := d.Entries[i], d.Entries[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	if len(d.Entries) > 2000 {
		d.Entries = d.Entries[:2000]
	}
	return d
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	path, err := s.resolveFile(r.URL.Query().Get("path"))
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "warning", tr.T("路径不在用户主目录内或不可访问", "The path is outside the home directory or inaccessible"))
		return
	}
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "warning", tr.T("目录不存在", "Directory not found"))
		return
	}
	s.renderPage(w, r, http.StatusOK, "files.html", tr.T("文件", "Files"), "files", s.buildFilesData(r, path))
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	path, err := s.resolveFile(r.URL.Query().Get("path"))
	if err != nil {
		http.Error(w, "not allowed", http.StatusForbidden)
		return
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "cannot open file", http.StatusForbidden)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(path)}))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, filepath.Base(path), fi.ModTime(), f)
}

func (s *Server) handleFilesMkdir(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	dir, err := s.resolveFile(formField(r, "path"))
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("不能在主目录外操作", "Cannot operate outside the home directory"))
		return
	}
	name := strings.TrimSpace(formField(r, "name"))
	if !validFileName(name) {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("名称无效", "Invalid name"))
		return
	}
	if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("创建目录失败", "Could not create the folder"))
		return
	}
	s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.T("已创建目录", "Folder created"))
}

func (s *Server) handleFilesUpload(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	dir, err := s.resolveFile(formField(r, "path"))
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("不能在主目录外操作", "Cannot operate outside the home directory"))
		return
	}
	maxBytes := int64(s.Config().Limits.MaxUploadMB) << 20
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("上传失败：请求过大或格式错误", "Upload failed: request too large or invalid"))
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("上传失败：缺少文件", "Upload failed: missing file"))
		return
	}
	defer f.Close()
	name := filepath.Base(hdr.Filename)
	if !validFileName(name) {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("文件名无效", "Invalid file name"))
		return
	}
	target := filepath.Join(dir, name)
	if _, err := os.Lstat(target); err == nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("同名文件已存在，请先重命名或删除", "A file with that name already exists"))
		return
	}
	tmp, err := os.CreateTemp(dir, ".wisputer-upload-*")
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("上传失败：无法写入目录", "Upload failed: cannot write to the folder"))
		return
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	n, cerr := io.Copy(tmp, io.LimitReader(f, maxBytes+1))
	err = tmp.Close()
	if n > maxBytes {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.Tf("文件超过 %d MB 上限", "File exceeds the %d MB limit", s.Config().Limits.MaxUploadMB))
		return
	}
	if cerr != nil || err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("上传失败：写入错误", "Upload failed: write error"))
		return
	}
	_ = os.Chmod(tmpName, 0o644)
	if err := os.Rename(tmpName, target); err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("上传失败：无法保存文件", "Upload failed: cannot save the file"))
		return
	}
	ok = true
	s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.Tf("已上传 %s", "Uploaded %s", name))
}

func (s *Server) handleFilesRename(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	from, err := s.resolveFile(formField(r, "path"))
	if err != nil || from == filepath.Clean(s.P.Home) {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("不能在主目录外操作", "Cannot operate outside the home directory"))
		return
	}
	dir := filepath.Dir(from)
	name := strings.TrimSpace(formField(r, "name"))
	if !validFileName(name) {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("名称无效", "Invalid name"))
		return
	}
	to := filepath.Join(dir, name)
	if from == to {
		s.redirectFlash(w, r, s.filesRedirect(dir), "info", tr.T("名称未变化", "Name unchanged"))
		return
	}
	if _, err := os.Lstat(to); err == nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("目标已存在", "Target already exists"))
		return
	}
	if err := os.Rename(from, to); err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("重命名失败", "Rename failed"))
		return
	}
	s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.T("已重命名", "Renamed"))
}

func (s *Server) handleFilesDelete(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	target, err := s.resolveFile(formField(r, "path"))
	if err != nil || target == filepath.Clean(s.P.Home) {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("不能在主目录外操作", "Cannot operate outside the home directory"))
		return
	}
	dir := filepath.Dir(target)
	if err := os.RemoveAll(target); err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("删除失败", "Delete failed"))
		return
	}
	s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.T("已删除", "Deleted"))
}
