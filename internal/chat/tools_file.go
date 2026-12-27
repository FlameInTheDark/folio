package chatservice

import (
	"errors"
	"strconv"
	"strings"
	"time"

	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	searchengine "github.com/FlameInTheDark/folio/internal/search"
	"github.com/firebase/genkit/go/ai"
	"github.com/jackc/pgx/v5"
)

func (s *Service) toolListFolder(ctx *ai.ToolContext, input listFolderInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if state.scope != nil && state.scope.Kind == "file" {
		return nil, failTool(ctx, "folder listing is not available while scoped to a single file")
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 30
	}
	if limit > 50 {
		limit = 50
	}
	var target nodes.Node
	if strings.TrimSpace(input.FolderID) != "" {
		id, err := parseToolID(input.FolderID)
		if err != nil {
			return nil, failTool(ctx, "invalid folder ID")
		}
		target, err = s.readableNode(ctx, state, id)
		if err != nil {
			if errors.Is(err, ErrScopeDenied) {
				return nil, failTool(ctx, "folder not found or inaccessible")
			}
			return nil, err
		}
	} else if state.scope != nil && state.scope.Kind != "file" {
		target, err = s.readableNode(ctx, state, state.scope.NodeID)
		if err != nil {
			if errors.Is(err, ErrScopeDenied) {
				return nil, failTool(ctx, "folder not found or inaccessible")
			}
			return nil, err
		}
	} else {
		target, err = s.nodes.GetRootNode(ctx, state.userID)
		if err != nil {
			return nil, failTool(ctx, "root folder is unavailable")
		}
	}
	if target.Kind == nodes.NodeKindFile {
		return nil, failTool(ctx, "folder_id refers to a file, not a folder")
	}
	rows, err := s.nodes.ListChildrenForTool(ctx, nodes.ListChildrenForToolParams{
		ParentID: target.ID,
		PageSize: int32(limit + 1),
	})
	if err != nil {
		return nil, err
	}
	truncated := len(rows) > limit
	if truncated {
		rows = rows[:limit]
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		item := map[string]any{
			"id":           strconv.FormatInt(row.ID, 10),
			"kind":         string(row.Kind),
			"name":         row.Name,
			"modified_at":  row.ModifiedAt.Time.Format(time.RFC3339),
			"index_status": row.IndexStatus,
		}
		if row.SizeBytes != nil {
			item["size_bytes"] = *row.SizeBytes
		}
		mimeType := ""
		if row.MimeType != nil {
			mimeType = *row.MimeType
			item["mime_type"] = mimeType
		}
		if row.Icon != nil {
			item["icon"] = *row.Icon
		}
		if row.Color != nil {
			item["color"] = *row.Color
		}
		if row.Kind == nodes.NodeKindFile {
			size := int64(0)
			if row.SizeBytes != nil {
				size = *row.SizeBytes
			}
			snapshot := FileSnapshot{
				ID:          row.ID,
				Name:        row.Name,
				FileType:    searchengine.FileType(mimeType, row.Name),
				Extension:   searchengine.Extension(row.Name),
				MimeType:    mimeType,
				SizeBytes:   size,
				IndexStatus: row.IndexStatus,
				UploadedAt:  row.ModifiedAt.Time,
			}
			state.rememberFile(snapshot)
		}
		s.attachNodeLinks(ctx, state, item, row.ID, string(row.Kind), mimeType)
		items = append(items, item)
	}
	pathInfo := s.pathInfoForNode(ctx, state.userID, target.ID)
	folderName := target.Name
	if target.Kind == nodes.NodeKindRoot {
		folderName = "My files"
	}
	folder := map[string]any{
		"id":          strconv.FormatInt(target.ID, 10),
		"kind":        string(target.Kind),
		"name":        folderName,
		"path":        pathInfo.Path,
		"breadcrumbs": pathInfo.Crumbs,
		"is_folder":   true,
	}
	if link := breadcrumbLink(target.ID, pathInfo.Path); link != "" {
		folder["path_link"] = link
	}
	return map[string]any{
		"folder":    folder,
		"items":     items,
		"truncated": truncated,
		"walk_hint": "Pass any folder item's id as folder_id to list_folder to walk into that directory.",
	}, nil
}

