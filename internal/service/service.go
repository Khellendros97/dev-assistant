// Package service implements the business logic shared by the REST API and
// the MCP server.
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/artifacts"
	"dev-assistant/internal/config"
	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/store"
)

// Service is the application facade.
type Service struct {
	st   *store.Store
	arts *artifacts.Store
	cfg  config.Config
	now  func() time.Time
}

// New builds the service. arts may be nil until SetArtifacts is called.
func New(st *store.Store, arts *artifacts.Store, cfg config.Config) *Service {
	return &Service{st: st, arts: arts, cfg: cfg, now: time.Now}
}

// SetArtifacts attaches the artifact storage, which needs the signing secret
// created during bootstrap.
func (s *Service) SetArtifacts(arts *artifacts.Store) { s.arts = arts }

// Config exposes the runtime settings.
func (s *Service) Config() config.Config { return s.cfg }

// DraftConflict reports that the draft changed since the client's base revision.
type DraftConflict struct{ DraftRev int }

func (e *DraftConflict) Error() string { return "导图已被其他方修改" }

// VersionString formats a map version.
func VersionString(major, minor int) string { return fmt.Sprintf("v%d.%d", major, minor) }

// Version is a parsed version reference.
type Version struct {
	Major int
	Minor int
}

// ParseVersion accepts "1.0", "v1.0" and bare minor numbers such as "1".
func ParseVersion(s string) (Version, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return Version{}, apperr.BadRequest("版本号不能为空")
	}
	major, minor := 0, 0
	if a, b, ok := strings.Cut(s, "."); ok {
		var err error
		if major, err = strconv.Atoi(a); err != nil {
			return Version{}, apperr.BadRequest("版本号格式不正确：%q", s)
		}
		if minor, err = strconv.Atoi(b); err != nil {
			return Version{}, apperr.BadRequest("版本号格式不正确：%q", s)
		}
	} else {
		var err error
		if minor, err = strconv.Atoi(s); err != nil {
			return Version{}, apperr.BadRequest("版本号格式不正确：%q", s)
		}
	}
	if major < 0 || minor < 0 {
		return Version{}, apperr.BadRequest("版本号格式不正确：%q", s)
	}
	return Version{Major: major, Minor: minor}, nil
}

func parseTree(s string) (*mindmap.Tree, error) {
	var t mindmap.Tree
	if err := json.Unmarshal([]byte(s), &t); err != nil {
		return nil, apperr.Internal(fmt.Errorf("导图数据损坏：%w", err))
	}
	if t.Root == nil {
		return nil, apperr.Internal(errors.New("导图数据缺少根节点"))
	}
	return &t, nil
}

func marshalTree(t *mindmap.Tree) (string, error) {
	data, err := json.Marshal(t)
	if err != nil {
		return "", apperr.Internal(err)
	}
	return string(data), nil
}

func parseDiff(s string) mindmap.Diff {
	d := mindmap.Diff{Changes: []mindmap.Change{}}
	_ = json.Unmarshal([]byte(s), &d)
	if d.Changes == nil {
		d.Changes = []mindmap.Change{}
	}
	return d
}

func cleanText(name, s string, max int, required bool) (string, error) {
	s = strings.TrimSpace(s)
	if strings.ContainsRune(s, 0) {
		return "", apperr.BadRequest("%s包含非法字符", name)
	}
	if required && s == "" {
		return "", apperr.BadRequest("%s不能为空", name)
	}
	if len([]rune(s)) > max {
		return "", apperr.BadRequest("%s不能超过 %d 个字符", name, max)
	}
	return s, nil
}

// BaseURL returns the public origin of the server for the given request.
func (s *Service) BaseURL(r *http.Request) string {
	if s.cfg.PublicURL != "" {
		return s.cfg.PublicURL
	}
	if r == nil {
		return ""
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if p := firstForwarded(r.Header.Get("X-Forwarded-Proto")); p == "http" || p == "https" {
		scheme = p
	}
	host := r.Host
	if h := firstForwarded(r.Header.Get("X-Forwarded-Host")); isHost(h) {
		host = h
	}
	if !isHost(host) {
		return ""
	}
	return scheme + "://" + host
}

// firstForwarded returns the first value of a comma-separated forwarded header.
func firstForwarded(v string) string {
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

// isHost reports whether h is a plain host[:port] without scheme, path or any
// other character that could turn a generated link into a different target.
func isHost(h string) bool {
	if h == "" || len(h) > 255 {
		return false
	}
	for _, c := range h {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.' || c == '-' || c == ':' || c == '[' || c == ']' || c == '_':
		default:
			return false
		}
	}
	return true
}

// ToolInfo describes one MCP tool for the settings page.
type ToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// RevisionDTO is the JSON shape of a published version.
type RevisionDTO struct {
	MapID       string           `json:"map_id"`
	Minor       int              `json:"minor"`
	Version     string           `json:"version"`
	PublishedBy string           `json:"published_by"`
	PublishedAt time.Time        `json:"published_at"`
	Note        string           `json:"note"`
	AckedAt     *time.Time       `json:"acked_at"`
	ChangelogMD string           `json:"changelog_md,omitempty"`
	Changes     []mindmap.Change `json:"changes,omitempty"`
	Summary     mindmap.Summary  `json:"summary"`
}

func revisionDTO(major int, r store.Revision, full bool) RevisionDTO {
	d := parseDiff(r.ChangesJSON)
	dto := RevisionDTO{
		MapID: r.MapID, Minor: r.Minor, Version: VersionString(major, r.Minor),
		PublishedBy: r.PublishedBy, PublishedAt: r.PublishedAt, Note: r.Note, AckedAt: r.AckedAt,
		Summary: d.Summary,
	}
	if full {
		dto.ChangelogMD = r.ChangelogMD
		dto.Changes = d.Changes
	}
	return dto
}

func mustGetProject(ctx context.Context, c *store.Conn, id string) (*store.Project, error) {
	p, err := c.GetProject(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.NotFound("项目不存在：%s", id)
	}
	return p, err
}

func mustGetMap(ctx context.Context, c *store.Conn, id string) (*store.Map, error) {
	m, err := c.GetMap(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.NotFound("导图不存在：%s", id)
	}
	return m, err
}

func mustGetArtifact(ctx context.Context, c *store.Conn, id string) (*store.Artifact, error) {
	a, err := c.GetArtifact(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.NotFound("产物不存在：%s", id)
	}
	return a, err
}
