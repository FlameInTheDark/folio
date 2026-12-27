package chatservice

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode"

	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/filesearch"
	searchengine "github.com/FlameInTheDark/folio/internal/search"
	"github.com/firebase/genkit/go/ai"
)

func (s *Service) toolRagSearch(ctx *ai.ToolContext, input ragSearchInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return nil, failTool(ctx, "query is required")
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 6
	}
	if limit > 12 {
		limit = 12
	}
	if strings.TrimSpace(input.FolderID) != "" && strings.TrimSpace(input.FileID) != "" {
		return nil, failTool(ctx, "specify only one of folder_id or file_id")
	}

	var folderID *int64
	var fileID *int64
	if state.scope != nil {
		id := state.scope.NodeID
		if state.scope.Kind == "file" {
			fileID = &id
			if strings.TrimSpace(input.FolderID) != "" {
				return nil, failTool(ctx, "folder_id is not allowed when the conversation is scoped to a single file")
			}
		} else {
			folderID = &id
		}
	}

	if raw := strings.TrimSpace(input.FolderID); raw != "" {
		if state.scope != nil && state.scope.Kind == "file" {
			return nil, failTool(ctx, "folder_id is not allowed when the conversation is scoped to a single file")
		}
		id, err := parseToolID(raw)
		if err != nil {
			return nil, failTool(ctx, "invalid folder ID")
		}
		node, err := s.readableNode(ctx, state, id)
		if err != nil {
			if errors.Is(err, ErrScopeDenied) {
				return nil, failTool(ctx, "folder not found or inaccessible")
			}
			return nil, err
		}
		if node.Kind == nodes.NodeKindFile {
			return nil, failTool(ctx, "folder_id refers to a file, not a folder")
		}
		folderID = &id
		fileID = nil
	}
	if raw := strings.TrimSpace(input.FileID); raw != "" {
		node, err := s.resolveToolNode(ctx, state, raw)
		if err != nil {
			if errors.Is(err, ErrScopeDenied) {
				return nil, failTool(ctx, "file not found or inaccessible")
			}
			return nil, failTool(ctx, err.Error())
		}
		if node.Kind != nodes.NodeKindFile {
			return nil, failTool(ctx, "file_id refers to a folder, not a file")
		}
		id := node.ID
		fileID = &id
		folderID = nil
	}

	if s.search != nil && s.search.Available() {
		result, err := s.search.Retrieve(ctx, filesearch.Request{
			UserID:   state.userID,
			Query:    query,
			FolderID: folderID,
			FileID:   fileID,
			Limit:    limit,
		})
		if err == nil {
			return s.ragSearchResultPayload(ctx, state, result.Items), nil
		}
		if !errors.Is(err, filesearch.ErrAIUnavailable) && !errors.Is(err, filesearch.ErrUnableToEmbed) && !errors.Is(err, filesearch.ErrUnableToSearch) {
			if errors.Is(err, filesearch.ErrBadRequest) || errors.Is(err, filesearch.ErrInvalidFolder) {
				return nil, failTool(ctx, "invalid search request")
			}
			if errors.Is(err, filesearch.ErrFolderNotFound) || errors.Is(err, filesearch.ErrFileNotFound) ||
				errors.Is(err, filesearch.ErrFolderNotAllowed) || errors.Is(err, filesearch.ErrFileNotAllowed) {
				return nil, failTool(ctx, "search scope is not accessible")
			}
			return nil, err
		}
	}

	files, err := s.keywordSearchFiles(ctx, state, query, folderID, fileID, limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{"files": files, "mode": "keyword", "kind": "rag"}, nil
}

