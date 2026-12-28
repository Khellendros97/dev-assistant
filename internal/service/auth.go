package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/bcrypt"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/store"
)

const (
	settingPasswordHash = "password_hash"
	settingHMACSecret   = "hmac_secret"

	// SessionTTL is how long a browser login stays valid.
	SessionTTL = 30 * 24 * time.Hour
	// MaxActiveTokens bounds the number of usable MCP tokens.
	MaxActiveTokens = 20
	// MaxTokenDays bounds the optional expiry of an MCP token.
	MaxTokenDays = 3650
	// MinPasswordLen is the minimum length of the login password.
	MinPasswordLen = 8
)

// Bootstrap carries the secrets created on first start.
type Bootstrap struct {
	// Secret signs the artifact render URLs.
	Secret []byte
	// Password is the plain login password when it was created in this run.
	Password string
	// Token is the plain MCP token when it was created in this run.
	Token string
}

// Credentials is the content of the credentials file written on first start.
type Credentials struct {
	Password    string `json:"password,omitempty"`
	MCPToken    string `json:"mcp_token,omitempty"`
	MCPEndpoint string `json:"mcp_endpoint"`
	Note        string `json:"note"`
}

func randomString(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

const passwordAlphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func randomPassword() string {
	out := make([]byte, 16)
	for i := range out {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(passwordAlphabet))))
		if err != nil {
			panic(err)
		}
		out[i] = passwordAlphabet[n.Int64()]
	}
	return string(out)
}

func sha256hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func tokenPrefix(secret string) string {
	if len(secret) <= 11 {
		return secret
	}
	return secret[:11]
}

// Bootstrap creates the signing secret, the login password and the first MCP
// token when they do not exist yet. It is safe to call on every start.
func (s *Service) Bootstrap(ctx context.Context) (Bootstrap, error) {
	var b Bootstrap
	err := s.st.WithTx(ctx, func(c *store.Conn) error {
		v, ok, err := c.GetSetting(ctx, settingHMACSecret)
		if err != nil {
			return err
		}
		if ok {
			raw, err := hex.DecodeString(v)
			if err != nil || len(raw) < 32 {
				return apperr.Internal(errors.New("签名密钥已损坏，请备份并删除 data 目录中的数据库后重试"))
			}
			b.Secret = raw
		} else {
			raw := make([]byte, 32)
			if _, err := rand.Read(raw); err != nil {
				return err
			}
			if err := c.SetSetting(ctx, settingHMACSecret, hex.EncodeToString(raw)); err != nil {
				return err
			}
			b.Secret = raw
		}

		_, ok, err = c.GetSetting(ctx, settingPasswordHash)
		if err != nil {
			return err
		}
		if !ok {
			pw := s.cfg.Password
			if pw == "" {
				pw = randomPassword()
			}
			if len([]rune(pw)) < MinPasswordLen {
				return apperr.Internal(errors.New("DEV_ASSISTANT_PASSWORD 至少需要 8 个字符"))
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
			if err != nil {
				return err
			}
			if err := c.SetSetting(ctx, settingPasswordHash, string(hash)); err != nil {
				return err
			}
			b.Password = pw
		}

		n, err := c.CountTokens(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			secret := s.cfg.MCPToken
			if secret == "" {
				secret = "da_" + randomString(32)
			}
			if len(secret) < 12 {
				return apperr.Internal(errors.New("DEV_ASSISTANT_MCP_TOKEN 至少需要 12 个字符"))
			}
			now := s.now()
			if err := c.InsertToken(ctx, store.Token{
				ID: store.NewID("tok"), Name: "default", TokenHash: sha256hex(secret),
				TokenPrefix: tokenPrefix(secret), CreatedAt: now,
			}); err != nil {
				return err
			}
			b.Token = secret
		}
		return nil
	})
	if err != nil {
		return b, err
	}
	if b.Password != "" || b.Token != "" {
		s.writeCredentials(b)
	}
	return b, nil
}

// DefaultEndpoint returns the MCP endpoint used when no request is available.
func (s *Service) DefaultEndpoint() string {
	base := s.cfg.PublicURL
	if base == "" {
		host := s.cfg.Addr
		if strings.HasPrefix(host, "0.0.0.0:") || strings.HasPrefix(host, ":") {
			host = "127.0.0.1:" + strings.TrimPrefix(strings.TrimPrefix(host, "0.0.0.0:"), ":")
		}
		base = "http://" + host
	}
	return strings.TrimRight(base, "/") + "/mcp"
}

func (s *Service) writeCredentials(b Bootstrap) {
	creds := Credentials{
		Password:    b.Password,
		MCPToken:    b.Token,
		MCPEndpoint: s.DefaultEndpoint(),
		Note:        "首次启动自动生成，请妥善保存。口令可在网页中修改；MCP 令牌可在网页中吊销后重新创建。",
	}
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return
	}
	path := s.cfg.CredentialsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		log.Printf("无法创建数据目录：%v", err)
		return
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		log.Printf("无法写入凭据文件 %s：%v", path, err)
	}
}

func (s *Service) passwordHash(ctx context.Context) (string, error) {
	hash, ok, err := s.st.C().GetSetting(ctx, settingPasswordHash)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", apperr.Internal(errors.New("尚未初始化登录口令"))
	}
	return hash, nil
}

