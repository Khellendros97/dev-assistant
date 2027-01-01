package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/store"
)

func shareTokenDTO(t store.ShareToken) TokenDTO {
	expires := t.ExpiresAt
	return TokenDTO{
		ID: t.ID, Name: t.Name, Prefix: t.TokenPrefix, CreatedAt: t.CreatedAt,
		LastUsedAt: t.LastUsedAt, ExpiresAt: &expires, RevokedAt: t.RevokedAt,
	}
}

// ListShareTokens returns the MCP tokens issued through a collaboration link,
// newest first.
func (s *Service) ListShareTokens(ctx context.Context, token string) ([]TokenDTO, error) {
	c := s.st.C()
	l, err := s.resolveShare(ctx, c, token)
	if err != nil {
		return nil, err
	}
	if l.Mode != store.ShareModeReadwrite {
		return nil, apperr.Forbidden("只有读写模式的协作链接可以获取 MCP 令牌")
	}
	list, err := c.ListShareTokens(ctx, l.ID)
	if err != nil {
		return nil, err
	}
	out := make([]TokenDTO, 0, len(list))
	for _, t := range list {
		out = append(out, shareTokenDTO(t))
	}
	return out, nil
}

// CreateShareToken issues an MCP token bound to a read-write collaboration
// link and returns it with its secret, which is only available here. The token
// stops working when the link expires or is revoked, and it can only reach
// what the link covers.
func (s *Service) CreateShareToken(ctx context.Context, token, name string) (*TokenDTO, string, error) {
	name, err := cleanTokenName(name)
	if err != nil {
		return nil, "", err
	}
	secret := "st_" + randomString(32)
	var dto TokenDTO
	err = s.st.WithTx(ctx, func(c *store.Conn) error {
		l, err := s.resolveShare(ctx, c, token)
		if err != nil {
			return err
		}
		if l.Mode != store.ShareModeReadwrite {
			return apperr.Forbidden("只有读写模式的协作链接可以获取 MCP 令牌")
		}
		list, err := c.ListShareTokens(ctx, l.ID)
		if err != nil {
			return err
		}
		now := s.now()
		active := 0
		for _, t := range list {
			if t.Name == name {
				return apperr.Conflict("令牌名称已存在：%s", name)
			}
			if t.RevokedAt == nil && t.ExpiresAt.After(now) {
				active++
			}
		}
		if active >= MaxShareTokens {
			return apperr.BadRequest("有效令牌已达上限 %d 个，请先吊销不再使用的令牌", MaxShareTokens)
		}
		t := store.ShareToken{
			ID: store.NewID("stk"), ShareID: l.ID, Name: name, TokenHash: sha256hex(secret),
			TokenPrefix: tokenPrefix(secret), CreatedAt: now, ExpiresAt: l.ExpiresAt,
		}
		if err := c.InsertShareToken(ctx, t); err != nil {
			return err
		}
		dto = shareTokenDTO(t)
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return &dto, secret, nil
}

// RevokeShareToken invalidates one MCP token issued through a collaboration
// link.
func (s *Service) RevokeShareToken(ctx context.Context, token, id string) error {
	return s.st.WithTx(ctx, func(c *store.Conn) error {
		l, err := s.resolveShare(ctx, c, token)
		if err != nil {
			return err
		}
		if l.Mode != store.ShareModeReadwrite {
			return apperr.Forbidden("只有读写模式的协作链接可以管理 MCP 令牌")
		}
		err = c.RevokeShareToken(ctx, l.ID, id, s.now())
		if errors.Is(err, store.ErrNotFound) {
			return apperr.NotFound("令牌不存在或已吊销：%s", id)
		}
		return err
	})
}

// MCPAccess is what an MCP client may reach with the token it presented.
type MCPAccess struct {
	// Token is the owner token; nil for a collaboration token.
	Token *store.Token
	// Link is the collaboration link a collaboration token is bound to; nil
	// for an owner token.
	Link *store.ShareLink
}

// Restricted reports whether the access is limited to a collaboration link.
func (a *MCPAccess) Restricted() bool {
	return a != nil && a.Link != nil
}

// VerifyMCPAccess checks a bearer token presented by an MCP client. It accepts
// the owner tokens and the tokens a collaborator obtained through a read-write
// collaboration link. A collaboration token is only valid while its token and
// its link are both alive and the link is still read-write.
func (s *Service) VerifyMCPAccess(ctx context.Context, presented string) (*MCPAccess, error) {
	presented = strings.TrimSpace(presented)
	if presented == "" {
		return nil, apperr.Unauthorized("缺少 MCP 令牌")
	}
	c := s.st.C()
	hash := sha256hex(presented)
	now := s.now()
	t, err := c.GetTokenByHash(ctx, hash)
	if err == nil {
		if t.RevokedAt != nil {
			return nil, apperr.Unauthorized("MCP 令牌已吊销")
		}
		if t.ExpiresAt != nil && !t.ExpiresAt.After(now) {
			return nil, apperr.Unauthorized("MCP 令牌已过期")
		}
		if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) > time.Minute {
			_ = c.TouchToken(ctx, t.ID, now)
		}
		return &MCPAccess{Token: t}, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	st, err := c.GetShareTokenByHash(ctx, hash)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.Unauthorized("MCP 令牌无效")
	}
	if err != nil {
		return nil, err
	}
	if st.RevokedAt != nil {
		return nil, apperr.Unauthorized("MCP 令牌已吊销")
	}
	if !st.ExpiresAt.After(now) {
		return nil, apperr.Unauthorized("MCP 令牌已过期")
	}
	l, err := c.GetShareLink(ctx, st.ShareID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.Unauthorized("MCP 令牌无效")
	}
	if err != nil {
		return nil, err
	}
	if l.RevokedAt != nil {
		return nil, apperr.Unauthorized("协作链接已被吊销，令牌失效")
	}
	if !l.ExpiresAt.After(now) {
		return nil, apperr.Unauthorized("协作链接已过期，令牌失效")
	}
	if l.Mode != store.ShareModeReadwrite {
		return nil, apperr.Unauthorized("协作链接不是读写模式，令牌失效")
	}
	if st.LastUsedAt == nil || now.Sub(*st.LastUsedAt) > time.Minute {
		_ = c.TouchShareToken(ctx, st.ID, now)
	}
	return &MCPAccess{Link: l}, nil
}
