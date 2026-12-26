package chatservice

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
)

type nodePathInfo struct {
	Path   string
	Crumbs []map[string]any
}

func breadcrumbLink(nodeID int64, path string) string {
	path = strings.TrimSpace(path)
	if nodeID == 0 || path == "" || path == "file" {
		return ""
	}
	return fmt.Sprintf("[%s](folio://breadcrumb/%d)", path, nodeID)
}

func (s *Service) pathInfoForNode(ctx context.Context, userID, nodeID int64) nodePathInfo {
	info := nodePathInfo{Path: "file", Crumbs: []map[string]any{}}
	if s == nil || s.nodes == nil {
		return nodePathInfo{Crumbs: []map[string]any{}}
	}
	load := func(ctx context.Context) (nodePathInfo, error) {
		result := info
		node, err := s.getNode(ctx, nodeID)
		if err != nil {
			return result, nil
		}
		rows, err := s.ancestors(ctx, nodeID)
		if err != nil || len(rows) == 0 {
			rows = []nodes.ListAncestorsRow{{ID: node.ID, Name: node.Name, Kind: node.Kind, Path: node.Path}}
		}
		shared := node.OwnerID != userID
		if shared {
			if shareRoot, err := s.findShareRoot(ctx, nodeID, userID); err == nil {
				for i, row := range rows {
					if row.ID == shareRoot {
						rows = rows[i:]
						break
					}
				}
			}
		}
		parts := make([]string, 0, len(rows)+1)
		crumbs := make([]map[string]any, 0, len(rows))
		if shared {
			parts = append(parts, "Shared with me")
		}
		for _, row := range rows {
			name := row.Name
			if row.Kind == nodes.NodeKindRoot {
				if shared {
					name = "Shared with me"
				} else {
					name = "My files"
				}
			}
			parts = append(parts, name)
			crumbs = append(crumbs, map[string]any{
				"name": name,
				"kind": string(row.Kind),
			})
		}
		result.Path = strings.Join(parts, " / ")
		result.Crumbs = crumbs
		return result, nil
	}
	key := fmt.Sprintf("chat:path:%d:%d", userID, nodeID)
	if s.cache != nil {
		if cached, err := cache.GetOrLoad(ctx, s.cache, key, time.Minute, load); err == nil {
			return cached
		}
	}
	if loaded, err := load(ctx); err == nil {
		return loaded
	}
	return info
}

func (s *Service) attachNodeLinks(ctx context.Context, state *requestState, entry map[string]any, nodeID int64, kind, mimeType string) {
	if entry == nil || nodeID == 0 || state == nil {
		return
	}
	info := s.pathInfoForNode(ctx, state.userID, nodeID)
	entry["path"] = info.Path
	entry["breadcrumbs"] = info.Crumbs
	if link := breadcrumbLink(nodeID, info.Path); link != "" {
		entry["path_link"] = link
	}
	if kind == string(nodes.NodeKindFolder) || kind == string(nodes.NodeKindRoot) {
		entry["is_folder"] = true
		entry["is_image"] = false
		return
	}
	entry["is_folder"] = false
	entry["is_image"] = isImageMime(mimeType)
}
