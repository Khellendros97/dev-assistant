package mcpapi

import (
	"context"

	"dev-assistant/internal/service"
)

// accessKey carries the verified MCP access of a request to the tool handlers.
type accessKey struct{}

func withAccess(ctx context.Context, a *service.MCPAccess) context.Context {
	return context.WithValue(ctx, accessKey{}, a)
}

// access returns what the caller of the current request may reach. It is nil
// when a tool handler runs without the HTTP wrapper, which only happens in
// tests; such a call is treated as an owner call.
func access(ctx context.Context) *service.MCPAccess {
	a, _ := ctx.Value(accessKey{}).(*service.MCPAccess)
	return a
}

// restricted reports whether the request is limited to a collaboration link.
func restricted(ctx context.Context) bool {
	return access(ctx).Restricted()
}

// checkProject rejects a project the collaboration link does not cover. An
// owner token reaches every project.
func checkProject(ctx context.Context, svc *service.Service, projectID string) error {
	a := access(ctx)
	if !a.Restricted() {
		return nil
	}
	_, err := svc.ScopeProject(ctx, a.Link, projectID)
	return err
}

// checkMap rejects a map the collaboration link does not cover.
func checkMap(ctx context.Context, svc *service.Service, mapID string) error {
	a := access(ctx)
	if !a.Restricted() {
		return nil
	}
	_, err := svc.ScopeMap(ctx, a.Link, mapID)
	return err
}

// checkArtifact rejects an artifact the collaboration link does not cover.
func checkArtifact(ctx context.Context, svc *service.Service, artifactID string) error {
	a := access(ctx)
	if !a.Restricted() {
		return nil
	}
	_, err := svc.ScopeArtifact(ctx, a.Link, artifactID)
	return err
}

// visibleProjects narrows the project list down to what a collaboration token
// covers, so a collaborator never learns that other projects exist.
func visibleProjects(ctx context.Context, svc *service.Service, projects []service.ProjectDTO) ([]service.ProjectDTO, error) {
	a := access(ctx)
	if !a.Restricted() {
		return projects, nil
	}
	scoped, err := svc.ScopeProjects(ctx, a.Link)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(scoped))
	for _, p := range scoped {
		allowed[p.ID] = true
	}
	out := make([]service.ProjectDTO, 0, len(scoped))
	for _, p := range projects {
		if allowed[p.ID] {
			out = append(out, p)
		}
	}
	return out, nil
}
