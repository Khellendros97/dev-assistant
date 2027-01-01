package service_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/service"
	"dev-assistant/internal/store"
)

func shareHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// TestShareLinks covers issuing, using and revoking a collaboration link: the
// secret is stored hashed, the link only exposes its own project, and only
// answers of question nodes can be written.
func TestShareLinks(t *testing.T) {
	e := newService(t)
	ctx := context.Background()

	_, _, err := e.svc.CreateShareLink(ctx, "prj_missing", "qa", "")
	mustStatus(t, err, http.StatusNotFound)
	_, err = e.svc.ListShareLinks(ctx, "prj_missing")
	mustStatus(t, err, http.StatusNotFound)

	p := createTestProject(t, e, "协作项目")
	other := createTestProject(t, e, "其他项目")

	if list, err := e.svc.ListShareLinks(ctx, p.ID); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("ListShareLinks on a project without links = %+v err=%v; want empty slice", list, err)
	}

	_, _, err = e.svc.CreateShareLink(ctx, p.ID, "qa", strings.Repeat("备", 201))
	mustStatus(t, err, http.StatusBadRequest)

	dto, secret, err := e.svc.CreateShareLink(ctx, p.ID, "qa", "  给客户确认 ")
	if err != nil || dto.Note != "给客户确认" || !dto.Active || dto.RevokedAt != nil || dto.ProjectID != p.ID {
		t.Fatalf("CreateShareLink = %+v secret=%q err=%v", dto, secret, err)
	}
	if !strings.HasPrefix(secret, "sl_") || len(secret) < 40 {
		t.Fatalf("secret = %q; want an sl_ prefixed random string", secret)
	}
	if dto.ExpiresAt.Sub(dto.CreatedAt) != service.ShareLinkTTL || service.ShareLinkTTL != 7*24*time.Hour {
		t.Fatalf("link lifetime = %s; want 7 days", dto.ExpiresAt.Sub(dto.CreatedAt))
	}
	if dto.Prefix == "" || !strings.HasPrefix(secret, dto.Prefix) {
		t.Fatalf("prefix %q is not the start of the secret", dto.Prefix)
	}
	// Only the hash of the secret is stored.
	if l, err := e.st.C().GetShareLink(ctx, dto.ID); err != nil || l.TokenHash == secret || l.TokenHash != shareHash(secret) {
		t.Fatalf("stored link = %+v err=%v; want token_hash = sha256(secret)", l, err)
	}

	// A map with two questions, one of them nested under a topic.
	m, err := e.svc.CreateMap(ctx, p.ID, service.CreateMapInput{Title: "需求", RootText: "登录"})
	if err != nil {
		t.Fatalf("CreateMap: %v", err)
	}
	view, err := e.svc.GetMap(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetMap: %v", err)
	}
	ids, rev, err := e.svc.AddNodes(ctx, m.ID, view.Draft.Root.ID, []mindmap.NodeSpec{
		{Type: mindmap.TypeTopic, Text: "密码登录", Children: []mindmap.NodeSpec{
			{Type: mindmap.TypeQuestion, Text: "是否需要短信验证？", Options: []string{"需要", "不需要"}},
		}},
		{Type: mindmap.TypeQuestion, Text: "是否支持扫码？", Note: "看移动端进度"},
	})
	if err != nil || len(ids) != 3 {
		t.Fatalf("AddNodes = (ids=%v, err=%v)", ids, err)
	}
	idTopic, idQ1, idQ2 := ids[0], ids[1], ids[2]

	om, err := e.svc.CreateMap(ctx, other.ID, service.CreateMapInput{Title: "别的", RootText: "x"})
	if err != nil {
		t.Fatalf("CreateMap(other): %v", err)
	}

	// The overview only shows the shared project.
	ov, err := e.svc.ShareOverview(ctx, secret)
	if err != nil || ov.Project.ID != p.ID || ov.Project.Name != "协作项目" || ov.ExpiresAt.IsZero() {
		t.Fatalf("ShareOverview = %+v err=%v", ov, err)
	}
	if len(ov.Maps) != 1 || ov.Maps[0].ID != m.ID || ov.Maps[0].DraftRev != rev ||
		ov.Maps[0].QuestionCount != 2 || ov.Maps[0].OpenQuestions != 2 || ov.Maps[0].LatestVersion != nil {
		t.Fatalf("ShareOverview maps = %+v err=%v", ov.Maps, err)
	}

	// Unknown or malformed tokens are reported as missing.
	_, err = e.svc.ShareOverview(ctx, "sl_unknown_token_value")
	mustStatus(t, err, http.StatusNotFound)
	_, err = e.svc.ShareOverview(ctx, "short")
	mustStatus(t, err, http.StatusNotFound)

	mv, err := e.svc.ShareMap(ctx, secret, m.ID)
	if err != nil || mv.Map.DraftRev != rev || mv.Map.OpenQuestions != 2 || len(mv.Questions) != 2 || mv.Draft == nil {
		t.Fatalf("ShareMap = %+v err=%v", mv, err)
	}
	byID := map[string]mindmap.Question{}
	for _, q := range mv.Questions {
		byID[q.NodeID] = q
	}
	q1, q2 := byID[idQ1], byID[idQ2]
	if q1.Text != "是否需要短信验证？" || len(q1.Options) != 2 || len(q1.Path) != 2 || q1.Answered {
		t.Fatalf("question 1 = %+v", q1)
	}
	if q2.Note != "看移动端进度" || q2.Answered {
		t.Fatalf("question 2 = %+v; want the node note", q2)
	}

	// A map of another project is reported as missing.
	_, err = e.svc.ShareMap(ctx, secret, om.ID)
	mustStatus(t, err, http.StatusNotFound)
	_, err = e.svc.ShareMap(ctx, secret, "map_missing")
	mustStatus(t, err, http.StatusNotFound)

	// Submission validation.
	_, err = e.svc.SubmitShareAnswers(ctx, secret, m.ID, service.ShareAnswersInput{BaseRev: rev})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.SubmitShareAnswers(ctx, secret, m.ID, service.ShareAnswersInput{
		BaseRev: rev, Answers: []service.ShareAnswer{{NodeID: idQ1, Answer: "   "}},
	})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.SubmitShareAnswers(ctx, secret, m.ID, service.ShareAnswersInput{
		BaseRev: rev, Answers: []service.ShareAnswer{{NodeID: "node_missing", Answer: "x"}},
	})
	mustStatus(t, err, http.StatusNotFound)
	_, err = e.svc.SubmitShareAnswers(ctx, secret, m.ID, service.ShareAnswersInput{
		BaseRev: rev, Answers: []service.ShareAnswer{{NodeID: idTopic, Answer: "x"}},
	})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.SubmitShareAnswers(ctx, secret, m.ID, service.ShareAnswersInput{
		BaseRev: rev, Answers: []service.ShareAnswer{{NodeID: idQ1, Answer: "a"}, {NodeID: idQ1, Answer: "b"}},
	})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.SubmitShareAnswers(ctx, secret, om.ID, service.ShareAnswersInput{
		BaseRev: 1, Answers: []service.ShareAnswer{{NodeID: idQ1, Answer: "x"}},
	})
	mustStatus(t, err, http.StatusNotFound)

	// A stale base_rev conflicts and leaves the draft alone.
	_, err = e.svc.SubmitShareAnswers(ctx, secret, m.ID, service.ShareAnswersInput{
		BaseRev: rev - 1, Answers: []service.ShareAnswer{{NodeID: idQ1, Answer: "需要"}},
	})
	var conflict *service.DraftConflict
	if !errors.As(err, &conflict) || conflict.DraftRev != rev {
		t.Fatalf("stale submission err = %T %v; want *service.DraftConflict{%d}", err, err, rev)
	}
	if view, _ = e.svc.GetMap(ctx, m.ID); view.Map.DraftRev != rev || view.Draft.Find(idQ1).Answer != "" {
		t.Fatalf("conflicted submission changed the draft: %+v", view.Map)
	}

	// Both answers in one submission; only answers changed.
	meta, err := e.svc.SubmitShareAnswers(ctx, secret, m.ID, service.ShareAnswersInput{
		BaseRev: rev,
		Answers: []service.ShareAnswer{
			{NodeID: idQ1, Answer: "  需要 "},
			{NodeID: idQ2, Answer: "支持"},
		},
	})
	if err != nil || meta.DraftRev != rev+1 || meta.OpenQuestions != 0 {
		t.Fatalf("SubmitShareAnswers = %+v err=%v; want rev %d and 0 open questions", meta, err, rev+1)
	}
	view, _ = e.svc.GetMap(ctx, m.ID)
	n1 := view.Draft.Find(idQ1)
	if n1 == nil || n1.Answer != "需要" || n1.Text != "是否需要短信验证？" || len(n1.Options) != 2 {
		t.Fatalf("answered question 1 = %+v", n1)
	}
	if view.Draft.Find(idQ2).Answer != "支持" || view.Draft.Root.Children[0].Text != "密码登录" ||
		len(view.Draft.Root.Children) != 2 {
		t.Fatalf("draft structure changed by the submission: %+v", view.Draft.Root)
	}

	// An existing answer can be replaced.
	meta, err = e.svc.SubmitShareAnswers(ctx, secret, m.ID, service.ShareAnswersInput{
		BaseRev: rev + 1, Answers: []service.ShareAnswer{{NodeID: idQ1, Answer: "不需要"}},
	})
	if err != nil || meta.DraftRev != rev+2 || meta.OpenQuestions != 0 {
		t.Fatalf("overwrite = %+v err=%v", meta, err)
	}

	list, err := e.svc.ListShareLinks(ctx, p.ID)
	if err != nil || len(list) != 1 || list[0].ID != dto.ID || !list[0].Active || list[0].Prefix != dto.Prefix {
		t.Fatalf("ListShareLinks = %+v err=%v", list, err)
	}

	// Revoking ends the link for every collaborator action.
	if err := e.svc.RevokeShareLink(ctx, dto.ID); err != nil {
		t.Fatalf("RevokeShareLink: %v", err)
	}
	mustStatus(t, e.svc.RevokeShareLink(ctx, dto.ID), http.StatusBadRequest)
	mustStatus(t, e.svc.RevokeShareLink(ctx, "shr_missing"), http.StatusNotFound)
	_, err = e.svc.ShareOverview(ctx, secret)
	mustStatus(t, err, http.StatusGone)
	_, err = e.svc.ShareMap(ctx, secret, m.ID)
	mustStatus(t, err, http.StatusGone)
	_, err = e.svc.SubmitShareAnswers(ctx, secret, m.ID, service.ShareAnswersInput{
		BaseRev: rev + 2, Answers: []service.ShareAnswer{{NodeID: idQ1, Answer: "x"}},
	})
	mustStatus(t, err, http.StatusGone)
	if list, _ = e.svc.ListShareLinks(ctx, p.ID); list[0].Active || list[0].RevokedAt == nil {
		t.Fatalf("revoked link in list = %+v; want inactive with revoked_at", list[0])
	}
}

