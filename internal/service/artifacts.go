package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/artifacts"
	"dev-assistant/internal/store"
)

// RenderTTL is how long a signed render URL stays valid.
const RenderTTL = 7 * 24 * time.Hour

var kindPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// ArtifactDTO is the JSON shape of an artifact.
type ArtifactDTO struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Kind      string `json:"kind"`
	// Name is the effective title: the artifact's own name, or the project
	// name when the artifact has none.
	Name string `json:"name"`
	// OwnName is the name stored on the artifact; empty means it inherits.
	OwnName           string     `json:"own_name"`
	Description       string     `json:"description"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	LatestVersion     *int       `json:"latest_version"`
	LatestPublishedAt *time.Time `json:"latest_published_at"`
	VersionCount      int        `json:"version_count"`
}

// ArtifactVersionDTO is the JSON shape of one package version.
type ArtifactVersionDTO struct {
	Version     int              `json:"version"`
	Note        string           `json:"note"`
	Entry       string           `json:"entry"`
	ZipSize     int64            `json:"zip_size"`
	FileCount   int              `json:"file_count"`
	PublishedBy string           `json:"published_by"`
	PublishedAt time.Time        `json:"published_at"`
	Files       []artifacts.File `json:"files"`
}

// ArtifactView is an artifact with all of its versions, newest first.
type ArtifactView struct {
	Artifact ArtifactDTO          `json:"artifact"`
	Versions []ArtifactVersionDTO `json:"versions"`
}

// ArtifactSource says where the zip package comes from. Exactly one field must
// be set.
type ArtifactSource struct {
	FilePath      string `json:"file_path,omitempty"`
	URL           string `json:"url,omitempty"`
	ContentBase64 string `json:"content_base64,omitempty"`
}

// PublishArtifactInput is the upload payload of the agent.
type PublishArtifactInput struct {
	ProjectID   string         `json:"project_id"`
	Name        string         `json:"name"`
	Kind        string         `json:"kind,omitempty"`
	Description string         `json:"description,omitempty"`
	Note        string         `json:"note,omitempty"`
	Entry       string         `json:"entry,omitempty"`
	Source      ArtifactSource `json:"source"`

	// PublishedBy is "agent" or "user".
	PublishedBy string `json:"-"`
	// Base is the public origin used to build absolute render URLs.
	Base string `json:"-"`
}

// PublishArtifactResult describes a stored package.
type PublishArtifactResult struct {
	Artifact        ArtifactDTO        `json:"artifact"`
	Version         ArtifactVersionDTO `json:"version"`
	RenderURL       string             `json:"render_url"`
	RenderExpiresAt time.Time          `json:"render_expires_at"`
	Created         bool               `json:"created"`
}

func artifactDTO(a store.Artifact, latest *store.ArtifactVersion, count int, projectName string) ArtifactDTO {
	dto := ArtifactDTO{
		ID: a.ID, ProjectID: a.ProjectID, Kind: a.Kind,
		Name: effectiveTitle(a.Name, projectName), OwnName: a.Name, Description: a.Description,
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt, VersionCount: count,
	}
	if latest != nil {
		v, t := latest.Version, latest.PublishedAt
		dto.LatestVersion, dto.LatestPublishedAt = &v, &t
	}
	return dto
}

func artifactVersionDTO(v store.ArtifactVersion) ArtifactVersionDTO {
	var m artifacts.Manifest
	_ = json.Unmarshal([]byte(v.ManifestJSON), &m)
	if m.Files == nil {
		m.Files = []artifacts.File{}
	}
	return ArtifactVersionDTO{
		Version: v.Version, Note: v.Note, Entry: v.Entry, ZipSize: v.ZipSize,
		FileCount: v.FileCount, PublishedBy: v.PublishedBy, PublishedAt: v.PublishedAt, Files: m.Files,
	}
}

func (s *Service) listArtifacts(ctx context.Context, c *store.Conn, projectID string) ([]ArtifactDTO, error) {
	p, err := mustGetProject(ctx, c, projectID)
	if err != nil {
		return nil, err
	}
	list, err := c.ListArtifacts(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]ArtifactDTO, 0, len(list))
	for i := range list {
		latest, err := c.LatestArtifactVersion(ctx, list[i].ID)
		if err != nil {
			return nil, err
		}
		n, err := c.CountArtifactVersions(ctx, list[i].ID)
		if err != nil {
			return nil, err
		}
		out = append(out, artifactDTO(list[i], latest, n, p.Name))
	}
	return out, nil
}

// ListArtifacts returns the artifacts of a project.
func (s *Service) ListArtifacts(ctx context.Context, projectID string) ([]ArtifactDTO, error) {
	c := s.st.C()
	if err := s.requireProject(ctx, projectID); err != nil {
		return nil, err
	}
	return s.listArtifacts(ctx, c, projectID)
}

// GetArtifact returns an artifact with its versions.
func (s *Service) GetArtifact(ctx context.Context, id string) (*ArtifactView, error) {
	c := s.st.C()
	a, err := mustGetArtifact(ctx, c, id)
	if err != nil {
		return nil, err
	}
	p, err := mustGetProject(ctx, c, a.ProjectID)
	if err != nil {
		return nil, err
	}
	versions, err := c.ListArtifactVersions(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &ArtifactView{Versions: make([]ArtifactVersionDTO, 0, len(versions))}
	var latest *store.ArtifactVersion
	if len(versions) > 0 {
		latest = &versions[0]
	}
	for _, v := range versions {
		out.Versions = append(out.Versions, artifactVersionDTO(v))
	}
	out.Artifact = artifactDTO(*a, latest, len(versions), p.Name)
	return out, nil
}

// DeleteArtifact removes an artifact with all of its versions and their files.
// It is used by the owner and by a read-write collaboration link that covers
// the artifact.
func (s *Service) DeleteArtifact(ctx context.Context, id string) error {
	if s.arts == nil {
		return apperr.Internal(errors.New("产物存储未初始化"))
	}
	var zips []string
	err := s.st.WithTx(ctx, func(c *store.Conn) error {
		a, err := mustGetArtifact(ctx, c, id)
		if err != nil {
			return err
		}
		if zips, err = c.ArtifactZipPaths(ctx, id); err != nil {
			return err
		}
		if err := c.DeleteArtifact(ctx, id); err != nil {
			return err
		}
		return c.TouchProject(ctx, a.ProjectID, s.now())
	})
	if err != nil {
		return err
	}
	for _, path := range zips {
		s.arts.RemoveZip(path)
	}
	s.arts.RemoveArtifact(id)
	return nil
}

// ArtifactInput is the rename payload. An empty name makes the artifact
// inherit the project title.
type ArtifactInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// UpdateArtifact changes the title and description of an artifact. An empty
// name makes the artifact inherit the project title; another artifact of the
// same project and kind may not already use the new name, the empty one
// included, because the store keeps names unique per project and kind.
func (s *Service) UpdateArtifact(ctx context.Context, id string, in ArtifactInput) (*ArtifactDTO, error) {
	name, err := cleanText("产物名称", in.Name, 100, false)
	if err != nil {
		return nil, err
	}
	desc, err := cleanText("产物描述", in.Description, 2000, false)
	if err != nil {
		return nil, err
	}
	var out ArtifactDTO
	err = s.st.WithTx(ctx, func(c *store.Conn) error {
		a, err := mustGetArtifact(ctx, c, id)
		if err != nil {
			return err
		}
		p, err := mustGetProject(ctx, c, a.ProjectID)
		if err != nil {
			return err
		}
		if name != a.Name {
			other, err := c.FindArtifact(ctx, a.ProjectID, a.Kind, name)
			if err == nil && other.ID != a.ID {
				if name == "" {
					return apperr.Conflict("同一项目下已存在未命名的同类产物，请先为它设置标题")
				}
				return apperr.Conflict("同一项目下已存在同名的产物：%s", name)
			}
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
		}
		now := s.now()
		if err := c.UpdateArtifact(ctx, a.ID, name, desc, now); err != nil {
			return err
		}
		if err := c.TouchProject(ctx, a.ProjectID, now); err != nil {
			return err
		}
		a.Name, a.Description, a.UpdatedAt = name, desc, now
		latest, err := c.LatestArtifactVersion(ctx, a.ID)
		if err != nil {
			return err
		}
		n, err := c.CountArtifactVersions(ctx, a.ID)
		if err != nil {
			return err
		}
		out = artifactDTO(*a, latest, n, p.Name)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *Service) artifactVersion(ctx context.Context, id string, version int) (*store.ArtifactVersion, error) {
	c := s.st.C()
	if _, err := mustGetArtifact(ctx, c, id); err != nil {
		return nil, err
	}
	v, err := c.GetArtifactVersion(ctx, id, version)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.NotFound("产物版本不存在：v%d", version)
	}
	return v, err
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func (s *Service) renderPath(a *store.ArtifactVersion, exp time.Time) string {
	return "/a/" + a.ArtifactID + "/" + strconv.Itoa(a.Version) + "/" + s.arts.Token(a.ArtifactID, a.Version, exp) + "/" + escapePath(a.Entry)
}

// RenderURL returns a signed URL that renders one package version. base is the
// public origin; when empty a relative URL is returned.
func (s *Service) RenderURL(ctx context.Context, id string, version int, base string) (string, time.Time, error) {
	v, err := s.artifactVersion(ctx, id, version)
	if err != nil {
		return "", time.Time{}, err
	}
	exp := s.now().Add(RenderTTL)
	u := s.renderPath(v, exp)
	if base != "" {
		u = strings.TrimRight(base, "/") + u
	}
	return u, exp, nil
}

// DownloadZip returns the stored package path and the download file name.
func (s *Service) DownloadZip(ctx context.Context, id string, version int) (string, string, error) {
	c := s.st.C()
	a, err := mustGetArtifact(ctx, c, id)
	if err != nil {
		return "", "", err
	}
	if _, err := c.GetArtifactVersion(ctx, id, version); errors.Is(err, store.ErrNotFound) {
		return "", "", apperr.NotFound("产物版本不存在：v%d", version)
	} else if err != nil {
		return "", "", err
	}
	path := s.arts.ZipFile(id, version)
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return "", "", apperr.NotFound("产物文件缺失：v%d", version)
	}
	p, err := mustGetProject(ctx, c, a.ProjectID)
	if err != nil {
		return "", "", err
	}
	return path, effectiveTitle(a.Name, p.Name) + "-v" + strconv.Itoa(version) + ".zip", nil
}

// ServeRender serves a file of a package version for a signed render URL.
func (s *Service) ServeRender(w http.ResponseWriter, r *http.Request, id string, version int, token, rel string) error {
	if s.arts == nil {
		return apperr.Internal(errors.New("产物存储未初始化"))
	}
	if !s.arts.VerifyToken(id, version, token) {
		return apperr.Forbidden("渲染链接无效或已过期")
	}
	v, err := s.artifactVersion(reqContext(r), id, version)
	if err != nil {
		return err
	}
	if rel == "" {
		rel = v.Entry
	}
	path, err := s.arts.FilePath(id, version, rel)
	if err != nil {
		return err
	}
	artifacts.ServeFile(w, r, path)
	return nil
}

func reqContext(r *http.Request) context.Context {
	if r == nil {
		return context.Background()
	}
	return r.Context()
}

func (s *Service) rollbackArtifact(ctx context.Context, artifactID string, created bool) {
	if !created {
		return
	}
	_ = s.st.C().DeleteArtifact(ctx, artifactID)
	s.arts.RemoveArtifact(artifactID)
}

// PublishArtifact stores a new package version for an artifact, creating the
// artifact when it does not exist yet.
func (s *Service) PublishArtifact(ctx context.Context, in PublishArtifactInput) (*PublishArtifactResult, error) {
	if s.arts == nil {
		return nil, apperr.Internal(errors.New("产物存储未初始化"))
	}
	name, err := cleanText("产物名称", in.Name, 100, false)
	if err != nil {
		return nil, err
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "architecture"
	}
	if !kindPattern.MatchString(kind) {
		return nil, apperr.BadRequest("产物类型不合法：%q", kind)
	}
	desc, err := cleanText("产物描述", in.Description, 2000, false)
	if err != nil {
		return nil, err
	}
	note, err := cleanText("版本备注", in.Note, 2000, false)
	if err != nil {
		return nil, err
	}
	entry := strings.TrimSpace(in.Entry)
	if entry == "" {
		entry = "index.html"
	}
	by := in.PublishedBy
	if by == "" {
		by = "agent"
	}
	if by != "agent" && by != "user" {
		return nil, apperr.BadRequest("发布者不合法")
	}
	zipData, err := s.loadZip(in.Source)
	if err != nil {
		return nil, err
	}
	staged, err := s.arts.Stage(zipData, entry)
	if err != nil {
		return nil, err
	}
	defer staged.Discard()

	now := s.now()
	var art store.Artifact
	created := false
	version := 0
	var projectName string
	err = s.st.WithTx(ctx, func(c *store.Conn) error {
		p, err := mustGetProject(ctx, c, in.ProjectID)
		if err != nil {
			return err
		}
		projectName = p.Name
		existing, err := c.FindArtifact(ctx, in.ProjectID, kind, name)
		if errors.Is(err, store.ErrNotFound) {
			art = store.Artifact{
				ID: store.NewID("art"), ProjectID: in.ProjectID, Kind: kind, Name: name,
				Description: desc, CreatedAt: now, UpdatedAt: now,
			}
			if err := c.InsertArtifact(ctx, art); err != nil {
				return err
			}
			created = true
		} else if err != nil {
			return err
		} else {
			art = *existing
			if desc != "" && desc != art.Description {
				if err := c.UpdateArtifact(ctx, art.ID, art.Name, desc, now); err != nil {
					return err
				}
				art.Description, art.UpdatedAt = desc, now
			}
		}
		var err2 error
		version, err2 = c.NextArtifactVersion(ctx, art.ID)
		return err2
	})
	if err != nil {
		return nil, err
	}
	if err := staged.Commit(art.ID, version); err != nil {
		s.rollbackArtifact(ctx, art.ID, created)
		return nil, err
	}
	manifest, err := json.Marshal(staged.Manifest)
	if err != nil {
		s.arts.RemoveVersion(art.ID, version)
		s.rollbackArtifact(ctx, art.ID, created)
		return nil, apperr.Internal(err)
	}
	ver := store.ArtifactVersion{
		ID: store.NewID("ver"), ArtifactID: art.ID, Version: version, Note: note,
		Entry: staged.Entry, ZipPath: s.arts.ZipFile(art.ID, version), ZipSize: staged.ZipSize,
		FileCount: len(staged.Manifest.Files), ManifestJSON: string(manifest),
		PublishedBy: by, PublishedAt: now,
	}
	err = s.st.WithTx(ctx, func(c *store.Conn) error {
		if err := c.InsertArtifactVersion(ctx, ver); err != nil {
			return err
		}
		return c.TouchArtifact(ctx, art.ID, now)
	})
	if err != nil {
		s.arts.RemoveVersion(art.ID, version)
		s.rollbackArtifact(ctx, art.ID, created)
		return nil, err
	}
	art.UpdatedAt = now
	exp := now.Add(RenderTTL)
	renderURL := s.renderPath(&ver, exp)
	if in.Base != "" {
		renderURL = strings.TrimRight(in.Base, "/") + renderURL
	}
	return &PublishArtifactResult{
		Artifact:        artifactDTO(art, &ver, version, projectName),
		Version:         artifactVersionDTO(ver),
		RenderURL:       renderURL,
		RenderExpiresAt: exp,
		Created:         created,
	}, nil
}

// loadZip reads the package bytes from exactly one source.
func (s *Service) loadZip(src ArtifactSource) ([]byte, error) {
	set := 0
	for _, v := range []string{src.FilePath, src.URL, src.ContentBase64} {
		if strings.TrimSpace(v) != "" {
			set++
		}
	}
	if set != 1 {
		return nil, apperr.BadRequest("source 必须且只能提供 file_path、url、content_base64 之一")
	}
	switch {
	case strings.TrimSpace(src.ContentBase64) != "":
		raw := strings.TrimSpace(src.ContentBase64)
		data, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			data, err = base64.RawStdEncoding.DecodeString(raw)
		}
		if err != nil {
			return nil, apperr.BadRequest("content_base64 不是合法的 Base64")
		}
		if len(data) == 0 {
			return nil, apperr.BadRequest("压缩包为空")
		}
		if int64(len(data)) > artifacts.MaxZipBytes {
			return nil, apperr.BadRequest("压缩包超过 %d MB", artifacts.MaxZipBytes>>20)
		}
		return data, nil
	case strings.TrimSpace(src.FilePath) != "":
		return s.readLocalFile(strings.TrimSpace(src.FilePath))
	default:
		return s.fetchURL(strings.TrimSpace(src.URL))
	}
}

func withinRoots(real string, roots []string) bool {
	for _, root := range roots {
		rootReal, err := filepath.EvalSymlinks(root)
		if err != nil {
			rootReal = filepath.Clean(root)
		}
		if real == rootReal || strings.HasPrefix(real, rootReal+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

// readLocalFile reads a zip from the allowed upload roots. Relative paths are
// resolved against each root; symlinks may not escape the roots.
func (s *Service) readLocalFile(p string) ([]byte, error) {
	roots := s.cfg.AllowedUploadRoots
	if len(roots) == 0 {
		return nil, apperr.Forbidden("服务器未配置允许上传的目录")
	}
	var candidates []string
	if filepath.IsAbs(p) {
		candidates = []string{filepath.Clean(p)}
	} else {
		for _, root := range roots {
			candidates = append(candidates, filepath.Join(root, p))
		}
	}
	for _, cand := range candidates {
		real, err := filepath.EvalSymlinks(cand)
		if err != nil {
			continue
		}
		if !withinRoots(real, roots) {
			continue
		}
		info, err := os.Stat(real)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.Size() > artifacts.MaxZipBytes {
			return nil, apperr.BadRequest("文件超过 %d MB", artifacts.MaxZipBytes>>20)
		}
		data, err := os.ReadFile(real)
		if err != nil {
			return nil, apperr.BadRequest("无法读取文件：%v", err)
		}
		return data, nil
	}
	if filepath.IsAbs(p) {
		return nil, apperr.Forbidden("文件不在允许的目录内：%s", p)
	}
	return nil, apperr.BadRequest("文件不存在或不在允许的目录内：%s", p)
}

// blockedIP reports whether an address must not be fetched from the server.
func blockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		// 100.64.0.0/10 carrier-grade NAT and 0.0.0.0/8.
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return true
		}
		if v4[0] == 0 {
			return true
		}
		return false
	}
	// fc00::/7 unique local addresses.
	return len(ip) == net.IPv6len && ip[0]&0xfe == 0xfc
}

// fetchURL downloads a zip over HTTP(S). Private and loopback addresses are
// refused unless AllowPrivateFetch is set.
func (s *Service) fetchURL(raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, apperr.BadRequest("url 必须是 http 或 https 地址")
	}
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	if !s.cfg.AllowPrivateFetch {
		dialer.Control = func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return errors.New("地址不合法")
			}
			if blockedIP(net.ParseIP(host)) {
				return errors.New("目标地址不允许访问")
			}
			return nil
		}
	}
	client := &http.Client{
		Timeout:   2 * time.Minute,
		Transport: &http.Transport{DialContext: dialer.DialContext, ForceAttemptHTTP2: true},
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("重定向次数过多")
			}
			return nil
		},
	}
	resp, err := client.Get(raw)
	if err != nil {
		return nil, apperr.BadRequest("下载失败：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, apperr.BadRequest("下载失败：HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > artifacts.MaxZipBytes {
		return nil, apperr.BadRequest("压缩包超过 %d MB", artifacts.MaxZipBytes>>20)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, artifacts.MaxZipBytes+1))
	if err != nil {
		return nil, apperr.BadRequest("下载失败：%v", err)
	}
	if int64(len(data)) > artifacts.MaxZipBytes {
		return nil, apperr.BadRequest("压缩包超过 %d MB", artifacts.MaxZipBytes>>20)
	}
	if len(data) == 0 {
		return nil, apperr.BadRequest("下载到的压缩包为空")
	}
	return data, nil
}