func (s *Service) ragSearchResultPayload(ctx context.Context, state *requestState, items []filesearch.Chunk) map[string]any {
	type group struct {
		file     map[string]any
		excerpts []map[string]any
	}
	groups := make([]*group, 0, min(len(items), 8))
	byFile := map[int64]*group{}
	for _, item := range items {
		snapshot := FileSnapshot{
			ID:          item.FileID,
			Name:        item.FileName,
			FileType:    item.FileType,
			Extension:   item.Extension,
			MimeType:    item.MimeType,
			SizeBytes:   item.SizeBytes,
			IndexStatus: item.IndexStatus,
			UploadedAt:  item.UploadedAt,
			Score:       item.Score,
		}
		g, ok := byFile[item.FileID]
		if !ok {
			state.rememberFile(snapshot)
			file := fileSnapshotMap(snapshot)
			s.attachNodeLinks(ctx, state, file, snapshot.ID, string(nodes.NodeKindFile), snapshot.MimeType)
			file["score"] = item.Score
			g = &group{file: file, excerpts: []map[string]any{}}
			byFile[item.FileID] = g
			groups = append(groups, g)
		}
		entry := map[string]any{
			"chunk_id": strconv.FormatInt(item.ChunkID, 10),
			"ordinal":  item.Ordinal,
			"text":     truncateRunes(item.Content, 1600),
			"score":    item.Score,
		}
		if item.Page != nil {
			entry["page"] = int(*item.Page)
		}
		g.excerpts = append(g.excerpts, entry)
	}
	out := make([]map[string]any, 0, len(groups))
	for _, g := range groups {
		g.file["excerpts"] = g.excerpts
		out = append(out, g.file)
	}
	return map[string]any{"files": out, "mode": "semantic", "kind": "rag"}
}

func (s *Service) toolSearchFiles(ctx *ai.ToolContext, input searchFilesInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return nil, failTool(ctx, "query is required")
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 5
	}
	if limit > 10 {
		limit = 10
	}

	var folderID *int64
	var fileID *int64
	if state.scope != nil {
		switch state.scope.Kind {
		case "file":
			id := state.scope.NodeID
			fileID = &id
			if strings.TrimSpace(input.FolderID) != "" {
				return nil, failTool(ctx, "folder_id is not allowed when the conversation is scoped to a single file")
			}
		default:
			id := state.scope.NodeID
			folderID = &id
		}
	}
	if strings.TrimSpace(input.FolderID) != "" {
		if fileID != nil {
			return nil, failTool(ctx, "folder_id is not allowed when the conversation is scoped to a single file")
		}
		id, err := parseToolID(input.FolderID)
		if err != nil {
			return nil, failTool(ctx, "invalid folder ID")
		}
		node, err := s.readableNode(ctx, state, id)
		if err != nil {
			if errors.Is(err, ErrScopeDenied) {
				return nil, failTool(ctx, "folder not found or inaccessible")
			}
			return nil, err
		}
		if node.Kind == nodes.NodeKindFile {
			return nil, failTool(ctx, "folder_id refers to a file, not a folder")
		}
		folderID = &id
	}

	matchedFolders := s.matchingFolders(ctx, state, query, folderID)
	if s.search != nil && s.search.Available() {
		result, err := s.search.Search(ctx, filesearch.Request{
			UserID:   state.userID,
			Query:    query,
			FolderID: folderID,
			FileID:   fileID,
			Limit:    limit,
		})
		if err == nil {
			payload := s.searchResultPayload(ctx, state, result.Items, query)
			payload["folders"] = matchedFolders
			return payload, nil
		}
		if !errors.Is(err, filesearch.ErrAIUnavailable) && !errors.Is(err, filesearch.ErrUnableToEmbed) && !errors.Is(err, filesearch.ErrUnableToSearch) {
			if errors.Is(err, filesearch.ErrBadRequest) || errors.Is(err, filesearch.ErrInvalidFolder) {
				return nil, failTool(ctx, "invalid search request")
			}
			if errors.Is(err, filesearch.ErrFolderNotFound) || errors.Is(err, filesearch.ErrFileNotFound) ||
				errors.Is(err, filesearch.ErrFolderNotAllowed) || errors.Is(err, filesearch.ErrFileNotAllowed) {
				return nil, failTool(ctx, "search scope is not accessible")
			}
			return nil, err
		}
	}

	files, err := s.keywordSearchFiles(ctx, state, query, folderID, fileID, limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{"files": files, "folders": matchedFolders, "mode": "keyword"}, nil
}

