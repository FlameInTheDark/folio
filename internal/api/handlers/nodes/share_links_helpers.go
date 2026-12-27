package nodes

import (
	"fmt"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/drive"
)

func shareLinkView(link nodes.ShareLink, url string, now time.Time) ShareLink {
	status := "active"
	if drive.ShareLinkExpired(link, now) {
		status = "expired"
	}
	view := ShareLink{
		ID:     link.ID,
		NodeID: link.NodeID,
		Mode:   link.Mode,
		Role:   string(link.Role),
		Status: status,
	}
	if link.ExpiresAt.Valid {
		expires := link.ExpiresAt.Time
		view.ExpiresAt = &expires
	}
	if link.CreatedAt.Valid {
		view.CreatedAt = link.CreatedAt.Time
	}
	view.URL = url
	return view
}

func (e *Entity) publicShareBaseURL() string {
	if e.admin != nil {
		if value := strings.TrimRight(strings.TrimSpace(e.admin.PublicURL()), "/"); value != "" {
			return value
		}
	}
	return "http://localhost:3000"
}

func (e *Entity) shareURL(token string) string {
	return fmt.Sprintf("%s/#/share/%s", e.publicShareBaseURL(), token)
}

func publicShareNodeFromNode(node nodes.Node) PublicShareNode {
	return PublicShareNode{
		ID:         node.ID,
		Kind:       string(node.Kind),
		Name:       node.Name,
		SizeBytes:  valueOrZero(node.SizeBytes),
		MimeType:   valueOrEmpty(node.MimeType),
		ModifiedAt: node.ModifiedAt.Time,
		Icon:       node.Icon,
		Color:      node.Color,
	}
}
