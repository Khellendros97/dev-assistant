// Package artifacts stores, validates and serves the zip packages that agents
// publish (architecture diagrams and other static HTML products).
package artifacts

import (
	"archive/zip"
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"dev-assistant/internal/apperr"
)

// Package limits.
const (
	MaxZipBytes   = 50 << 20
	MaxTotalBytes = 200 << 20
	MaxFileBytes  = 50 << 20
	MaxFiles      = 5000
)

// File is one entry of a package manifest.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// Manifest lists every file of a package.
type Manifest struct {
	Files []File `json:"files"`
}

// Store keeps packages under a root directory and signs their render URLs.
type Store struct {
	root   string
	secret []byte
}

// NewStore prepares the storage directory.
func NewStore(root string, secret []byte) (*Store, error) {
	if len(secret) == 0 {
		return nil, errors.New("artifacts: empty signing secret")
	}
	if err := os.MkdirAll(filepath.Join(root, ".staging"), 0o755); err != nil {
		return nil, err
	}
	return &Store{root: root, secret: secret}, nil
}

// Staged is a validated package waiting to be committed.
type Staged struct {
	store    *Store
	dir      string
	zipPath  string
	ZipSize  int64
	Entry    string
	Manifest Manifest
}

// CleanPath validates a slash-separated relative path and returns its cleaned
// form. It rejects absolute paths, traversal and backslashes.
func CleanPath(p string) (string, error) {
	if p == "" {
		return "", apperr.BadRequest("文件路径不能为空")
	}
	if strings.Contains(p, "\\") || strings.Contains(p, "\x00") {
		return "", apperr.BadRequest("文件路径不合法：%q", p)
	}
	if path.IsAbs(p) || strings.HasPrefix(p, "/") {
		return "", apperr.BadRequest("文件路径必须是相对路径：%q", p)
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", apperr.BadRequest("文件路径不合法：%q", p)
	}
	return clean, nil
}

func skipEntry(name string) bool {
	return name == ".DS_Store" || name == "__MACOSX" || strings.HasPrefix(name, "__MACOSX/")
}

// Stage validates a zip package, extracts it into a staging directory and
// checks that the entry file exists.
func (s *Store) Stage(zipData []byte, entry string) (*Staged, error) {
	if len(zipData) == 0 {
		return nil, apperr.BadRequest("压缩包为空")
	}
	if int64(len(zipData)) > MaxZipBytes {
		return nil, apperr.BadRequest("压缩包超过 %d MB", MaxZipBytes>>20)
	}
	entry, err := CleanPath(entry)
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return nil, apperr.BadRequest("无法读取压缩包：%v", err)
	}

	type item struct {
		f    *zip.File
		name string
	}
	var items []item
	seen := map[string]bool{}
	var declared int64
	for _, f := range zr.File {
		name := f.Name
		if strings.HasSuffix(name, "/") {
			continue
		}
		if skipEntry(name) {
			continue
		}
		clean, err := CleanPath(name)
		if err != nil {
			return nil, apperr.BadRequest("压缩包包含不安全的路径：%q", name)
		}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 || !mode.IsRegular() {
			return nil, apperr.BadRequest("压缩包包含不支持的文件类型：%q", name)
		}
		if seen[clean] {
			return nil, apperr.BadRequest("压缩包包含重复文件：%q", clean)
		}
		seen[clean] = true
		if f.UncompressedSize64 > MaxFileBytes {
			return nil, apperr.BadRequest("文件 %q 超过 %d MB", clean, MaxFileBytes>>20)
		}
		declared += int64(f.UncompressedSize64)
		if declared > MaxTotalBytes {
			return nil, apperr.BadRequest("解压后总大小超过 %d MB", MaxTotalBytes>>20)
		}
		if len(items) >= MaxFiles {
			return nil, apperr.BadRequest("文件数超过 %d", MaxFiles)
		}
		items = append(items, item{f: f, name: clean})
	}
	if !seen[entry] {
		return nil, apperr.BadRequest("压缩包中找不到入口文件 %q", entry)
	}

	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	base := filepath.Join(s.root, ".staging", hex.EncodeToString(id[:]))
	dir := filepath.Join(base, "files")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	st := &Staged{store: s, dir: dir, zipPath: filepath.Join(base, "package.zip"), Entry: entry, Manifest: Manifest{Files: []File{}}}
	fail := func(err error) (*Staged, error) {
		_ = os.RemoveAll(base)
		return nil, err
	}
	if err := os.WriteFile(st.zipPath, zipData, 0o644); err != nil {
		return fail(err)
	}
	st.ZipSize = int64(len(zipData))

	var total int64
	for _, it := range items {
		dst := filepath.Join(dir, filepath.FromSlash(it.name))
		if !strings.HasPrefix(dst, dir+string(os.PathSeparator)) {
			return fail(apperr.BadRequest("压缩包包含不安全的路径：%q", it.name))
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return fail(err)
		}
		rc, err := it.f.Open()
		if err != nil {
			return fail(apperr.BadRequest("无法解压文件 %q：%v", it.name, err))
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return fail(err)
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, MaxTotalBytes-total+1))
		out.Close()
		rc.Close()
		if copyErr != nil {
			return fail(apperr.BadRequest("解压文件 %q 失败：%v", it.name, copyErr))
		}
		total += n
		if total > MaxTotalBytes || n > MaxFileBytes {
			return fail(apperr.BadRequest("解压后总大小超过 %d MB", MaxTotalBytes>>20))
		}
		st.Manifest.Files = append(st.Manifest.Files, File{Path: it.name, Size: n})
	}
	return st, nil
}

