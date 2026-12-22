package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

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

// resolveFileEntry resolves a file's parent (including intermediate symlinks)
// without following a symlink in the final component. Copy/move use this so a
// symlink path can be detected and refused instead of acting on its target.
func (s *Server) resolveFileEntry(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsRune(raw, 0) {
		return "", errors.New("invalid file path")
	}
	home := filepath.Clean(s.P.Home)
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(home, raw)
	}
	raw = filepath.Clean(raw)
	realHome := home
	if r, err := filepath.EvalSymlinks(home); err == nil {
		realHome = r
	}
	parent := filepath.Dir(raw)
	realParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	entry := filepath.Join(realParent, filepath.Base(raw))
	if !withinHome(realHome, entry) {
		return "", errors.New("path is outside the home directory")
	}
	return entry, nil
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

// copyTree duplicates a regular file or directory tree. Symbolic links and
// special files are refused so a copy can never widen the home confinement.
func copyTree(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return errors.New("symbolic links cannot be copied")
	}
	if fi.IsDir() {
		// Create with owner-writable mode while populating, then apply the
		// source mode (a copied read-only directory would otherwise reject
		// creating its own children).
		if err := os.Mkdir(dst, 0o700); err != nil {
			return err
		}
		ents, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, ent := range ents {
			if err := copyTree(filepath.Join(src, ent.Name()), filepath.Join(dst, ent.Name())); err != nil {
				return err
			}
		}
		if err := os.Chmod(dst, fi.Mode().Perm()); err != nil {
			return err
		}
		return nil
	}
	if !fi.Mode().IsRegular() {
		return errors.New("only regular files and directories can be copied")
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fi.Mode().Perm())
	if err != nil {
		return err
	}
	_, cerr := io.Copy(out, in)
	if closeErr := out.Close(); cerr == nil {
		cerr = closeErr
	}
	if cerr != nil {
		return cerr
	}
	_ = os.Chtimes(dst, time.Now(), fi.ModTime())
	return nil
}

func uniqueCopyTarget(dir, name string) string {
	target := filepath.Join(dir, name)
	if _, err := os.Lstat(target); os.IsNotExist(err) {
		return target
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		suffix := " copy"
		if i > 1 {
			suffix = fmt.Sprintf(" copy %d", i)
		}
		candidate := filepath.Join(dir, base+suffix+ext)
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}

func (s *Server) handleFilesCopy(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	src, err := s.resolveFileEntry(formField(r, "path"))
	if err != nil || src == filepath.Clean(s.P.Home) {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("不能在主目录外操作", "Cannot operate outside the home directory"))
		return
	}
	dir, err := s.resolveFile(formField(r, "dest"))
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("目标目录无效", "Invalid destination folder"))
		return
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("目标不是目录", "Destination is not a folder"))
		return
	}
	sfi, err := os.Lstat(src)
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("源文件不存在", "Source not found"))
		return
	}
	if sfi.Mode()&os.ModeSymlink != 0 {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("不支持复制符号链接", "Symbolic links cannot be copied"))
		return
	}
	if sfi.IsDir() && (dir == src || withinHome(src, dir)) {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("不能把文件夹复制到它自身内部", "Cannot copy a folder into itself"))
		return
	}
	target := uniqueCopyTarget(dir, filepath.Base(src))
	if err := copyTree(src, target); err != nil {
		_ = os.RemoveAll(target)
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("复制失败：", "Copy failed: ")+err.Error())
		return
	}
	s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.Tf("已复制为 %s", "Copied as %s", filepath.Base(target)))
}

