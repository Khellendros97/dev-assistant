package service

import (
	"context"
	"time"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/store"
)

// shareNeed says how much a collaboration link must allow before an operation
// runs.
type shareNeed int

const (
	// needBrowse is satisfied by every mode except question-only.
	needBrowse shareNeed = iota
	// needWrite is satisfied by the read-write mode only.
	needWrite
)

// shareAnswersAllowed reports whether a link accepts answers to questions.
// Question-only and read-write links do; a read-only link does not.
func shareAnswersAllowed(l *store.ShareLink) error {
	if l.Mode == store.ShareModeReadonly {
		return apperr.Forbidden("只读链接不能提交回答")
	}
	return nil
}

// shareGuard resolves a collaboration token and checks that the mode of the
// link allows the operation. Callers pair it with a Scope* check before they
// touch anything.
func (s *Service) shareGuard(ctx context.Context, token string, need shareNeed) (*store.ShareLink, error) {
	l, err := s.resolveShare(ctx, s.st.C(), token)
	if err != nil {
		return nil, err
	}
	if need == needWrite {
		if l.Mode != store.ShareModeReadwrite {
			return nil, apperr.Forbidden("协作链接不是读写模式，不能修改内容")
		}
	} else if l.Mode == store.ShareModeQA {
		return nil, apperr.Forbidden("问答链接只能回答问题，不能查看导图和产物")
	}
	return l, nil
}

// shareScopeMap resolves a collaboration token and checks that the link may
// reach the map.
func (s *Service) shareScopeMap(ctx context.Context, token, mapID string, need shareNeed) error {
	l, err := s.shareGuard(ctx, token, need)
	if err != nil {
		return err
	}
	_, err = s.ScopeMap(ctx, l, mapID)
	return err
}

// shareScopeProject resolves a collaboration token and checks that the link
// may reach the project.
func (s *Service) shareScopeProject(ctx context.Context, token, projectID string, need shareNeed) error {
	l, err := s.shareGuard(ctx, token, need)
	if err != nil {
		return err
	}
	_, err = s.ScopeProject(ctx, l, projectID)
	return err
}

// shareScopeArtifact resolves a collaboration token and checks that the link
// may reach the artifact.
func (s *Service) shareScopeArtifact(ctx context.Context, token, artifactID string, need shareNeed) error {
	l, err := s.shareGuard(ctx, token, need)
	if err != nil {
		return err
	}
	_, err = s.ScopeArtifact(ctx, l, artifactID)
	return err
}

// ShareListMaps returns the maps of a project the link covers.
func (s *Service) ShareListMaps(ctx context.Context, token, projectID string) ([]MapDTO, error) {
	if err := s.shareScopeProject(ctx, token, projectID, needBrowse); err != nil {
		return nil, err
	}
	return s.ListMaps(ctx, projectID)
}

// ShareCreateMap adds a map to a project the link covers.
func (s *Service) ShareCreateMap(ctx context.Context, token, projectID string, in CreateMapInput) (*MapDTO, error) {
	if err := s.shareScopeProject(ctx, token, projectID, needWrite); err != nil {
		return nil, err
	}
	return s.CreateMap(ctx, projectID, in)
}

// ShareGetMap returns the editor payload of a map the link covers.
func (s *Service) ShareGetMap(ctx context.Context, token, mapID string) (*MapView, error) {
	if err := s.shareScopeMap(ctx, token, mapID, needBrowse); err != nil {
		return nil, err
	}
	return s.GetMap(ctx, mapID)
}

// ShareSaveDraft replaces the whole draft of a map the link covers.
func (s *Service) ShareSaveDraft(ctx context.Context, token, mapID string, in SaveDraftInput) (*MapMeta, error) {
	if err := s.shareScopeMap(ctx, token, mapID, needWrite); err != nil {
		return nil, err
	}
	return s.SaveDraft(ctx, mapID, in)
}

// SharePreviewChangelog returns what publishing the draft would produce,
// without creating a version.
func (s *Service) SharePreviewChangelog(ctx context.Context, token, mapID string) (*Preview, error) {
	if err := s.shareScopeMap(ctx, token, mapID, needBrowse); err != nil {
		return nil, err
	}
	return s.PreviewChangelog(ctx, mapID)
}

// SharePublishMap publishes a new version of a map the link covers. The
// version is recorded as published by the user.
func (s *Service) SharePublishMap(ctx context.Context, token, mapID, note string) (*PublishResult, error) {
	if err := s.shareScopeMap(ctx, token, mapID, needWrite); err != nil {
		return nil, err
	}
	return s.Publish(ctx, mapID, note, "user")
}

