package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"dev-assistant/internal/service"
)

type shareCreatedBody struct {
	Share struct {
		ID        string  `json:"id"`
		ProjectID string  `json:"project_id"`
		Prefix    string  `json:"prefix"`
		Note      string  `json:"note"`
		Active    bool    `json:"active"`
		RevokedAt *string `json:"revoked_at"`
	} `json:"share"`
	Path string `json:"path"`
	URL  string `json:"url"`
}

type shareListBody struct {
	Shares []struct {
		ID     string `json:"id"`
		Prefix string `json:"prefix"`
		Note   string `json:"note"`
		Active bool   `json:"active"`
	} `json:"shares"`
}

type shareOverviewBody struct {
	Project struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"project"`
	Maps []struct {
		ID            string `json:"id"`
		Title         string `json:"title"`
		DraftRev      int    `json:"draft_rev"`
		QuestionCount int    `json:"question_count"`
		OpenQuestions int    `json:"open_questions"`
	} `json:"maps"`
	ExpiresAt string `json:"expires_at"`
}

type shareNodeBody struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Answer   string          `json:"answer"`
	Children []shareNodeBody `json:"children"`
}

type shareQuestionBody struct {
	NodeID   string   `json:"node_id"`
	Text     string   `json:"text"`
	Note     string   `json:"note"`
	Path     []string `json:"path"`
	Options  []string `json:"options"`
	Answered bool     `json:"answered"`
}

type shareMapBody struct {
	Map struct {
		ID            string `json:"id"`
		DraftRev      int    `json:"draft_rev"`
		OpenQuestions int    `json:"open_questions"`
	} `json:"map"`
	Draft struct {
		Root shareNodeBody `json:"root"`
	} `json:"draft"`
	Questions []shareQuestionBody `json:"questions"`
}

type shareMetaBody struct {
	Meta struct {
		DraftRev      int `json:"draft_rev"`
		OpenQuestions int `json:"open_questions"`
	} `json:"meta"`
}

type shareMapCreateBody struct {
	Map struct {
		ID string `json:"id"`
	} `json:"map"`
}

// shareTree is a draft with two questions, one of them nested under a topic.
func shareTree() map[string]any {
	return map[string]any{
		"root": map[string]any{
			"id": "n_root", "type": "topic", "text": "登录", "children": []any{
				map[string]any{"id": "n_topic", "type": "topic", "text": "密码登录", "children": []any{
					map[string]any{"id": "n_q1", "type": "question", "text": "是否需要短信验证？",
						"options": []string{"需要", "不需要"}, "children": []any{}},
				}},
				map[string]any{"id": "n_q2", "type": "question", "text": "是否支持扫码？",
					"note": "看移动端进度", "children": []any{}},
			},
		},
	}
}

func TestShareLinksAPI(t *testing.T) {
	e := newHTTPEnv(t, nil)

	// Owner endpoints need a session; a collaboration endpoint answers with
	// 404 for an unknown token instead of 401.
	expectStatus(t, e.anon, http.MethodGet, e.url("/api/projects/prj_x/shares"), nil, http.StatusUnauthorized, nil)
	expectStatus(t, e.anon, http.MethodPost, e.url("/api/projects/prj_x/shares"), map[string]any{"note": "x"}, http.StatusUnauthorized, nil)
	expectStatus(t, e.anon, http.MethodDelete, e.url("/api/shares/shr_x"), nil, http.StatusUnauthorized, nil)
	expectStatus(t, e.anon, http.MethodGet, e.url("/api/share/sl_unknown_token_value"), nil, http.StatusNotFound, nil)

	loginClient(t, e)

	proj := doJSON[projectBody](t, e.client, http.MethodPost, e.url("/api/projects"),
		map[string]any{"name": "协作项目"}, http.StatusCreated, nil)
	pid := proj.Project.ID

	created := doJSON[shareMapCreateBody](t, e.client, http.MethodPost, e.url("/api/projects/"+pid+"/maps"),
		map[string]any{"title": "需求", "root_text": "登录"}, http.StatusCreated, nil)
	mapID := created.Map.ID
	meta := doJSON[struct {
		DraftRev int `json:"draft_rev"`
	}](t, e.client, http.MethodPut, e.url("/api/maps/"+mapID+"/draft"),
		map[string]any{"base_rev": 1, "tree": shareTree()}, http.StatusOK, nil)
	if meta.DraftRev != 2 {
		t.Fatalf("draft_rev after saving the tree = %d; want 2", meta.DraftRev)
	}

	// The secret is returned once, inside the path.
	share := doJSON[shareCreatedBody](t, e.client, http.MethodPost, e.url("/api/projects/"+pid+"/shares"),
		map[string]any{"note": "  给客户确认 "}, http.StatusCreated, nil)
	secret := strings.TrimPrefix(share.Path, "/s/")
	if share.Share.ID == "" || share.Share.ProjectID != pid || share.Share.Note != "给客户确认" ||
		!share.Share.Active || share.Share.RevokedAt != nil {
		t.Fatalf("created share = %+v", share)
	}
	if !strings.HasPrefix(secret, "sl_") || share.Path != "/s/"+secret || share.URL != e.server.URL+share.Path {
		t.Fatalf("share path %q url %q; secret %q", share.Path, share.URL, secret)
	}
	expectStatus(t, e.client, http.MethodPost, e.url("/api/projects/"+pid+"/shares"),
		map[string]any{"note": strings.Repeat("备", 201)}, http.StatusBadRequest, nil)
	expectStatus(t, e.client, http.MethodPost, e.url("/api/projects/prj_missing/shares"),
		map[string]any{"note": ""}, http.StatusNotFound, nil)

	// The owner's list never contains the secret.
	resp, data := doRequest(t, e.client, http.MethodGet, e.url("/api/projects/"+pid+"/shares"), nil, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(data), secret) {
		t.Fatalf("share list status=%d leaks the secret: %s", resp.StatusCode, data)
	}
	var list shareListBody
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("unmarshal share list: %v; body=%s", err, data)
	}
	if len(list.Shares) != 1 || list.Shares[0].ID != share.Share.ID || !list.Shares[0].Active ||
		list.Shares[0].Prefix != share.Share.Prefix {
		t.Fatalf("share list = %+v", list.Shares)
	}

	// A collaborator without a session sees the project and its questions.
	overview := doJSON[shareOverviewBody](t, e.anon, http.MethodGet, e.url("/api/share/"+secret), nil, http.StatusOK, nil)
	if overview.Project.ID != pid || overview.Project.Name != "协作项目" || overview.ExpiresAt == "" {
		t.Fatalf("share overview = %+v", overview)
	}
	if len(overview.Maps) != 1 || overview.Maps[0].ID != mapID || overview.Maps[0].DraftRev != 2 ||
		overview.Maps[0].QuestionCount != 2 || overview.Maps[0].OpenQuestions != 2 {
		t.Fatalf("share overview maps = %+v", overview.Maps)
	}

	detail := doJSON[shareMapBody](t, e.anon, http.MethodGet, e.url("/api/share/"+secret+"/maps/"+mapID), nil, http.StatusOK, nil)
	if detail.Map.DraftRev != 2 || detail.Map.OpenQuestions != 2 || len(detail.Questions) != 2 {
		t.Fatalf("share map = %+v", detail.Map)
	}
	if len(detail.Draft.Root.Children) != 2 || detail.Draft.Root.Children[0].Children[0].ID != "n_q1" {
		t.Fatalf("share map draft = %+v", detail.Draft.Root)
	}
	questions := map[string]shareQuestionBody{}
	for _, q := range detail.Questions {
		questions[q.NodeID] = q
	}
	if q := questions["n_q1"]; q.Text != "是否需要短信验证？" || len(q.Options) != 2 || len(q.Path) != 2 || q.Answered {
		t.Fatalf("question n_q1 = %+v", q)
	}
	if q := questions["n_q2"]; q.Note != "看移动端进度" || q.Answered {
		t.Fatalf("question n_q2 = %+v", q)
	}

	// Submission validation.
	answersURL := e.url("/api/share/" + secret + "/maps/" + mapID + "/answers")
	answer := func(nodeID, text string) map[string]any {
		return map[string]any{"node_id": nodeID, "answer": text}
	}
	expectStatus(t, e.anon, http.MethodPut, answersURL, map[string]any{"base_rev": 2, "answers": []any{}}, http.StatusBadRequest, nil)
	expectStatus(t, e.anon, http.MethodPut, answersURL,
		map[string]any{"base_rev": 2, "answers": []any{answer("n_q1", " ")}}, http.StatusBadRequest, nil)
	expectStatus(t, e.anon, http.MethodPut, answersURL,
		map[string]any{"base_rev": 2, "answers": []any{answer("n_missing", "x")}}, http.StatusNotFound, nil)
	expectStatus(t, e.anon, http.MethodPut, answersURL,
		map[string]any{"base_rev": 2, "answers": []any{answer("n_topic", "x")}}, http.StatusBadRequest, nil)
	// A cross-site submission is rejected even with a valid token.
	expectStatus(t, e.anon, http.MethodPut, answersURL,
		map[string]any{"base_rev": 2, "answers": []any{answer("n_q1", "需要")}}, http.StatusForbidden,
		map[string]string{"Origin": "https://evil.example"})
	// A stale base_rev conflicts and reports the current revision.
	conflict := expectStatus(t, e.anon, http.MethodPut, answersURL,
		map[string]any{"base_rev": 1, "answers": []any{answer("n_q1", "需要")}}, http.StatusConflict, nil)
	if conflict["draft_rev"] != float64(2) {
		t.Fatalf("conflict body = %+v; want draft_rev 2", conflict)
	}

	done := doJSON[shareMetaBody](t, e.anon, http.MethodPut, answersURL, map[string]any{"base_rev": 2, "answers": []any{
		answer("n_q1", "需要"), answer("n_q2", "支持"),
	}}, http.StatusOK, nil)
	if done.Meta.DraftRev != 3 || done.Meta.OpenQuestions != 0 {
		t.Fatalf("submission result = %+v; want rev 3 and 0 open questions", done.Meta)
	}

	// The owner sees the answers; the structure is untouched.
	owner := doJSON[struct {
		Draft struct {
			Root shareNodeBody `json:"root"`
		} `json:"draft"`
	}](t, e.client, http.MethodGet, e.url("/api/maps/"+mapID), nil, http.StatusOK, nil)
	q1 := owner.Draft.Root.Children[0].Children[0]
	if q1.Answer != "需要" || q1.Text != "是否需要短信验证？" || len(owner.Draft.Root.Children) != 2 ||
		owner.Draft.Root.Children[1].Answer != "支持" {
		t.Fatalf("owner draft after submission = %+v", owner.Draft.Root)
	}
	// The collaborator still cannot read the owner's endpoints.
	expectStatus(t, e.anon, http.MethodGet, e.url("/api/maps/"+mapID), nil, http.StatusUnauthorized, nil)
	expectStatus(t, e.anon, http.MethodGet, e.url("/api/projects/"+pid), nil, http.StatusUnauthorized, nil)

	// A map of another project is reported as missing.
	other := doJSON[projectBody](t, e.client, http.MethodPost, e.url("/api/projects"),
		map[string]any{"name": "其他项目"}, http.StatusCreated, nil)
	otherMap := doJSON[shareMapCreateBody](t, e.client, http.MethodPost,
		e.url("/api/projects/"+other.Project.ID+"/maps"), map[string]any{"title": "别的", "root_text": "x"}, http.StatusCreated, nil)
	expectStatus(t, e.anon, http.MethodGet, e.url("/api/share/"+secret+"/maps/"+otherMap.Map.ID), nil, http.StatusNotFound, nil)
	expectStatus(t, e.anon, http.MethodPut, e.url("/api/share/"+secret+"/maps/"+otherMap.Map.ID+"/answers"),
		map[string]any{"base_rev": 1, "answers": []any{answer("n_root", "x")}}, http.StatusNotFound, nil)
	expectStatus(t, e.anon, http.MethodGet, e.url("/api/share/"+secret+"/maps/map_missing"), nil, http.StatusNotFound, nil)
	expectStatus(t, e.anon, http.MethodGet, e.url("/api/share/short"), nil, http.StatusNotFound, nil)

	// Revoking ends the link for every collaborator action.
	doJSON[struct{}](t, e.client, http.MethodDelete, e.url("/api/shares/"+share.Share.ID), nil, http.StatusNoContent, nil)
	expectStatus(t, e.anon, http.MethodGet, e.url("/api/share/"+secret), nil, http.StatusGone, nil)
	expectStatus(t, e.anon, http.MethodGet, e.url("/api/share/"+secret+"/maps/"+mapID), nil, http.StatusGone, nil)
	expectStatus(t, e.anon, http.MethodPut, answersURL,
		map[string]any{"base_rev": 3, "answers": []any{answer("n_q1", "x")}}, http.StatusGone, nil)
	expectStatus(t, e.client, http.MethodDelete, e.url("/api/shares/"+share.Share.ID), nil, http.StatusBadRequest, nil)
	expectStatus(t, e.client, http.MethodDelete, e.url("/api/shares/shr_missing"), nil, http.StatusNotFound, nil)

	list = doJSON[shareListBody](t, e.client, http.MethodGet, e.url("/api/projects/"+pid+"/shares"), nil, http.StatusOK, nil)
	if len(list.Shares) != 1 || list.Shares[0].Active {
		t.Fatalf("share list after revoke = %+v; want one inactive link", list.Shares)
	}
}

func TestShareLinkCap(t *testing.T) {
	e := newHTTPEnv(t, nil)
	loginClient(t, e)

	proj := doJSON[projectBody](t, e.client, http.MethodPost, e.url("/api/projects"),
		map[string]any{"name": "上限项目"}, http.StatusCreated, nil)
	sharesURL := e.url("/api/projects/" + proj.Project.ID + "/shares")

	var last shareCreatedBody
	for i := 0; i < service.MaxActiveShareLinks; i++ {
		last = doJSON[shareCreatedBody](t, e.client, http.MethodPost, sharesURL, nil, http.StatusCreated, nil)
	}
	expectStatus(t, e.client, http.MethodPost, sharesURL, nil, http.StatusBadRequest, nil)

	// Revoking one link frees a slot.
	doJSON[struct{}](t, e.client, http.MethodDelete, e.url("/api/shares/"+last.Share.ID), nil, http.StatusNoContent, nil)
	doJSON[shareCreatedBody](t, e.client, http.MethodPost, sharesURL, nil, http.StatusCreated, nil)
}
