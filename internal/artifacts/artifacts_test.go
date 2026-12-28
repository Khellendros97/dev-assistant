package artifacts_test

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/artifacts"
)

func buildZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip Create(%q): %v", name, err)
		}
		if _, err := w.Write([]byte(files[name])); err != nil {
			t.Fatalf("zip Write(%q): %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip Close: %v", err)
	}
	return buf.Bytes()
}

func newArtStore(t *testing.T) (*artifacts.Store, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "packages")
	s, err := artifacts.NewStore(root, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return s, root
}

func stagingEntries(t *testing.T, root string) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, ".staging"))
	if err != nil {
		t.Fatalf("ReadDir(.staging): %v", err)
	}
	return entries
}

func TestNewStore(t *testing.T) {
	if _, err := artifacts.NewStore(t.TempDir(), nil); err == nil {
		t.Fatal("NewStore with empty secret should fail")
	}
	if _, err := artifacts.NewStore(t.TempDir(), []byte{}); err == nil {
		t.Fatal("NewStore with zero-length secret should fail")
	}
	root := filepath.Join(t.TempDir(), "nested", "root")
	s, err := artifacts.NewStore(root, []byte("secret"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if s == nil {
		t.Fatal("NewStore returned nil store")
	}
	if info, err := os.Stat(filepath.Join(root, ".staging")); err != nil || !info.IsDir() {
		t.Fatalf(".staging not created: info=%v err=%v", info, err)
	}
}

func TestCleanPath(t *testing.T) {
	valid := map[string]string{
		"index.html":      "index.html",
		"./index.html":    "index.html",
		"assets/app.js":   "assets/app.js",
		"a/b/../c.json":   "a/c.json",
		"dir/sub/./x.png": "dir/sub/x.png",
		"./a/b/c.svg":     "a/b/c.svg",
	}
	for in, want := range valid {
		got, err := artifacts.CleanPath(in)
		if err != nil || got != want {
			t.Errorf("CleanPath(%q) = (%q, %v); want (%q, nil)", in, got, err, want)
		}
	}
	invalid := []string{"", ".", "..", "../x", "a/../../x", "/abs.html", `a\b.html`, "a\x00b.html"}
	for _, in := range invalid {
		if got, err := artifacts.CleanPath(in); err == nil {
			t.Errorf("CleanPath(%q) = (%q, nil); want error", in, got)
		} else if apperr.Status(err) != http.StatusBadRequest {
			t.Errorf("CleanPath(%q) status = %d; want 400", in, apperr.Status(err))
		}
	}
}

func TestStageManifestAndCommit(t *testing.T) {
	s, root := newArtStore(t)

	html := `<!doctype html><html><body><h1>Hello</h1><img src="assets/logo.png"></body></html>`
	png := "\x89PNG\r\n\x1a\nfakebytes"
	cfg := `{"theme":"dark","count":3}`
	zipData := buildZip(t, map[string]string{
		"index.html":       html,
		"assets/logo.png":  png,
		"data/config.json": cfg,
		".DS_Store":        "junk",
		"__MACOSX/junk":    "mac metadata",
	})

	st, err := s.Stage(zipData, "./index.html")
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if st.Entry != "index.html" {
		t.Errorf("Staged.Entry = %q; want %q", st.Entry, "index.html")
	}
	if st.ZipSize != int64(len(zipData)) {
		t.Errorf("Staged.ZipSize = %d; want %d", st.ZipSize, len(zipData))
	}
	wantFiles := map[string]int64{
		"index.html":       int64(len(html)),
		"assets/logo.png":  int64(len(png)),
		"data/config.json": int64(len(cfg)),
	}
	if len(st.Manifest.Files) != len(wantFiles) {
		t.Fatalf("Manifest.Files has %d entries (%+v); want %d (macOS metadata skipped)", len(st.Manifest.Files), st.Manifest.Files, len(wantFiles))
	}
	for _, f := range st.Manifest.Files {
		want, ok := wantFiles[f.Path]
		if !ok {
			t.Errorf("unexpected file in manifest: %+v", f)
			continue
		}
		if f.Size != want {
			t.Errorf("manifest size for %s = %d; want %d", f.Path, f.Size, want)
		}
	}

	if err := st.Commit("art_test", 1); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	st.Discard() // Discard after Commit must be a harmless no-op.

	if n := len(stagingEntries(t, root)); n != 0 {
		t.Fatalf(".staging has %d leftover entries after Commit; want 0", n)
	}

	// Default rel resolves to index.html; explicit rels and directory fallback work.
	cases := map[string]string{
		"":                 html,
		"index.html":       html,
		"./index.html":     html,
		"assets/logo.png":  png,
		"data/config.json": cfg,
	}
	for rel, wantBody := range cases {
		p, err := s.FilePath("art_test", 1, rel)
		if err != nil {
			t.Fatalf("FilePath(%q): %v", rel, err)
		}
		data, err := os.ReadFile(p)
		if err != nil || string(data) != wantBody {
			t.Fatalf("FilePath(%q) content = %q, err=%v; want %q", rel, data, err, wantBody)
		}
	}

	// Directory rel falls back to its index.html.
	subZip := buildZip(t, map[string]string{"sub/index.html": "<p>sub</p>"})
	stSub, err := s.Stage(subZip, "sub/index.html")
	if err != nil {
		t.Fatalf("Stage sub: %v", err)
	}
	defer stSub.Discard()
	if err := stSub.Commit("art_sub", 2); err != nil {
		t.Fatalf("Commit sub: %v", err)
	}
	if p, err := s.FilePath("art_sub", 2, "sub"); err != nil || filepath.Base(p) != "index.html" {
		t.Fatalf("FilePath dir fallback = (%q, %v)", p, err)
	}

	// Missing file -> 404; traversal -> 400 (not found outside package).
	if _, err := s.FilePath("art_test", 1, "nope.html"); apperr.Status(err) != http.StatusNotFound {
		t.Fatalf("FilePath missing status = %d, err=%v; want 404", apperr.Status(err), err)
	}
	if _, err := s.FilePath("art_test", 1, "../package.zip"); apperr.Status(err) < 400 || apperr.Status(err) >= 500 {
		t.Fatalf("FilePath traversal status = %d, err=%v; want 4xx", apperr.Status(err), err)
	}

	// The stored zip is still readable and contains the archive entries.
	zr, err := zip.OpenReader(s.ZipFile("art_test", 1))
	if err != nil {
		t.Fatalf("ZipFile OpenReader: %v", err)
	}
	defer zr.Close()
	foundEntry := false
	for _, f := range zr.File {
		if f.Name == "index.html" {
			foundEntry = true
		}
	}
	if !foundEntry {
		t.Fatal("stored zip missing index.html")
	}

	// Discard removes uncommitted staging directories.
	stDiscard, err := s.Stage(zipData, "index.html")
	if err != nil {
		t.Fatalf("Stage for discard: %v", err)
	}
	if len(stagingEntries(t, root)) == 0 {
		t.Fatal("expected a staging directory before Discard")
	}
	stDiscard.Discard()
	if n := len(stagingEntries(t, root)); n != 0 {
		t.Fatalf("Discard left %d entries in .staging", n)
	}
}

func TestStageRejections(t *testing.T) {
	s, root := newArtStore(t)

	symlinkZip := func() []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		h := &zip.FileHeader{Name: "link.html"}
		h.SetMode(fs.ModeSymlink | 0o777)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatalf("symlink header: %v", err)
		}
		_, _ = w.Write([]byte("index.html"))
		if err := zw.Close(); err != nil {
			t.Fatalf("symlink zip close: %v", err)
		}
		return buf.Bytes()
	}()

	t.Run("zip traversal entry", func(t *testing.T) {
		z := buildZip(t, map[string]string{"index.html": "ok", "../evil.html": "bad"})
		if _, err := s.Stage(z, "index.html"); apperr.Status(err) != http.StatusBadRequest {
			t.Fatalf("status = %d, err=%v; want 400", apperr.Status(err), err)
		}
	})
	t.Run("zip nested traversal entry", func(t *testing.T) {
		z := buildZip(t, map[string]string{"index.html": "ok", "a/../../evil.html": "bad"})
		if _, err := s.Stage(z, "index.html"); err == nil {
			t.Fatal("expected nested traversal to fail")
		}
	})
	t.Run("zip absolute entry", func(t *testing.T) {
		z := buildZip(t, map[string]string{"index.html": "ok", "/etc/passwd": "bad"})
		if _, err := s.Stage(z, "index.html"); err == nil {
			t.Fatal("expected absolute path to fail")
		}
	})
	t.Run("zip backslash entry", func(t *testing.T) {
		z := buildZip(t, map[string]string{`a\b.html`: "bad"})
		if _, err := s.Stage(z, `a\b.html`); err == nil {
			t.Fatal("expected backslash entry to fail")
		}
	})
	t.Run("zip symlink entry", func(t *testing.T) {
		if _, err := s.Stage(symlinkZip, "link.html"); apperr.Status(err) != http.StatusBadRequest {
			t.Fatalf("status = %d, err=%v; want 400", apperr.Status(err), err)
		}
	})
	t.Run("duplicate clean path", func(t *testing.T) {
		z := buildZip(t, map[string]string{"index.html": "one", "./index.html": "two"})
		if _, err := s.Stage(z, "index.html"); err == nil {
			t.Fatal("expected duplicate path after cleaning to fail")
		}
	})
	t.Run("missing entry file", func(t *testing.T) {
		z := buildZip(t, map[string]string{"other.html": "ok"})
		if _, err := s.Stage(z, "index.html"); apperr.Status(err) != http.StatusBadRequest {
			t.Fatalf("status = %d, err=%v; want 400", apperr.Status(err), err)
		}
	})
	t.Run("entry path traversal", func(t *testing.T) {
		z := buildZip(t, map[string]string{"index.html": "ok"})
		if _, err := s.Stage(z, "../index.html"); apperr.Status(err) != http.StatusBadRequest {
			t.Fatalf("status = %d, err=%v; want 400", apperr.Status(err), err)
		}
	})
	t.Run("empty archive bytes", func(t *testing.T) {
		if _, err := s.Stage(nil, "index.html"); apperr.Status(err) != http.StatusBadRequest {
			t.Fatalf("status = %d, err=%v; want 400", apperr.Status(err), err)
		}
	})
	t.Run("corrupt archive bytes", func(t *testing.T) {
		if _, err := s.Stage([]byte("PK\x03\x04broken"), "index.html"); apperr.Status(err) != http.StatusBadRequest {
			t.Fatalf("status = %d, err=%v; want 400", apperr.Status(err), err)
		}
	})
	t.Run("oversized compressed archive", func(t *testing.T) {
		big := make([]byte, artifacts.MaxZipBytes+1)
		if _, err := s.Stage(big, "index.html"); apperr.Status(err) != http.StatusBadRequest {
			t.Fatalf("status = %d, err=%v; want 400", apperr.Status(err), err)
		}
	})
	t.Run("oversized single uncompressed file", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, err := zw.Create("index.html")
		if err != nil {
			t.Fatal(err)
		}
		chunk := make([]byte, 5<<20) // 5 MiB of zeros compresses tiny.
		for i := 0; i < (artifacts.MaxFileBytes>>20)/5+1; i++ {
			if _, err := w.Write(chunk); err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		if int64(buf.Len()) >= artifacts.MaxZipBytes {
			t.Fatalf("compressed zip unexpectedly large: %d", buf.Len())
		}
		if _, err := s.Stage(buf.Bytes(), "index.html"); apperr.Status(err) != http.StatusBadRequest {
			t.Fatalf("status = %d, err=%v; want 400 for oversized uncompressed entry", apperr.Status(err), err)
		}
	})
	t.Run("too many files", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for i := 0; i <= artifacts.MaxFiles; i++ {
			name := "index.html"
			if i > 0 {
				name = "f" + strconv.Itoa(i) + ".txt"
			}
			if _, err := zw.Create(name); err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Stage(buf.Bytes(), "index.html"); apperr.Status(err) != http.StatusBadRequest {
			t.Fatalf("status = %d, err=%v; want 400 for >MaxFiles", apperr.Status(err), err)
		}
	})

	if n := len(stagingEntries(t, root)); n != 0 {
		t.Fatalf("failed Stage calls leaked %d staging directories", n)
	}
}