// ShareListRevisions returns the published versions of a map the link covers.
func (s *Service) ShareListRevisions(ctx context.Context, token, mapID string) ([]RevisionDTO, error) {
	if err := s.shareScopeMap(ctx, token, mapID, needBrowse); err != nil {
		return nil, err
	}
	return s.ListRevisions(ctx, mapID)
}

// ShareGetRevision returns one published version of a map the link covers.
func (s *Service) ShareGetRevision(ctx context.Context, token, mapID string, minor int) (*RevisionDetail, error) {
	if err := s.shareScopeMap(ctx, token, mapID, needBrowse); err != nil {
		return nil, err
	}
	return s.GetRevision(ctx, mapID, minor)
}

// ShareRestore writes a published snapshot back to the draft of a map the
// link covers.
func (s *Service) ShareRestore(ctx context.Context, token, mapID string, minor int) (*MapMeta, error) {
	if err := s.shareScopeMap(ctx, token, mapID, needWrite); err != nil {
		return nil, err
	}
	return s.Restore(ctx, mapID, minor)
}

// ShareDiff compares two versions of a map the link covers.
func (s *Service) ShareDiff(ctx context.Context, token, mapID string, from int, to string) (*DiffResult, error) {
	if err := s.shareScopeMap(ctx, token, mapID, needBrowse); err != nil {
		return nil, err
	}
	return s.Diff(ctx, mapID, from, to)
}

// ShareChanges lists the published versions of a map the link covers since a
// version.
func (s *Service) ShareChanges(ctx context.Context, token, mapID string, since *Version) (*MapChanges, error) {
	if err := s.shareScopeMap(ctx, token, mapID, needBrowse); err != nil {
		return nil, err
	}
	return s.GetChanges(ctx, mapID, since)
}

// ShareDeleteMap removes a map the link covers.
func (s *Service) ShareDeleteMap(ctx context.Context, token, mapID string) error {
	if err := s.shareScopeMap(ctx, token, mapID, needWrite); err != nil {
		return err
	}
	return s.DeleteMap(ctx, mapID)
}

// ShareListArtifacts returns the artifacts of a project the link covers.
func (s *Service) ShareListArtifacts(ctx context.Context, token, projectID string) ([]ArtifactDTO, error) {
	if err := s.shareScopeProject(ctx, token, projectID, needBrowse); err != nil {
		return nil, err
	}
	return s.ListArtifacts(ctx, projectID)
}

// ShareGetArtifact returns an artifact the link covers with its versions.
func (s *Service) ShareGetArtifact(ctx context.Context, token, artifactID string) (*ArtifactView, error) {
	if err := s.shareScopeArtifact(ctx, token, artifactID, needBrowse); err != nil {
		return nil, err
	}
	return s.GetArtifact(ctx, artifactID)
}

// ShareUpdateArtifact renames an artifact the link covers.
func (s *Service) ShareUpdateArtifact(ctx context.Context, token, artifactID string, in ArtifactInput) (*ArtifactDTO, error) {
	if err := s.shareScopeArtifact(ctx, token, artifactID, needWrite); err != nil {
		return nil, err
	}
	return s.UpdateArtifact(ctx, artifactID, in)
}

// ShareDeleteArtifact removes an artifact the link covers.
func (s *Service) ShareDeleteArtifact(ctx context.Context, token, artifactID string) error {
	if err := s.shareScopeArtifact(ctx, token, artifactID, needWrite); err != nil {
		return err
	}
	return s.DeleteArtifact(ctx, artifactID)
}

// ShareRenderURL returns a signed render URL for one version of an artifact
// the link covers.
func (s *Service) ShareRenderURL(ctx context.Context, token, artifactID string, version int, base string) (string, time.Time, error) {
	if err := s.shareScopeArtifact(ctx, token, artifactID, needBrowse); err != nil {
		return "", time.Time{}, err
	}
	return s.RenderURL(ctx, artifactID, version, base)
}

// ShareDownloadZip returns the stored package path and download file name of
// one version of an artifact the link covers.
func (s *Service) ShareDownloadZip(ctx context.Context, token, artifactID string, version int) (string, string, error) {
	if err := s.shareScopeArtifact(ctx, token, artifactID, needBrowse); err != nil {
		return "", "", err
	}
	return s.DownloadZip(ctx, artifactID, version)
}