// Login verifies the password and creates a session. It returns the session
// token and its expiry.
func (s *Service) Login(ctx context.Context, password string) (string, time.Time, error) {
	hash, err := s.passwordHash(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", time.Time{}, apperr.Unauthorized("口令错误")
	}
	now := s.now()
	token := randomString(32)
	expires := now.Add(SessionTTL)
	c := s.st.C()
	if err := c.InsertSession(ctx, store.Session{TokenHash: sha256hex(token), CreatedAt: now, ExpiresAt: expires}); err != nil {
		return "", time.Time{}, err
	}
	if _, err := c.DeleteExpiredSessions(ctx); err != nil {
		log.Printf("清理过期会话失败：%v", err)
	}
	return token, expires, nil
}

// Authenticate reports whether a session token is valid.
func (s *Service) Authenticate(ctx context.Context, token string) bool {
	if token == "" {
		return false
	}
	c := s.st.C()
	sess, err := c.GetSession(ctx, sha256hex(token))
	if err != nil {
		return false
	}
	if !sess.ExpiresAt.After(s.now()) {
		_ = c.DeleteSession(ctx, sess.TokenHash)
		return false
	}
	return true
}

// Logout removes a session.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.st.C().DeleteSession(ctx, sha256hex(token))
}

// ChangePassword replaces the login password.
func (s *Service) ChangePassword(ctx context.Context, current, next string) error {
	hash, err := s.passwordHash(ctx)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(current)) != nil {
		return apperr.Unauthorized("当前口令错误")
	}
	if n := len([]rune(next)); n < MinPasswordLen {
		return apperr.BadRequest("新口令至少需要 %d 个字符", MinPasswordLen)
	} else if n > 128 {
		return apperr.BadRequest("新口令不能超过 128 个字符")
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(next), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.st.C().SetSetting(ctx, settingPasswordHash, string(newHash))
}

// TokenDTO is the JSON shape of an MCP token. The secret is never included.
type TokenDTO struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

func tokenDTO(t store.Token) TokenDTO {
	return TokenDTO{
		ID: t.ID, Name: t.Name, Prefix: t.TokenPrefix, CreatedAt: t.CreatedAt,
		LastUsedAt: t.LastUsedAt, ExpiresAt: t.ExpiresAt, RevokedAt: t.RevokedAt,
	}
}

func activeToken(t store.Token, now time.Time) bool {
	if t.RevokedAt != nil {
		return false
	}
	return t.ExpiresAt == nil || t.ExpiresAt.After(now)
}

// ListTokens returns every token, newest first.
func (s *Service) ListTokens(ctx context.Context) ([]TokenDTO, error) {
	tokens, err := s.st.C().ListTokens(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]TokenDTO, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, tokenDTO(t))
	}
	return out, nil
}

// CreateToken issues a new MCP token and returns it together with its secret,
// which is only available at creation time.
func (s *Service) CreateToken(ctx context.Context, name string, expiresInDays *int) (*TokenDTO, string, error) {
	name, err := cleanTokenName(name)
	if err != nil {
		return nil, "", err
	}
	var expires *time.Time
	if expiresInDays != nil {
		if *expiresInDays < 1 || *expiresInDays > MaxTokenDays {
			return nil, "", apperr.BadRequest("有效期必须在 1 到 %d 天之间", MaxTokenDays)
		}
		e := s.now().AddDate(0, 0, *expiresInDays)
		expires = &e
	}
	secret := "da_" + randomString(32)
	var dto TokenDTO
	err = s.st.WithTx(ctx, func(c *store.Conn) error {
		_, err := c.GetTokenByName(ctx, name)
		if err == nil {
			return apperr.Conflict("令牌名称已存在：%s", name)
		}
		if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		tokens, err := c.ListTokens(ctx)
		if err != nil {
			return err
		}
		now := s.now()
		active := 0
		for _, t := range tokens {
			if activeToken(t, now) {
				active++
			}
		}
		if active >= MaxActiveTokens {
			return apperr.BadRequest("有效令牌已达上限 %d 个，请先吊销不再使用的令牌", MaxActiveTokens)
		}
		t := store.Token{
			ID: store.NewID("tok"), Name: name, TokenHash: sha256hex(secret),
			TokenPrefix: tokenPrefix(secret), CreatedAt: now, ExpiresAt: expires,
		}
		if err := c.InsertToken(ctx, t); err != nil {
			return err
		}
		dto = tokenDTO(t)
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return &dto, secret, nil
}

func cleanTokenName(name string) (string, error) {
	name, err := cleanText("令牌名称", name, 64, true)
	if err != nil {
		return "", err
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", apperr.BadRequest("令牌名称不能包含控制字符")
		}
	}
	return name, nil
}

// RevokeToken invalidates a token while keeping its record.
func (s *Service) RevokeToken(ctx context.Context, id string) error {
	err := s.st.C().RevokeToken(ctx, id, s.now())
	if errors.Is(err, store.ErrNotFound) {
		return apperr.NotFound("令牌不存在或已吊销：%s", id)
	}
	return err
}

// VerifyMCPToken checks a bearer token presented by an MCP client.
func (s *Service) VerifyMCPToken(ctx context.Context, presented string) (*store.Token, error) {
	presented = strings.TrimSpace(presented)
	if presented == "" {
		return nil, apperr.Unauthorized("缺少 MCP 令牌")
	}
	c := s.st.C()
	t, err := c.GetTokenByHash(ctx, sha256hex(presented))
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.Unauthorized("MCP 令牌无效")
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	if t.RevokedAt != nil {
		return nil, apperr.Unauthorized("MCP 令牌已吊销")
	}
	if t.ExpiresAt != nil && !t.ExpiresAt.After(now) {
		return nil, apperr.Unauthorized("MCP 令牌已过期")
	}
	if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) > time.Minute {
		_ = c.TouchToken(ctx, t.ID, now)
	}
	return t, nil
}