func TestDisallowedExtensionsAndServeFile(t *testing.T) {
	s, _ := newArtStore(t)

	allowed := []string{"index.html", "app.JS", "style.css", "data.json", "pic.png", "logo.svg", "font.woff2", "file.md"}
	for _, name := range allowed {
		if !artifacts.AllowedExtension(name) {
			t.Errorf("AllowedExtension(%q) = false; want true", name)
		}
	}
	disallowed := []string{"shell.exe", "archive.zip", "script.sh", "data.yaml", "noext", "x.dll", "page.html.exe"}
	for _, name := range disallowed {
		if artifacts.AllowedExtension(name) {
			t.Errorf("AllowedExtension(%q) = true; want false", name)
		}
	}

	// Stage keeps non-previewable files in the package, but ServeFile refuses to render them inline.
	z := buildZip(t, map[string]string{
		"index.html":  "<h1>ok</h1>",
		"payload.exe": "MZ-binary",
	})
	st, err := s.Stage(z, "index.html")
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	defer st.Discard()
	if err := st.Commit("art_ext", 1); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	pExe, err := s.FilePath("art_ext", 1, "payload.exe")
	if err != nil {
		t.Fatalf("FilePath exe: %v", err)
	}
	rec := httptest.NewRecorder()
	srvReq := httptest.NewRequest(http.MethodGet, "/a/art_ext/1/tok/payload.exe", nil)
	artifacts.ServeFile(rec, srvReq, pExe)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("ServeFile on .exe status = %d; want 403 (body=%q)", rec.Code, rec.Body.String())
	}

	pHTML, err := s.FilePath("art_ext", 1, "index.html")
	if err != nil {
		t.Fatalf("FilePath html: %v", err)
	}
	rec = httptest.NewRecorder()
	artifacts.ServeFile(rec, httptest.NewRequest(http.MethodGet, "/a/art_ext/1/tok/index.html", nil), pHTML)
	if rec.Code != http.StatusOK || rec.Body.String() != "<h1>ok</h1>" {
		t.Fatalf("ServeFile html = status %d body %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("ServeFile Content-Type = %q; want text/html", ct)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("ServeFile missing security headers: %v", rec.Header())
	}

	// Non-GET/HEAD methods are rejected with 405.
	rec = httptest.NewRecorder()
	artifacts.ServeFile(rec, httptest.NewRequest(http.MethodPost, "/a/art_ext/1/tok/index.html", nil), pHTML)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("ServeFile POST status = %d; want 405", rec.Code)
	}
}