func (s *Service) toolGetFileDetails(ctx *ai.ToolContext, input getFileDetailsInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	node, err := s.resolveToolNode(ctx, state, input.FileID)
	if err != nil {
		if errors.Is(err, ErrScopeDenied) {
			return nil, failTool(ctx, "file or folder not found or inaccessible")
		}
		return nil, failTool(ctx, err.Error())
	}
	pathInfo := s.pathInfoForNode(ctx, state.userID, node.ID)
	parents := make([]map[string]any, 0, max(0, len(pathInfo.Crumbs)-1))
	if len(pathInfo.Crumbs) > 0 {
		parents = append(parents, pathInfo.Crumbs[:len(pathInfo.Crumbs)-1]...)
	}
	displayName := node.Name
	if node.Kind == nodes.NodeKindRoot {
		displayName = "My files"
	}
	out := map[string]any{
		"id":          strconv.FormatInt(node.ID, 10),
		"kind":        string(node.Kind),
		"name":        displayName,
		"is_owner":    node.OwnerID == state.userID,
		"modified_at": node.ModifiedAt.Time.Format(time.RFC3339),
		"path":        pathInfo.Path,
		"breadcrumbs": pathInfo.Crumbs,
		"parents":     parents,
	}
	if link := breadcrumbLink(node.ID, pathInfo.Path); link != "" {
		out["path_link"] = link
	}
	if node.MimeType != nil {
		out["mime_type"] = *node.MimeType
	}
	if node.SizeBytes != nil {
		out["size_bytes"] = *node.SizeBytes
	}
	if node.Icon != nil {
		out["icon"] = *node.Icon
	}
	if node.Color != nil {
		out["color"] = *node.Color
	}
	if node.Kind == nodes.NodeKindFile {
		snapshot := s.snapshotForNode(ctx, node)
		state.rememberFile(snapshot)
		out["index_status"] = snapshot.IndexStatus
		out["file_type"] = snapshot.FileType
		out["extension"] = snapshot.Extension
		out["is_image"] = isImageMime(snapshot.MimeType)
		out["is_folder"] = false
		if isImageMime(snapshot.MimeType) {
			if s.config().VisionEnabled {
				out["media_note"] = "This is an image. Call read_file with this file's numeric id to attach the image for visual inspection."
			} else {
				out["media_note"] = "Vision is not enabled for the configured model; only metadata is available."
			}
		} else if strings.HasPrefix(snapshot.MimeType, "audio/") {
			if s.config().AudioEnabled {
				out["media_note"] = "This is an audio file. Call read_file with this file's numeric id to attach the audio for listening, transcription, or description."
			} else {
				out["media_note"] = "Audio understanding is not enabled for the configured model; only metadata is available."
			}
		} else if strings.HasPrefix(snapshot.MimeType, "video/") {
			out["media_note"] = "Video content is not extracted as text. Only metadata is available."
		}
	} else {
		out["is_folder"] = true
		out["is_image"] = false
		out["media_note"] = "This is a folder. Call list_folder with this folder's numeric id to see its contents."
	}
	return out, nil
}