// TestShareLinkExpiry covers the seven-day lifetime: an expired link is gone
// for collaborators, and expired or revoked links do not count toward the
// per-project cap.
func TestShareLinkExpiry(t *testing.T) {
	e := newService(t)
	ctx := context.Background()
	p := createTestProject(t, e, "到期项目")
	c := e.st.C()
	now := time.Now().UTC()

	insert := func(id, secret string, expires time.Time) {
		t.Helper()
		if err := c.InsertShareLink(ctx, store.ShareLink{
			ID: id, ProjectID: p.ID, TokenHash: shareHash(secret), TokenPrefix: secret[:11],
			CreatedAt: expires.Add(-service.ShareLinkTTL), ExpiresAt: expires,
		}); err != nil {
			t.Fatalf("InsertShareLink(%s): %v", id, err)
		}
	}

	expired := "sl_" + strings.Repeat("a", 43)
	insert("shr_expired", expired, now.Add(-time.Hour))
	_, err := e.svc.ShareOverview(ctx, expired)
	mustStatus(t, err, http.StatusGone)

	// The expiry instant itself already counts as expired.
	boundary := "sl_" + strings.Repeat("b", 43)
	insert("shr_boundary", boundary, now)
	_, err = e.svc.ShareOverview(ctx, boundary)
	mustStatus(t, err, http.StatusGone)

	// An expired link is still listed, as inactive, and can be revoked.
	list, err := e.svc.ListShareLinks(ctx, p.ID)
	if err != nil || len(list) != 2 || list[0].Active || list[1].Active {
		t.Fatalf("ListShareLinks = %+v err=%v; want two inactive links", list, err)
	}
	if err := e.svc.RevokeShareLink(ctx, "shr_expired"); err != nil {
		t.Fatalf("RevokeShareLink(expired): %v", err)
	}

	// The cap counts only live links.
	for i := 0; i < service.MaxActiveShareLinks; i++ {
		if _, _, err := e.svc.CreateShareLink(ctx, p.ID, "qa", ""); err != nil {
			t.Fatalf("CreateShareLink #%d: %v", i+1, err)
		}
	}
	_, _, err = e.svc.CreateShareLink(ctx, p.ID, "qa", "")
	mustStatus(t, err, http.StatusBadRequest)
}