func (s *Server) handleFilesMove(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	src, err := s.resolveFileEntry(formField(r, "path"))
	if err != nil || src == filepath.Clean(s.P.Home) {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("不能在主目录外操作", "Cannot operate outside the home directory"))
		return
	}
	dir, err := s.resolveFile(formField(r, "dest"))
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("目标目录无效", "Invalid destination folder"))
		return
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("目标不是目录", "Destination is not a folder"))
		return
	}
	sfi, err := os.Lstat(src)
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("源文件不存在", "Source not found"))
		return
	}
	if sfi.Mode()&os.ModeSymlink != 0 {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("不支持移动符号链接", "Symbolic links cannot be moved"))
		return
	}
	if sfi.IsDir() && (dir == src || withinHome(src, dir)) {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("不能把文件夹移动到它自身内部", "Cannot move a folder into itself"))
		return
	}
	target := filepath.Join(dir, filepath.Base(src))
	if target == src {
		s.redirectFlash(w, r, s.filesRedirect(dir), "info", tr.T("已在该目录中", "Already in this folder"))
		return
	}
	if _, err := os.Lstat(target); err == nil {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("目标已存在同名文件", "A file with that name already exists in the destination"))
		return
	}
	if err := os.Rename(src, target); err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Dir(src)), "danger", tr.T("移动失败：", "Move failed: ")+err.Error())
		return
	}
	s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.Tf("已移动为 %s", "Moved as %s", filepath.Base(target)))
}

type fileEditData struct {
	i18n.Translator
	Path    string
	Name    string
	Parent  string
	Content string
	Error   string
	Size    int64
}

const maxEditBytes = 2 << 20

func (s *Server) readEditableFile(r *http.Request) (string, string, []byte, os.FileInfo, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("path"))
	if raw == "" {
		raw = formField(r, "path")
	}
	path, err := s.resolveFileEntry(raw)
	if err != nil {
		return "", "", nil, nil, err
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return "", "", nil, nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return "", "", nil, nil, errors.New("only regular non-symlink files can be edited")
	}
	if fi.Size() > maxEditBytes {
		return "", "", nil, nil, errors.New("file is too large for the text editor (max 2 MB)")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", nil, nil, err
	}
	if bytes.ContainsAny(data, "\x00") || !utf8.Valid(data) {
		return "", "", nil, nil, errors.New("file is not valid UTF-8 text")
	}
	return path, filepath.Base(path), data, fi, nil
}

func (s *Server) handleFileEdit(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	path, name, data, _, err := s.readEditableFile(r)
	d := fileEditData{Translator: tr, Path: path, Name: name, Content: string(data)}
	if path != "" {
		d.Parent = filepath.Dir(path)
		d.Size = int64(len(data))
	}
	if err != nil {
		d.Error = err.Error()
	}
	status := http.StatusOK
	if err != nil && path == "" {
		status = http.StatusBadRequest
	}
	s.renderPage(w, r, status, "file_edit.html", tr.T("编辑文件", "Edit file"), "files", d)
}

func (s *Server) handleFileSave(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	raw := formField(r, "path")
	path, err := s.resolveFileEntry(raw)
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("无法编辑该文件", "Cannot edit that file"))
		return
	}
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("只能保存已存在的普通文本文件", "Only existing regular files can be saved"))
		return
	}
	content := formField(r, "content")
	if len(content) > maxEditBytes {
		s.redirectFlash(w, r, "/files/edit?path="+url.QueryEscape(path), "danger", tr.T("内容超过 2 MB 上限", "Content exceeds the 2 MB limit"))
		return
	}
	if strings.ContainsRune(content, 0) || !utf8.ValidString(content) {
		s.redirectFlash(w, r, "/files/edit?path="+url.QueryEscape(path), "danger", tr.T("内容不是有效的 UTF-8 文本", "Content is not valid UTF-8 text"))
		return
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".wisputer-edit-*")
	if err != nil {
		s.redirectFlash(w, r, "/files/edit?path="+url.QueryEscape(path), "danger", tr.T("无法写入文件", "Could not write the file"))
		return
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		s.redirectFlash(w, r, "/files/edit?path="+url.QueryEscape(path), "danger", tr.T("保存失败", "Save failed"))
		return
	}
	if err := tmp.Close(); err != nil {
		s.redirectFlash(w, r, "/files/edit?path="+url.QueryEscape(path), "danger", tr.T("保存失败", "Save failed"))
		return
	}
	_ = os.Chmod(tmpName, fi.Mode().Perm())
	if err := os.Rename(tmpName, path); err != nil {
		s.redirectFlash(w, r, "/files/edit?path="+url.QueryEscape(path), "danger", tr.T("保存失败", "Save failed"))
		return
	}
	ok = true
	s.redirectFlash(w, r, "/files/edit?path="+url.QueryEscape(path), "success", tr.Tf("已保存 %s", "Saved %s", filepath.Base(path)))
}