func (s *Service) toolReadFile(ctx *ai.ToolContext, input readFileInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	node, err := s.resolveToolNode(ctx, state, input.FileID)
	if err != nil {
		if errors.Is(err, ErrScopeDenied) {
			return nil, failTool(ctx, "file not found or inaccessible")
		}
		return nil, failTool(ctx, err.Error())
	}
	if node.Kind != nodes.NodeKindFile {
		return nil, failTool(ctx, "file_id refers to a folder, not a file")
	}
	snapshot := s.snapshotForNode(ctx, node)
	state.rememberFile(snapshot)
	maxChunks := input.MaxChunks
	if maxChunks <= 0 {
		maxChunks = 4
	}
	if maxChunks > 8 {
		maxChunks = 8
	}
	fileMap := fileSnapshotMap(snapshot)
	s.attachNodeLinks(ctx, state, fileMap, node.ID, string(node.Kind), snapshot.MimeType)
	result := map[string]any{
		"file":     fileMap,
		"excerpts": []map[string]any{},
	}
	if isImageMime(snapshot.MimeType) {
		if !s.config().VisionEnabled || s.blobs == nil {
			result["image_attached"] = false
			result["note"] = "Vision is not enabled for this model; only file metadata is available."
			return result, nil
		}
		if state.hasAttachedImage(node.ID) {
			result["image_attached"] = true
			result["note"] = "This image is already attached to the conversation. Inspect the attached image visually."
			return result, nil
		}
		attachment, loadErr := s.imageAttachmentForNode(ctx, node)
		if loadErr != nil {
			result["image_attached"] = false
			result["note"] = "The image could not be loaded for visual inspection. Only metadata is available."
			return result, nil
		}
		if !state.queueImage(attachment) {
			result["image_attached"] = false
			result["note"] = "The image could not be attached because the per-message image limit was reached."
			return result, nil
		}
		result["image_attached"] = true
		result["note"] = "The image content is attached to the conversation. Inspect it directly with vision and answer based on what is visible."
		return result, nil
	}
	if strings.HasPrefix(snapshot.MimeType, "audio/") {
		result["audio_attached"] = false
		if !s.config().AudioEnabled || s.blobs == nil {
			result["note"] = "Audio understanding is not enabled for this model; only file metadata is available."
			return result, nil
		}
		if state.hasAttachedAudio(node.ID) {
			result["audio_attached"] = true
			result["note"] = "This audio is already attached to the conversation. Listen to the attached audio and transcribe or describe what you hear."
			return result, nil
		}
		attachment, loadErr := s.audioAttachmentForNode(ctx, node)
		if loadErr != nil {
			result["note"] = "The audio could not be loaded for listening. Only metadata is available."
			return result, nil
		}
		if !state.queueAudio(attachment) {
			result["audio_attached"] = false
			result["note"] = "The audio could not be attached because the per-message audio limit was reached."
			return result, nil
		}
		result["audio_attached"] = true
		result["note"] = "The audio content is attached to the conversation. Listen to it directly with your audio capability and answer based on what you hear. If asked to transcribe lyrics or speech, provide your best transcription directly from the audio."
		return result, nil
	}
	if strings.HasPrefix(snapshot.MimeType, "video/") {
		result["note"] = "No extracted text content is available for this media file."
		return result, nil
	}
	rows, err := s.files.GetFileChunks(ctx, dbfilesGetFileChunksParams(node.ID))
	if err != nil {
		return nil, err
	}
	excerpts := s.excerptsFromRows(rows, input.Query, maxChunks)
	result["excerpts"] = excerpts
	if len(excerpts) == 0 {
		result["note"] = "No extracted text chunks are available for this file. It may not be indexed yet."
	}
	return result, nil
}

func (s *Service) excerptsFromRows(rows []dbfiles.GetFileChunksRow, query string, maxChunks int) []map[string]any {
	type chunk struct {
		ordinal int
		page    *int32
		content string
		score   int
	}
	chunks := make([]chunk, 0, len(rows))
	terms := queryTerms(query)
	for _, row := range rows {
		if strings.TrimSpace(row.Content) == "" {
			continue
		}
		score := 0
		if len(terms) > 0 {
			lower := strings.ToLower(row.Content)
			for _, term := range terms {
				if strings.Contains(lower, term) {
					score++
				}
			}
		}
		chunks = append(chunks, chunk{ordinal: int(row.Ordinal), page: row.Page, content: row.Content, score: score})
	}
	if len(terms) > 0 {
		slicesSortChunks(chunks, func(a, b chunk) bool {
			if a.score != b.score {
				return a.score > b.score
			}
			return a.ordinal < b.ordinal
		})
	}
	if len(chunks) > maxChunks {
		chunks = chunks[:maxChunks]
	}
	out := make([]map[string]any, 0, len(chunks))
	for _, c := range chunks {
		entry := map[string]any{
			"ordinal": c.ordinal,
			"text":    truncateRunes(c.content, 1400),
		}
		if c.page != nil {
			entry["page"] = int(*c.page)
		}
		out = append(out, entry)
	}
	return out
}

