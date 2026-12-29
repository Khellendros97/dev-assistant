package service

import "strings"

// effectiveTitle returns the title shown for a map or an artifact: its own
// title when it has one, otherwise the name of the project it belongs to.
func effectiveTitle(own, projectName string) string {
	if own = strings.TrimSpace(own); own != "" {
		return own
	}
	return projectName
}