func (s *Store) versionDir(artifactID string, version int) string {
	return filepath.Join(s.root, artifactID, "v"+strconv.Itoa(version))
}

func (s *Store) zipFile(artifactID string, version int) string {
	return filepath.Join(s.root, artifactID, "v"+strconv.Itoa(version)+".zip")
}

// Commit moves a staged package to its final location.
func (st *Staged) Commit(artifactID string, version int) error {
	s := st.store
	if err := os.MkdirAll(filepath.Join(s.root, artifactID), 0o755); err != nil {
		return err
	}
	_ = os.RemoveAll(s.versionDir(artifactID, version))
	_ = os.Remove(s.zipFile(artifactID, version))
	if err := os.Rename(st.dir, s.versionDir(artifactID, version)); err != nil {
		return err
	}
	if err := os.Rename(st.zipPath, s.zipFile(artifactID, version)); err != nil {
		_ = os.RemoveAll(s.versionDir(artifactID, version))
		return err
	}
	_ = os.RemoveAll(filepath.Dir(st.dir))
	return nil
}

// Discard drops a staged package.
func (st *Staged) Discard() {
	if st != nil && st.dir != "" {
		_ = os.RemoveAll(filepath.Dir(st.dir))
	}
}

// RemoveVersion deletes the files of one package version.
func (s *Store) RemoveVersion(artifactID string, version int) {
	_ = os.RemoveAll(s.versionDir(artifactID, version))
	_ = os.Remove(s.zipFile(artifactID, version))
}

// RemoveArtifact deletes every version of an artifact.
func (s *Store) RemoveArtifact(artifactID string) {
	_ = os.RemoveAll(filepath.Join(s.root, artifactID))
}

// RemoveZip deletes a stored package file by its recorded path.
func (s *Store) RemoveZip(zipPath string) {
	if zipPath != "" {
		_ = os.Remove(zipPath)
	}
}

// ZipFile returns the path of the stored package of one version.
func (s *Store) ZipFile(artifactID string, version int) string { return s.zipFile(artifactID, version) }

// FilePath resolves a file inside a package version. It returns an error when
// the path escapes the package or is not a regular file.
func (s *Store) FilePath(artifactID string, version int, rel string) (string, error) {
	base := s.versionDir(artifactID, version)
	if rel == "" {
		rel = "index.html"
	}
	clean, err := CleanPath(rel)
	if err != nil {
		return "", err
	}
	full := filepath.Join(base, filepath.FromSlash(clean))
	if !strings.HasPrefix(full, base+string(os.PathSeparator)) {
		return "", apperr.Forbidden("文件路径不合法")
	}
	info, err := os.Stat(full)
	if err != nil {
		return "", apperr.NotFound("文件不存在：%s", clean)
	}
	if info.IsDir() {
		full = filepath.Join(full, "index.html")
		if _, err := os.Stat(full); err != nil {
			return "", apperr.NotFound("文件不存在：%s", clean)
		}
	}
	return full, nil
}

func (s *Store) sign(artifactID string, version int, exp int64) string {
	mac := hmac.New(sha256.New, s.secret)
	fmt.Fprintf(mac, "%s|%d|%d", artifactID, version, exp)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Token returns the signed path segment for a package version.
func (s *Store) Token(artifactID string, version int, exp time.Time) string {
	e := exp.Unix()
	return strconv.FormatInt(e, 36) + "." + s.sign(artifactID, version, e)
}

// VerifyToken checks a signed path segment against the current time.
func (s *Store) VerifyToken(artifactID string, version int, token string) bool {
	expStr, sig, ok := strings.Cut(token, ".")
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(expStr, 36, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(s.sign(artifactID, version, exp)))
}

var contentTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8",
	".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".json": "application/json; charset=utf-8", ".map": "application/json; charset=utf-8",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".svg": "image/svg+xml", ".webp": "image/webp", ".avif": "image/avif", ".ico": "image/x-icon",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".txt": "text/plain; charset=utf-8", ".md": "text/plain; charset=utf-8", ".csv": "text/csv; charset=utf-8",
	".wasm": "application/wasm", ".xml": "application/xml; charset=utf-8",
}

// AllowedExtension reports whether a file extension may be served inline.
func AllowedExtension(name string) bool {
	_, ok := contentTypes[strings.ToLower(filepath.Ext(name))]
	return ok
}

// ServeFile writes a package file with the security headers the renderer needs.
func ServeFile(w http.ResponseWriter, r *http.Request, filePath string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ct, ok := contentTypes[strings.ToLower(filepath.Ext(filePath))]
	if !ok {
		http.Error(w, "该文件类型不允许在线预览", http.StatusForbidden)
		return
	}
	f, err := os.Open(filePath)
	if err != nil {
		http.Error(w, "文件不存在", http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, "文件不存在", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox allow-scripts")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("Referrer-Policy", "no-referrer")
	http.ServeContent(w, r, filepath.Base(filePath), info.ModTime(), f)
}
