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
	Path      string
	Parent    string
	Home      string
	ReadOnly  bool
	Shortcuts []fileShortcut
	Entries   []fileEntry
	Error     string
	MaxUpMB   int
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

// resolvePathInRoots resolves raw against every allowed root, following
// symlinks in existing components and checking the final real path. needWrite
// limits the match to writable roots (the user's home or a writable mounted
// volume), so write handlers can never create or touch files in the read-only
// troubleshooting roots. The second result reports whether the matched root is
// writable.
func (s *Server) resolvePathInRoots(raw string, needWrite bool) (string, bool, error) {
	raw = strings.TrimSpace(raw)
	if strings.ContainsRune(raw, 0) {
		return "", false, errors.New("path contains NUL")
	}
	home := filepath.Clean(s.P.Home)
	if raw == "" {
		raw = home
	} else if !filepath.IsAbs(raw) {
		raw = filepath.Join(home, raw)
	}
	raw = filepath.Clean(raw)
	realPath := raw
	if r, err := filepath.EvalSymlinks(raw); err == nil {
		realPath = r
	} else if os.IsNotExist(err) {
		parent := filepath.Dir(raw)
		if rp, perr := filepath.EvalSymlinks(parent); perr == nil {
			realPath = filepath.Join(rp, filepath.Base(raw))
		}
	} else {
		return "", false, err
	}
	if fi, err := os.Stat(realPath); err == nil {
		if fi.Mode()&(os.ModeDevice|os.ModeNamedPipe|os.ModeSocket) != 0 {
			return "", false, errors.New("special files are not accessible")
		}
	}
	for _, ar := range s.allowedFileRoots() {
		realRoot := ar.Path
		if r, err := filepath.EvalSymlinks(ar.Path); err == nil {
			realRoot = r
		}
		if !withinHome(realRoot, realPath) {
			continue
		}
		if needWrite && !ar.Writable {
			continue
		}
		return realPath, ar.Writable, nil
	}
	if needWrite {
		return "", false, errors.New("path is outside writable directories")
	}
	return "", false, errors.New("path is outside allowed directories")
}

// resolveWriteFile is the write-handler entry point. The target may not exist
// yet, but its nearest existing parent must resolve inside a writable root.
func (s *Server) resolveWriteFile(raw string) (string, error) {
	path, _, err := s.resolvePathInRoots(raw, true)
	return path, err
}

// resolveEntryInRoots resolves a file's parent (including intermediate
// symlinks) without following a symlink in the final component, so callers can
// act on the link itself. needWrite restricts the entry to writable roots.
func (s *Server) resolveEntryInRoots(raw string, needWrite bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsRune(raw, 0) {
		return "", errors.New("invalid file path")
	}
	home := filepath.Clean(s.P.Home)
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(home, raw)
	}
	raw = filepath.Clean(raw)
	realParent, err := filepath.EvalSymlinks(filepath.Dir(raw))
	if err != nil {
		return "", err
	}
	entry := filepath.Join(realParent, filepath.Base(raw))
	for _, ar := range s.allowedFileRoots() {
		realRoot := ar.Path
		if r, err := filepath.EvalSymlinks(ar.Path); err == nil {
			realRoot = r
		}
		if !withinHome(realRoot, entry) {
			continue
		}
		if needWrite && !ar.Writable {
			continue
		}
		return entry, nil
	}
	if needWrite {
		return "", errors.New("path is outside writable directories")
	}
	return "", errors.New("path is outside allowed directories")
}

// resolveReadEntry accepts any allowed root and leaves the final component
// unresolved; transfer handlers refuse symlinks explicitly afterwards.
func (s *Server) resolveReadEntry(raw string) (string, error) {
	return s.resolveEntryInRoots(raw, false)
}

// resolveWriteEntry accepts only writable roots and leaves the final component
// unresolved so delete/rename/save act on the link itself, never its target.
func (s *Server) resolveWriteEntry(raw string) (string, error) {
	return s.resolveEntryInRoots(raw, true)
}

func (s *Server) filesRedirect(path string) string {
	return "/files?path=" + url.QueryEscape(path)
}