func (s *Service) matchingFolders(ctx context.Context, state *requestState, query string, folderID *int64) []map[string]any {
	out := make([]map[string]any, 0)
	if state.scope != nil && state.scope.Kind == "file" {
		return out
	}
	var target nodes.Node
	if folderID != nil {
		node, err := s.readableNode(ctx, state, *folderID)
		if err != nil {
			return out
		}
		target = node
	} else if state.scope != nil {
		node, err := s.readableNode(ctx, state, state.scope.NodeID)
		if err != nil {
			return out
		}
		target = node
	} else {
		root, err := s.nodes.GetRootNode(ctx, state.userID)
		if err != nil {
			return out
		}
		target = root
	}
	stop := map[string]bool{
		"folder": true, "folders": true, "directory": true, "directories": true, "dir": true,
		"show": true, "list": true, "find": true, "me": true, "my": true, "the": true,
		"a": true, "an": true, "in": true, "of": true, "with": true, "and": true,
		"or": true, "to": true, "inside": true, "containing": true, "called": true, "named": true,
	}
	terms := make([]string, 0, 4)
	for _, term := range queryTerms(query) {
		if !stop[term] {
			terms = append(terms, term)
		}
	}
	if len(terms) == 0 {
		return out
	}
	rows, err := s.nodes.ListAllSubtreeNodes(ctx, target.Path)
	if err != nil {
		return out
	}
	for _, row := range rows {
		if row.Kind != nodes.NodeKindFolder || row.ID == target.ID || row.DeletedAt.Valid {
			continue
		}
		name := strings.ToLower(row.Name)
		matched := true
		for _, term := range terms {
			if !strings.Contains(name, term) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		entry := map[string]any{
			"id":   strconv.FormatInt(row.ID, 10),
			"kind": string(row.Kind),
			"name": row.Name,
		}
		s.attachNodeLinks(ctx, state, entry, row.ID, string(row.Kind), "")
		out = append(out, entry)
		if len(out) >= 10 {
			break
		}
	}
	return out
}

func (s *Service) searchResultPayload(ctx context.Context, state *requestState, items []filesearch.File, query string) map[string]any {
	chunkIDs := make([]int64, 0, len(items)*3)
	for _, item := range items {
		for _, id := range item.ChunkIDs {
			if len(chunkIDs) < 30 {
				chunkIDs = append(chunkIDs, id)
			}
		}
	}
	chunksByID := map[int64]filesearchChunk{}
	if len(chunkIDs) > 0 {
		if rows, err := s.files.GetChunksByIDs(ctx, chunkIDs); err == nil {
			for _, row := range rows {
				chunksByID[row.ID] = filesearchChunk{
					page: row.Page, ordinal: int(row.Ordinal), content: row.Content,
				}
			}
		}
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		snapshot := snapshotFromSearchFile(item)
		state.rememberFile(snapshot)
		file := fileSnapshotMap(snapshot)
		s.attachNodeLinks(ctx, state, file, snapshot.ID, string(nodes.NodeKindFile), snapshot.MimeType)
		file["score"] = item.Score
		excerpts := make([]map[string]any, 0, len(item.ChunkIDs))
		for _, chunkID := range item.ChunkIDs {
			chunk, ok := chunksByID[chunkID]
			if !ok || strings.TrimSpace(chunk.content) == "" {
				continue
			}
			entry := map[string]any{
				"ordinal": chunk.ordinal,
				"text":    truncateRunes(chunk.content, 700),
			}
			if chunk.page != nil {
				entry["page"] = int(*chunk.page)
			}
			excerpts = append(excerpts, entry)
		}
		if len(excerpts) == 0 {
			excerpts = s.loadFileExcerpts(ctx, item.ID, query, 2)
		}
		file["excerpts"] = excerpts
		s.addMediaNote(file, snapshot)
		out = append(out, file)
	}
	return map[string]any{"files": out, "mode": "semantic"}
}

func (s *Service) keywordSearchFiles(
	ctx context.Context,
	state *requestState,
	query string,
	folderID, fileID *int64,
	limit int,
) ([]map[string]any, error) {
	if s.engine == nil {
		return nil, failTool(ctx, "file search is currently unavailable")
	}
	ownerID := state.userID
	pathPrefix := ""
	if state.scope != nil {
		ownerID = state.scope.OwnerID
		if state.scope.Kind != "file" {
			pathPrefix = state.scope.Path + "."
		}
	}
	if folderID != nil {
		node, err := s.nodes.GetNode(ctx, *folderID)
		if err != nil {
			return nil, failTool(ctx, "folder not found or inaccessible")
		}
		ownerID = node.OwnerID
		pathPrefix = node.Path + "."
	}
	if fileID != nil {
		node, err := s.nodes.GetNode(ctx, *fileID)
		if err != nil {
			return nil, failTool(ctx, "file not found or inaccessible")
		}
		ownerID = node.OwnerID
	}
	result, err := s.engine.Search(ctx, searchengine.Query{
		Text: query,
		Filter: searchengine.FileFilter{
			OwnerID:    ownerID,
			PathPrefix: pathPrefix,
		},
		Sort:   searchengine.SortRelevance,
		Order:  searchengine.SortDesc,
		Limit:  min(50, max(limit*3, 10)),
		Offset: 0,
	})
	if err != nil {
		return nil, failTool(ctx, "file search is currently unavailable")
	}
	ids := make([]int64, 0, len(result.Hits))
	for _, hit := range result.Hits {
		if fileID != nil && hit.Document.FileID != *fileID {
			continue
		}
		if pathPrefix != "" && !strings.HasPrefix(hit.Document.Path, pathPrefix) {
			continue
		}
		ids = append(ids, hit.Document.FileID)
	}
	statuses := map[int64]string{}
	if len(ids) > 0 {
		if rows, err := s.nodes.GetNodeIndexStatusesByIDs(ctx, ids); err == nil {
			for _, row := range rows {
				statuses[row.ID] = row.IndexStatus
			}
		}
	}
	out := make([]map[string]any, 0, limit)
	seen := map[int64]bool{}
	for _, hit := range result.Hits {
		doc := hit.Document
		if seen[doc.FileID] || len(out) >= limit {
			continue
		}
		if fileID != nil && doc.FileID != *fileID {
			continue
		}
		if pathPrefix != "" && !strings.HasPrefix(doc.Path, pathPrefix) {
			continue
		}
		seen[doc.FileID] = true
		snapshot := FileSnapshot{
			ID:          doc.FileID,
			Name:        doc.Name,
			FileType:    doc.FileType,
			Extension:   doc.Extension,
			MimeType:    doc.MimeType,
			SizeBytes:   doc.SizeBytes,
			IndexStatus: statuses[doc.FileID],
			UploadedAt:  doc.UploadedAt,
			Score:       hit.Score,
		}
		if snapshot.IndexStatus == "" {
			snapshot.IndexStatus = "skipped"
		}
		state.rememberFile(snapshot)
		entry := fileSnapshotMap(snapshot)
		s.attachNodeLinks(ctx, state, entry, snapshot.ID, string(nodes.NodeKindFile), snapshot.MimeType)
		entry["score"] = hit.Score
		entry["excerpts"] = s.loadFileExcerpts(ctx, doc.FileID, query, 2)
		s.addMediaNote(entry, snapshot)
		out = append(out, entry)
	}
	return out, nil
}

func (s *Service) loadFileExcerpts(ctx context.Context, fileID int64, query string, maxChunks int) []map[string]any {
	if maxChunks <= 0 {
		maxChunks = 4
	}
	if maxChunks > 8 {
		maxChunks = 8
	}
	rows, err := s.files.GetFileChunks(ctx, dbfilesGetFileChunksParams(fileID))
	if err != nil || len(rows) == 0 {
		return []map[string]any{}
	}
	return s.excerptsFromRows(rows, query, maxChunks)
}

// small generic helper to avoid importing sort just for this
func slicesSortChunks[T any](items []T, less func(a, b T) bool) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && less(items[j], items[j-1]); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func queryTerms(query string) []string {
	fields := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	terms := make([]string, 0, len(fields))
	for _, field := range fields {
		if len([]rune(field)) >= 2 {
			terms = append(terms, field)
		}
	}
	return terms
}

func matchesCategoryQuery(query, name, path string) bool {
	terms := queryTerms(query)
	if len(terms) == 0 {
		return true
	}
	haystack := strings.ToLower(name + " " + path)
	for _, term := range terms {
		if !strings.Contains(haystack, term) {
			return false
		}
	}
	return true
}

func dbfilesGetFileChunksParams(nodeID int64) dbfiles.GetFileChunksParams {
	return dbfiles.GetFileChunksParams{NodeID: nodeID, MaxChunks: 200}
}
