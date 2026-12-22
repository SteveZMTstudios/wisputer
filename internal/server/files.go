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
	Path     string
	Parent   string
	Home     string
	Entries  []fileEntry
	Error    string
	MaxUpMB  int
	ReadOnly bool
}

func (s *Server) resolveFilePath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if strings.ContainsRune(raw, 0) {
		return "", errors.New("path contains NUL")
	}
	if raw == "" {
		return filepath.Clean(s.P.Home), nil
	}
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(s.P.Home, raw)
	}
	return filepath.Clean(raw), nil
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

func (s *Server) filesRedirect(path string) string {
	return "/files?path=" + url.QueryEscape(path)
}

func (s *Server) buildFilesData(r *http.Request, path string) filesData {
	tr := s.langForReq(r)
	d := filesData{Translator: tr, Path: path, Home: s.P.Home, MaxUpMB: s.Config().Limits.MaxUploadMB}
	if path != filepath.Clean(s.P.Home) {
		d.Parent = filepath.Dir(path)
	}
	if !withinHome(s.P.Home, path) {
		d.ReadOnly = true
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
	path, err := s.resolveFilePath(r.URL.Query().Get("path"))
	if err != nil {
		path = filepath.Clean(s.P.Home)
	}
	if _, serr := os.Stat(path); serr != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "warning", tr.T("目录不存在：", "Directory not found: ")+serr.Error())
		return
	}
	d := s.buildFilesData(r, path)
	s.renderPage(w, r, http.StatusOK, "files.html", tr.T("文件", "Files"), "files", d)
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	path, err := s.resolveFilePath(r.URL.Query().Get("path"))
	if err != nil {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	// Only follow a symlink when its resolved target is still a regular file
	// readable by this daemon.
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
	dir, err := s.resolveFilePath(formField(r, "path"))
	if err != nil || !withinHome(s.P.Home, dir) {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("不能在该目录操作", "Not allowed in this directory"))
		return
	}
	name := strings.TrimSpace(formField(r, "name"))
	if !validFileName(name) {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("名称无效", "Invalid name"))
		return
	}
	target := filepath.Join(dir, name)
	if err := os.Mkdir(target, 0o755); err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("创建目录失败：", "Create folder failed: ")+err.Error())
		return
	}
	s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.T("已创建目录", "Folder created"))
}

func (s *Server) handleFilesUpload(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	dir, err := s.resolveFilePath(formField(r, "path"))
	if err != nil || !withinHome(s.P.Home, dir) {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("不能在该目录操作", "Not allowed in this directory"))
		return
	}
	maxBytes := int64(s.Config().Limits.MaxUploadMB) << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(1<<20))
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("上传失败：", "Upload failed: ")+err.Error())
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
	tmp, err := os.CreateTemp(dir, ".wisputer-upload-*")
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("上传失败：", "Upload failed: ")+err.Error())
		return
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	n, err := io.Copy(tmp, io.LimitReader(f, maxBytes+1))
	cerr := tmp.Close()
	if err != nil || cerr != nil || n > maxBytes {
		msg := tr.Tf("文件超过 %d MB 上限", "File exceeds the %d MB limit", s.Config().Limits.MaxUploadMB)
		if err != nil {
			msg = tr.T("上传失败：", "Upload failed: ") + err.Error()
		} else if cerr != nil {
			msg = tr.T("写入失败：", "Write failed: ") + cerr.Error()
		}
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", msg)
		return
	}
	_ = os.Chmod(tmpName, 0o644)
	if err := os.Rename(tmpName, target); err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("保存失败：", "Save failed: ")+err.Error())
		return
	}
	ok = true
	s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.Tf("已上传 %s", "Uploaded %s", name))
}

func (s *Server) handleFilesRename(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	from, err := s.resolveFilePath(formField(r, "path"))
	if err != nil || !withinHome(s.P.Home, from) || from == filepath.Clean(s.P.Home) {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("不能在该目录操作", "Not allowed in this directory"))
		return
	}
	name := strings.TrimSpace(formField(r, "name"))
	dir := filepath.Dir(from)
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
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("重命名失败：", "Rename failed: ")+err.Error())
		return
	}
	s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.T("已重命名", "Renamed"))
}

func (s *Server) handleFilesDelete(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	target, err := s.resolveFilePath(formField(r, "path"))
	if err != nil || !withinHome(s.P.Home, target) || target == filepath.Clean(s.P.Home) {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("不能在该目录操作", "Not allowed in this directory"))
		return
	}
	dir := filepath.Dir(target)
	if err := os.RemoveAll(target); err != nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("删除失败：", "Delete failed: ")+err.Error())
		return
	}
	s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.T("已删除", "Deleted"))
}