func (s *Server) buildFilesData(r *http.Request, path string, writable bool) filesData {
	tr := s.langForReq(r)
	d := filesData{
		Translator: tr, Path: path, Home: s.P.Home, ReadOnly: !writable,
		Shortcuts: s.buildFileShortcuts(r.Context()), MaxUpMB: s.Config().Limits.MaxUploadMB,
	}
	if path != "/" && !s.isAllowedRoot(path) {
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
	path, writable, err := s.resolveReadFile(r.URL.Query().Get("path"))
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "warning", tr.T("路径不可访问", "Path is not accessible"))
		return
	}
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "warning", tr.T("目录不存在", "Directory not found"))
		return
	}
	s.renderPage(w, r, http.StatusOK, "files.html", tr.T("文件", "Files"), "files", s.buildFilesData(r, path, writable))
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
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
	dir, err := s.resolveWriteFile(formField(r, "path"))
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("目标不在可写目录内", "Target is outside writable folders"))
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
	wantJSON := wantsJSON(r)
	dir, err := s.resolveWriteFile(formField(r, "path"))
	if err != nil {
		if wantJSON {
			s.writeAPIError(w, http.StatusForbidden, "forbidden", tr.T("目标不在可写目录内", "Target is outside writable folders"))
			return
		}
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("目标不在可写目录内", "Target is outside writable folders"))
		return
	}
	maxBytes := int64(s.Config().Limits.MaxUploadMB) << 20
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		if wantJSON {
			s.writeAPIError(w, http.StatusRequestEntityTooLarge, "upload_failed", tr.T("上传失败：请求过大或格式无效", "Upload failed: request is too large or invalid"))
			return
		}
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("上传失败：请求过大或格式无效", "Upload failed: request is too large or invalid"))
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	headers := r.MultipartForm.File["file"]
	if len(headers) == 0 {
		if wantJSON {
			s.writeAPIError(w, http.StatusBadRequest, "missing_file", tr.T("上传失败：缺少文件", "Upload failed: missing file"))
			return
		}
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("上传失败：缺少文件", "Upload failed: missing file"))
		return
	}
	var uploaded, errs []string
	for _, hdr := range headers {
		name := filepath.Base(hdr.Filename)
		if !validFileName(name) {
			errs = append(errs, name+": "+tr.T("文件名无效", "invalid file name"))
			continue
		}
		target := filepath.Join(dir, name)
		if _, err := os.Lstat(target); err == nil {
			errs = append(errs, name+": "+tr.T("同名文件已存在", "already exists"))
			continue
		}
		f, ferr := hdr.Open()
		if ferr != nil {
			errs = append(errs, name+": "+tr.T("无法读取上传文件", "Cannot read the uploaded file"))
			continue
		}
		tmp, terr := os.CreateTemp(dir, ".wisputer-upload-*")
		if terr != nil {
			_ = f.Close()
			errs = append(errs, name+": "+tr.T("无法写入文件夹", "Cannot write to the folder"))
			continue
		}
		tmpName := tmp.Name()
		n, cerr := io.Copy(tmp, io.LimitReader(f, maxBytes+1))
		_ = f.Close()
		serr := tmp.Close()
		if n > maxBytes {
			_ = os.Remove(tmpName)
			errs = append(errs, name+": "+tr.Tf("文件超过 %d MB 上限", "File exceeds the %d MB limit", s.Config().Limits.MaxUploadMB))
			continue
		}
		if cerr != nil || serr != nil {
			_ = os.Remove(tmpName)
			errs = append(errs, name+": "+tr.T("写入错误", "write error"))
			continue
		}
		_ = os.Chmod(tmpName, 0o644)
		if rerr := os.Rename(tmpName, target); rerr != nil {
			_ = os.Remove(tmpName)
			errs = append(errs, name+": "+tr.T("无法保存文件", "Cannot save the file"))
			continue
		}
		uploaded = append(uploaded, name)
	}
	if wantJSON {
		s.writeData(w, http.StatusOK, map[string]any{"uploaded": uploaded, "errors": errs})
		return
	}
	if len(uploaded) == 0 && len(errs) > 0 {
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("上传失败：", "Upload failed: ")+strings.Join(errs, "; "))
		return
	}
	if len(errs) > 0 {
		s.redirectFlash(w, r, s.filesRedirect(dir), "warning", tr.Tf("已上传 %d 个，失败 %d 个", "Uploaded %d, failed %d", len(uploaded), len(errs)))
		return
	}
	if len(uploaded) == 1 {
		s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.Tf("已上传 %s", "Uploaded %s", uploaded[0]))
		return
	}
	s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.Tf("已上传 %d 个文件", "Uploaded %d files", len(uploaded)))
}