func (s *Service) toolListRecentFiles(ctx *ai.ToolContext, input listCategoryInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > 20 {
		limit = 20
	}
	query := strings.TrimSpace(input.Query)
	fetchLimit := limit
	if query != "" {
		fetchLimit = 100
	}
	rows, err := s.nodes.ListRecentFilesForTool(ctx, nodes.ListRecentFilesForToolParams{
		UserID:   state.userID,
		PageSize: int32(fetchLimit),
	})
	if err != nil {
		return nil, err
	}
	files := make([]map[string]any, 0, min(len(rows), limit))
	for _, row := range rows {
		if len(files) >= limit {
			break
		}
		if !inScope(state.scope, row.Path, row.ID) {
			continue
		}
		if !matchesCategoryQuery(query, row.Name, row.Path) {
			continue
		}
		mimeType := ""
		if row.MimeType != nil {
			mimeType = *row.MimeType
		}
		size := int64(0)
		if row.SizeBytes != nil {
			size = *row.SizeBytes
		}
		snapshot := FileSnapshot{
			ID:          row.ID,
			Name:        row.Name,
			FileType:    searchengine.FileType(mimeType, row.Name),
			Extension:   searchengine.Extension(row.Name),
			MimeType:    mimeType,
			SizeBytes:   size,
			IndexStatus: row.IndexStatus,
			UploadedAt:  row.ModifiedAt.Time,
		}
		state.rememberFile(snapshot)
		entry := fileSnapshotMap(snapshot)
		s.attachNodeLinks(ctx, state, entry, snapshot.ID, string(nodes.NodeKindFile), snapshot.MimeType)
		entry["kind"] = string(nodes.NodeKindFile)
		entry["opened_at"] = row.OpenedAt.Time.Format(time.RFC3339)
		files = append(files, entry)
	}
	out := map[string]any{"files": files, "category": "recent"}
	if query != "" {
		out["query"] = query
	}
	return out, nil
}

func (s *Service) toolListStarred(ctx *ai.ToolContext, input listCategoryInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 30 {
		limit = 30
	}
	query := strings.TrimSpace(input.Query)
	fetchLimit := limit
	if query != "" {
		fetchLimit = 100
	}
	rows, err := s.nodes.ListStarredNodesForTool(ctx, nodes.ListStarredNodesForToolParams{
		UserID:   state.userID,
		PageSize: int32(fetchLimit),
	})
	if err != nil {
		return nil, err
	}
	files := make([]map[string]any, 0, min(len(rows), limit))
	folders := make([]map[string]any, 0)
	for _, row := range rows {
		if len(files)+len(folders) >= limit {
			break
		}
		if !inScope(state.scope, row.Path, row.ID) {
			continue
		}
		if !matchesCategoryQuery(query, row.Name, row.Path) {
			continue
		}
		item := map[string]any{
			"id":           strconv.FormatInt(row.ID, 10),
			"kind":         string(row.Kind),
			"name":         row.Name,
			"modified_at":  row.ModifiedAt.Time.Format(time.RFC3339),
			"index_status": row.IndexStatus,
		}
		if row.SizeBytes != nil {
			item["size_bytes"] = *row.SizeBytes
		}
		mimeType := ""
		if row.MimeType != nil {
			mimeType = *row.MimeType
			item["mime_type"] = mimeType
		}
		if row.Icon != nil {
			item["icon"] = *row.Icon
		}
		if row.Color != nil {
			item["color"] = *row.Color
		}
		if row.Kind == nodes.NodeKindFile {
			size := int64(0)
			if row.SizeBytes != nil {
				size = *row.SizeBytes
			}
			snapshot := FileSnapshot{
				ID:          row.ID,
				Name:        row.Name,
				FileType:    searchengine.FileType(mimeType, row.Name),
				Extension:   searchengine.Extension(row.Name),
				MimeType:    mimeType,
				SizeBytes:   size,
				IndexStatus: row.IndexStatus,
				UploadedAt:  row.ModifiedAt.Time,
			}
			state.rememberFile(snapshot)
		}
		s.attachNodeLinks(ctx, state, item, row.ID, string(row.Kind), mimeType)
		if row.Kind == nodes.NodeKindFolder {
			folders = append(folders, item)
		} else {
			files = append(files, item)
		}
	}
	out := map[string]any{"files": files, "folders": folders, "category": "starred"}
	if query != "" {
		out["query"] = query
	}
	return out, nil
}

func (s *Service) toolGetStorageUsage(ctx *ai.ToolContext, _ emptyInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	usage, err := s.storage.GetUserStorageUsage(ctx, state.userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return map[string]any{
				"used_bytes":      int64(0),
				"reserved_bytes":  int64(0),
				"quota_bytes":     nil,
				"available_bytes": nil,
			}, nil
		}
		return nil, err
	}
	out := map[string]any{
		"used_bytes":      usage.UsedBytes,
		"reserved_bytes":  usage.ReservedBytes,
		"quota_bytes":     nil,
		"available_bytes": nil,
	}
	if usage.QuotaBytes != nil {
		out["quota_bytes"] = *usage.QuotaBytes
		out["available_bytes"] = max(int64(0), *usage.QuotaBytes-usage.UsedBytes-usage.ReservedBytes)
	}
	return out, nil
}