func TestRenderTokenSignVerify(t *testing.T) {
	s1, _ := newArtStore(t)
	s2, err := artifacts.NewStore(t.TempDir(), []byte("different-secret-different-secret"))
	if err != nil {
		t.Fatalf("NewStore s2: %v", err)
	}

	future := time.Now().Add(time.Hour)
	tok := s1.Token("art_1", 1, future)
	if !s1.VerifyToken("art_1", 1, tok) {
		t.Fatal("fresh token should verify")
	}
	if s1.Token("art_1", 1, future) != tok {
		t.Fatal("Token should be deterministic for identical inputs")
	}
	if s1.Token("art_1", 2, future) == tok {
		t.Fatal("different versions should produce different tokens")
	}

	if s1.VerifyToken("art_2", 1, tok) {
		t.Error("token accepted for wrong artifact ID")
	}
	if s1.VerifyToken("art_1", 2, tok) {
		t.Error("token accepted for wrong version")
	}
	if s2.VerifyToken("art_1", 1, tok) {
		t.Error("token accepted by store with different secret")
	}
	if s1.VerifyToken("art_1", 1, tok+"x") {
		t.Error("tampered signature suffix accepted")
	}

	// Flip one character in the signature portion.
	parts := strings.SplitN(tok, ".", 2)
	repl := byte('A')
	if parts[1][0] == 'A' {
		repl = 'B'
	}
	tampered := parts[0] + "." + string(repl) + parts[1][1:]
	if s1.VerifyToken("art_1", 1, tampered) {
		t.Error("tampered signature accepted")
	}

	for _, bad := range []string{"", "nodot", ".", "notanumber." + parts[1], "." + parts[1]} {
		if s1.VerifyToken("art_1", 1, bad) {
			t.Errorf("malformed token %q accepted", bad)
		}
	}

	for _, offset := range []time.Duration{-time.Second, -time.Minute, -time.Hour, -24 * time.Hour} {
		expired := s1.Token("art_1", 1, time.Now().Add(offset))
		if s1.VerifyToken("art_1", 1, expired) {
			t.Errorf("expired token (offset %v) accepted", offset)
		}
		// Expiry is signed too: changing the exp segment invalidates the signature even if in the future.
		futureExpTok := s1.Token("art_1", 1, time.Now().Add(2*time.Hour))
		futureParts := strings.SplitN(futureExpTok, ".", 2)
		expParts := strings.SplitN(expired, ".", 2)
		spliced := expParts[0] + "." + futureParts[1]
		if s1.VerifyToken("art_1", 1, spliced) {
			t.Error("token with swapped expiry segment accepted")
		}
	}

	// Same artifact & version across two stores with the same secret verify each other.
	s3, err := artifacts.NewStore(t.TempDir(), []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if !s3.VerifyToken("art_1", 1, tok) {
		t.Error("token not accepted by store sharing the same secret")
	}
}