func (s *Server) handleFilesRename(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	from, err := s.resolveWriteEntry(formField(r, "path"))
	if err != nil || s.isAllowedRoot(from) {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("目标不在可写目录内", "Target is outside writable folders"))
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
	target, err := s.resolveWriteEntry(formField(r, "path"))
	if err != nil || s.isAllowedRoot(target) {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("目标不在可写目录内", "Target is outside writable folders"))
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
	s.transferFile(w, r, false)
}

func (s *Server) handleFilesMove(w http.ResponseWriter, r *http.Request) {
	s.transferFile(w, r, true)
}

// transferFile validates the source/destination once and performs either a
// copy or a move. The two HTTP handlers stay thin and share confinement,
// symlink, destination and nesting checks.
func (s *Server) transferFile(w http.ResponseWriter, r *http.Request, move bool) {
	tr := s.langForReq(r)
	home := filepath.Clean(s.P.Home)
	var src string
	var err error
	if move {
		src, err = s.resolveWriteEntry(formField(r, "path"))
	} else {
		src, err = s.resolveReadEntry(formField(r, "path"))
	}
	if err != nil || s.isAllowedRoot(src) {
		s.redirectFlash(w, r, s.filesRedirect(home), "danger", tr.T("目标不在可写目录内", "Target is outside writable folders"))
		return
	}
	dir, err := s.resolveWriteFile(formField(r, "dest"))
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(home), "danger", tr.T("目标目录无效", "Invalid destination folder"))
		return
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		s.redirectFlash(w, r, s.filesRedirect(home), "danger", tr.T("目标不是目录", "Destination is not a folder"))
		return
	}
	sfi, err := os.Lstat(src)
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(home), "danger", tr.T("源文件不存在", "Source not found"))
		return
	}
	if sfi.Mode()&os.ModeSymlink != 0 {
		msg := tr.T("无法复制符号链接", "Symbolic links cannot be copied")
		if move {
			msg = tr.T("无法移动符号链接", "Symbolic links cannot be moved")
		}
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", msg)
		return
	}
	if sfi.IsDir() && (dir == src || withinHome(src, dir)) {
		msg := tr.T("无法将文件夹复制到自身内部", "Cannot copy a folder into itself")
		if move {
			msg = tr.T("无法将文件夹移动到自身内部", "Cannot move a folder into itself")
		}
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", msg)
		return
	}
	base := filepath.Base(src)
	if move {
		target := filepath.Join(dir, base)
		if target == src {
			s.redirectFlash(w, r, s.filesRedirect(dir), "info", tr.T("已在目标目录中", "Already in this folder"))
			return
		}
		if _, err := os.Lstat(target); err == nil {
			s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("目标已存在同名文件", "A file with that name already exists in the destination"))
			return
		}
		if err := os.Rename(src, target); err != nil {
			// The home and a mounted volume are normally different filesystems,
			// where rename fails; fall back to copying, then removing the source.
			if cerr := copyTree(src, target); cerr != nil {
				_ = os.RemoveAll(target)
				s.redirectFlash(w, r, s.filesRedirect(filepath.Dir(src)), "danger", tr.T("移动失败：", "Move failed: ")+err.Error())
				return
			}
			if rerr := os.RemoveAll(src); rerr != nil {
				s.redirectFlash(w, r, s.filesRedirect(dir), "warning", tr.T("已复制到目标目录，无法删除源文件", "Copied to the destination, but the source file could not be removed"))
				return
			}
		}
		s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.Tf("已移动为 %s", "Moved as %s", base))
		return
	}
	target := uniqueCopyTarget(dir, base)
	if err := copyTree(src, target); err != nil {
		_ = os.RemoveAll(target)
		s.redirectFlash(w, r, s.filesRedirect(dir), "danger", tr.T("复制失败：", "Copy failed: ")+err.Error())
		return
	}
	s.redirectFlash(w, r, s.filesRedirect(dir), "success", tr.Tf("已复制为 %s", "Copied as %s", filepath.Base(target)))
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
	path, err := s.resolveReadEntry(raw)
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
	path, err := s.resolveWriteEntry(raw)
	if err != nil {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("无法编辑此文件", "Cannot edit this file"))
		return
	}
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		s.redirectFlash(w, r, s.filesRedirect(filepath.Clean(s.P.Home)), "danger", tr.T("仅可保存已存在的普通文件", "Only existing regular files can be saved"))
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
		s.redirectFlash(w, r, "/files/edit?path="+url.QueryEscape(path), "danger", tr.T("无法写入文件", "Cannot write the file"))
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
