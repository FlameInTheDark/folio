package chatservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/filesearch"
	searchengine "github.com/FlameInTheDark/folio/internal/search"
	"github.com/firebase/genkit/go/ai"
	aitool "github.com/firebase/genkit/go/ai/tool"
	"github.com/firebase/genkit/go/genkit"
	"github.com/jackc/pgx/v5"
)

type requestStateKey struct{}

type requestState struct {
	userID         int64
	scope          *scopeContext
	timezone       string
	loc            *time.Location
	turnID         int64
	conversationID int64
	persisted      bool

	mu             sync.Mutex
	citations      map[int64]FileSnapshot
	citationOrder  []int64
	knownFiles     map[int64]FileSnapshot
	systemAdmin    bool
	traces         []ToolTrace
	attachedImages map[int64]bool
	pendingImages  []imageAttachment
	attachedAudios map[int64]bool
	pendingAudios  []audioAttachment
	toolSeq        atomic.Int64
}

func newRequestState(userID int64, scope *scopeContext) *requestState {
	return &requestState{
		userID:         userID,
		scope:          scope,
		timezone:       "UTC",
		loc:            time.UTC,
		citations:      map[int64]FileSnapshot{},
		knownFiles:     map[int64]FileSnapshot{},
		attachedImages: map[int64]bool{},
		attachedAudios: map[int64]bool{},
	}
}

func withRequestState(ctx context.Context, state *requestState) context.Context {
	return context.WithValue(ctx, requestStateKey{}, state)
}

func stateFromContext(ctx context.Context) *requestState {
	state, _ := ctx.Value(requestStateKey{}).(*requestState)
	return state
}

func (s *requestState) rememberFile(file FileSnapshot) {
	if file.ID == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rememberKnownFileLocked(file)
	if _, ok := s.citations[file.ID]; !ok {
		s.citationOrder = append(s.citationOrder, file.ID)
	}
	s.citations[file.ID] = file
}

func (s *requestState) rememberKnownFile(file FileSnapshot) {
	if s == nil || file.ID == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rememberKnownFileLocked(file)
}

func (s *requestState) rememberKnownFileLocked(file FileSnapshot) {
	if file.ID == 0 {
		return
	}
	if existing, ok := s.knownFiles[file.ID]; ok {
		if existing.Name != "" || file.Name == "" {
			return
		}
	}
	s.knownFiles[file.ID] = file
}

func (s *requestState) citationsList() []FileSnapshot {
	if s == nil {
		return []FileSnapshot{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	limit := min(len(s.citationOrder), 8)
	out := make([]FileSnapshot, 0, limit)
	for i := 0; i < limit; i++ {
		if file, ok := s.citations[s.citationOrder[i]]; ok {
			out = append(out, file)
		}
	}
	return out
}

func (s *requestState) tracesList() []ToolTrace {
	if s == nil {
		return []ToolTrace{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ToolTrace{}, s.traces...)
}

func (s *requestState) nextToolID() string {
	return fmt.Sprintf("call_%d", s.toolSeq.Add(1))
}

func (s *requestState) appendTrace(trace ToolTrace) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.traces = append(s.traces, trace)
}

func (s *requestState) emitToolEvent(emit func(Event) error, name string, data any) error {
	if emit == nil {
		return nil
	}
	return emit(Event{Name: name, Data: data})
}

func (s *requestState) wrapTool(
	ctx context.Context,
	params *ai.ToolParams,
	next ai.ToolNext,
	emit func(Event) error,
) (*ai.MultipartToolResponse, error) {
	id := s.nextToolID()
	toolName := params.Request.Name
	args := argumentsToMap(params.Request.Input)
	if err := s.emitToolEvent(emit, "tool_call", ToolCallEvent{
		ID: id, Name: toolName, Arguments: args, Status: "running",
	}); err != nil {
		return nil, err
	}
	started := time.Now()
	resp, err := next(ctx, params)
	status := "ok"
	errText := ""
	if err != nil {
		status = "error"
		errText = err.Error()
	}
	summary := summarizeToolResponse(toolName, resp)
	if status == "error" {
		summary = truncateRunes(errText, 160)
	}
	confirmation, resultNote := toolResponseMetadata(resp)
	s.appendTrace(ToolTrace{
		ID:           id,
		Name:         toolName,
		Arguments:    args,
		Status:       status,
		DurationMS:   time.Since(started).Milliseconds(),
		Error:        truncateRunes(errText, 500),
		Summary:      summary,
		ResultNote:   resultNote,
		Confirmation: confirmation,
	})
	if emitErr := s.emitToolEvent(emit, "tool_result", ToolResultEvent{
		ID: id, Name: toolName, Status: status, Summary: summary, Confirmation: confirmation,
	}); emitErr != nil {
		return resp, emitErr
	}
	return resp, err
}

func toolResponseMetadata(resp *ai.MultipartToolResponse) (*ToolConfirmation, string) {
	if resp == nil || resp.Output == nil {
		return nil, ""
	}
	raw, err := json.Marshal(resp.Output)
	if err != nil {
		return nil, ""
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, ""
	}
	var confirmation *ToolConfirmation
	if rawConfirmation, ok := out["confirmation"]; ok {
		if data, err := json.Marshal(rawConfirmation); err == nil {
			var parsed ToolConfirmation
			if err := json.Unmarshal(data, &parsed); err == nil && parsed.ID != "" {
				confirmation = &parsed
			}
		}
	}
	resultNote, _ := out["result_note"].(string)
	resultNote = truncateRunes(strings.TrimSpace(resultNote), 1600)
	return confirmation, resultNote
}

func argumentsToMap(input any) map[string]string {
	if input == nil {
		return nil
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil
	}
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil
	}
	out := make(map[string]string, len(args))
	for key, value := range args {
		switch v := value.(type) {
		case string:
			out[key] = truncateRunes(v, 500)
		case float64, bool:
			out[key] = fmt.Sprint(v)
		default:
			out[key] = truncateRunes(fmt.Sprintf("%v", v), 500)
		}
	}
	return out
}

func summarizeToolResponse(name string, resp *ai.MultipartToolResponse) string {
	if resp == nil {
		return ""
	}
	raw, err := json.Marshal(resp.Output)
	if err != nil {
		return ""
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return ""
	}
	length := func(key string) int {
		list, _ := out[key].([]any)
		return len(list)
	}
	switch name {
	case "rag_search":
		files, _ := out["files"].([]any)
		excerpts := 0
		for _, raw := range files {
			if item, ok := raw.(map[string]any); ok {
				list, _ := item["excerpts"].([]any)
				excerpts += len(list)
			}
		}
		if excerpts == 0 {
			return "Nothing found"
		}
		return countLabel(excerpts, "passage") + " from " + countLabel(len(files), "file")
	case "search_files", "list_recent_files", "list_starred":
		files, folders := length("files"), length("folders")
		switch {
		case files+folders == 0:
			return "Nothing found"
		case folders == 0:
			return countLabel(files, "file")
		case files == 0:
			return countLabel(folders, "folder")
		}
		return countLabel(files, "file") + " and " + countLabel(folders, "folder")
	case "list_folder":
		return countLabel(length("items"), "item")
	case "read_file":
		if excerpts := length("excerpts"); excerpts > 0 {
			return countLabel(excerpts, "passage")
		}
	case "load_skill":
		if name, ok := out["name"].(string); ok && name != "" {
			return "Loaded " + name + " skill"
		}
		return "Loaded skill"
	case "load_skill_file":
		return "Loaded skill file"
	case "list_calendars":
		return countLabel(length("items"), "calendar")
	case "list_calendar_events", "search_calendar_events":
		if count := length("items"); count > 0 {
			return countLabel(count, "event")
		}
		return "Nothing found"
	case "get_calendar_event":
		return "Event details"
	case "create_calendar_event":
		return eventToolSummary(out, "Created")
	case "update_calendar_event":
		return eventToolSummary(out, "Updated")
	case "duplicate_calendar_event":
		return eventToolSummary(out, "Duplicated")
	case "delete_calendar_event", "delete_calendar":
		if required, _ := out["confirmation_required"].(bool); required {
			return "Waiting for confirmation"
		}
		if name, ok := out["title"].(string); ok && strings.TrimSpace(name) != "" {
			return "Deleted \"" + truncateRunes(name, 60) + "\""
		}
		if name, ok := out["name"].(string); ok && strings.TrimSpace(name) != "" {
			return "Deleted \"" + truncateRunes(name, 60) + "\""
		}
		if name == "delete_calendar_event" {
			return "Event deleted"
		}
		return "Calendar deleted"
	case "create_calendar":
		return calendarToolSummary(out, "Created")
	case "update_calendar":
		return calendarToolSummary(out, "Updated")
	case "find_free_time":
		if count := length("slots"); count > 0 {
			return countLabel(count, "free slot")
		}
		return "No free time found"
	}
	return ""
}

func eventToolSummary(out map[string]any, verb string) string {
	if title, ok := out["title"].(string); ok && strings.TrimSpace(title) != "" {
		return verb + " \"" + truncateRunes(title, 60) + "\""
	}
	return verb + " event"
}

func calendarToolSummary(out map[string]any, verb string) string {
	if name, ok := out["name"].(string); ok && strings.TrimSpace(name) != "" {
		return verb + " \"" + truncateRunes(name, 60) + "\""
	}
	return verb + " calendar"
}

func countLabel(count int, noun string) string {
	if count == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", count, noun)
}

func (s *Service) toolMiddleware(state *requestState, emit func(Event) error) ai.Middleware {
	return ai.MiddlewareFunc(func(ctx context.Context) (*ai.Hooks, error) {
		return &ai.Hooks{
			WrapGenerate: func(ctx context.Context, params *ai.GenerateParams, next ai.GenerateNext) (*ai.ModelResponse, error) {
				state.injectPendingImages(params.Request)
				return next(ctx, params)
			},
			WrapTool: func(ctx context.Context, params *ai.ToolParams, next ai.ToolNext) (*ai.MultipartToolResponse, error) {
				return state.wrapTool(ctx, params, next, emit)
			},
		}, nil
	})
}

func (s *Service) defineTools() {
	if s.g == nil {
		return
	}
	s.tools = []ai.ToolRef{
		genkit.DefineTool(s.g, "rag_search",
			"Retrieve the most relevant indexed passages (RAG) from the user's files to answer content questions. Use this when asked what documents say, to summarize or compare files, or to find facts across file contents. Returns focused excerpts with file IDs, names, excerpts, page numbers, and relevance scores.",
			s.toolRagSearch),
		genkit.DefineTool(s.g, "search_files",
			"Find files by name, topic, or type, and also find folders whose names match the query. Returns matching files (with IDs, short excerpts, readable paths, and breadcrumbs) and matching folders (with IDs, readable paths, and breadcrumbs). Use this to locate a named file or folder; use list_folder to browse or walk directory contents; prefer rag_search when you need document passages to answer a content question.",
			s.toolSearchFiles),
		genkit.DefineTool(s.g, "list_folder",
			"List folders and files directly inside a folder. Use an empty folder_id for the user's root folder, or pass a folder item's numeric id to walk into that directory. Returns IDs, kinds (folder/file), names, sizes, MIME types, AI index status, readable paths, and breadcrumbs for each item, including child folders.",
			s.toolListFolder),
		genkit.DefineTool(s.g, "get_file_details",
			"Get metadata and location details for one file or folder, including its readable path, breadcrumb segments with IDs, size, MIME type, modification time, and index status.",
			s.toolGetFileDetails),
		genkit.DefineTool(s.g, "read_file",
			"Read one file by its numeric ID. For text, PDF, and document files returns relevant text excerpts. For image files, attaches the image itself so you can inspect it with vision. For audio files, attaches the audio itself so you can listen and transcribe or describe what you hear. Always pass the numeric id from a listing/search result, never the file name.",
			s.toolReadFile),
		genkit.DefineTool(s.g, "list_recent_files",
			"List or search the user's Recent files: files they recently opened, newest first. Omit query to list all recent files; pass query to filter recent files by name or path. Use this whenever the user asks about recent/recently opened files. Returns files with IDs, opened_at, readable paths, and breadcrumbs.",
			s.toolListRecentFiles),
		genkit.DefineTool(s.g, "list_starred",
			"List or search the user's Starred files and folders. Omit query to list all starred items; pass query to filter starred items by name or path. Use this whenever the user asks about starred/favorite files or folders. Returns starred files and folders separately, with IDs, readable paths, and breadcrumbs.",
			s.toolListStarred),
		genkit.DefineTool(s.g, "get_storage_usage",
			"Get the current user's storage usage, reserved bytes, and quota.",
			s.toolGetStorageUsage),
		genkit.DefineTool(s.g, "load_skill",
			"Load the full instructions for a named skill. Call this when the user's request matches a skill description from the system prompt, then follow the returned instructions together with the normal rules. Returns the skill instructions and supporting file names.",
			s.toolLoadSkill),
		genkit.DefineTool(s.g, "load_skill_file",
			"Read a supporting text file referenced by a loaded skill. Pass the skill name and the relative file path returned by load_skill.",
			s.toolLoadSkillFile),
		genkit.DefineTool(s.g, "list_calendars",
			"List calendars accessible to the current user. Returns IDs, names, descriptions, colors, timezones, roles, and which calendar is default/read-only. Use this before creating an event when the target calendar is unclear.",
			s.toolListCalendars),
		genkit.DefineTool(s.g, "list_calendar_events",
			"List expanded calendar event occurrences in a time range across all accessible calendars or one calendar. Defaults to upcoming events for the next 30 days. Returns event IDs, calendar info, titles, times, timezones, recurrence IDs, and editability. Use search_calendar_events to find events by topic.",
			s.toolListCalendarEvents),
		genkit.DefineTool(s.g, "search_calendar_events",
			"Search calendar event occurrences by keywords in the title, description, location, URL, or categories. Defaults to a window around today (30 days back to 90 days ahead); pass start and end for another period. Returns matching occurrences with event IDs and recurrence IDs for editing.",
			s.toolSearchCalendarEvents),
		genkit.DefineTool(s.g, "get_calendar_event",
			"Get full details for one calendar event by its numeric event ID, including description, location, URL, timezone, reminders, categories, RRULE, visibility, status, and editability.",
			s.toolGetCalendarEvent),
		genkit.DefineTool(s.g, "create_calendar_event",
			"Create a calendar event immediately when the user asks for it. Requires title and start; end defaults to one hour later (or one day for all-day events). Uses the default calendar when calendar_id is omitted and the user's timezone when timezone is omitted. Supports location, URL, reminders, categories, recurrence, status, transparency, and visibility.",
			s.toolCreateCalendarEvent),
		genkit.DefineTool(s.g, "update_calendar_event",
			"Update an existing calendar event immediately. Search or list first to get the numeric event ID; never guess IDs. For recurring events set scope to series, occurrence, or following and include recurrence_id for occurrence/following.",
			s.toolUpdateCalendarEvent),
		genkit.DefineTool(s.g, "delete_calendar_event",
			"Delete a calendar event or recurring occurrence. Call this once with the exact event_id, scope, and recurrence_id when the user asks to delete; it does NOT delete immediately and instead shows an interactive confirmation card with Confirm and Cancel buttons in the chat UI. Do not ask the user for permission in text and do not call this tool again: the user confirms or cancels by clicking the card. Set scope to series, occurrence, or following and include recurrence_id for occurrence/following.",
			s.toolDeleteCalendarEvent),
		genkit.DefineTool(s.g, "duplicate_calendar_event",
			"Duplicate an existing calendar event by its numeric event ID. Returns the new event details.",
			s.toolDuplicateCalendarEvent),
		genkit.DefineTool(s.g, "create_calendar",
			"Create a new calendar owned by the current user. Requires a name; supports description, color, timezone, and transparency.",
			s.toolCreateCalendar),
		genkit.DefineTool(s.g, "update_calendar",
			"Update calendar metadata such as name, description, color, timezone, or transparency. Requires calendar owner access.",
			s.toolUpdateCalendar),
		genkit.DefineTool(s.g, "delete_calendar",
			"Delete a calendar and its events. Call this once with the exact calendar_id when the user asks to delete; it does NOT delete immediately and instead shows an interactive confirmation card with Confirm and Cancel buttons in the chat UI. Do not ask the user for permission in text and do not call this tool again: the user confirms or cancels by clicking the card. Requires owner access.",
			s.toolDeleteCalendar),
		genkit.DefineTool(s.g, "find_free_time",
			"Find free time intervals in a date range for a requested duration, considering busy/opaque events across accessible calendars or one calendar. Optionally restrict to daily working hours such as 09:00 to 18:00.",
			s.toolFindFreeTime),
	}
}

func toolState(ctx *ai.ToolContext) (*requestState, error) {
	state := stateFromContext(ctx)
	if state == nil {
		return nil, errors.New("missing chat request context")
	}
	return state, nil
}

func failTool(ctx context.Context, message string) error {
	return aitool.Fail(ctx, errors.New(message))
}

func parseToolID(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, errors.New("ID is required")
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid ID")
	}
	return id, nil
}

func (s *Service) readableNode(ctx context.Context, state *requestState, id int64) (nodes.Node, error) {
	node, err := s.nodes.GetNode(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, ErrScopeDenied
		}
		return nodes.Node{}, err
	}
	if node.DeletedAt.Valid {
		return nodes.Node{}, ErrScopeDenied
	}
	if state.scope != nil {
		if state.scope.Kind == "file" {
			if node.ID != state.scope.NodeID {
				return nodes.Node{}, ErrScopeDenied
			}
		} else if node.ID != state.scope.NodeID && !strings.HasPrefix(node.Path, state.scope.Path+".") {
			return nodes.Node{}, ErrScopeDenied
		}
	}
	allowed, err := s.nodes.CanReadNode(ctx, nodes.CanReadNodeParams{NodeID: id, UserID: state.userID})
	if err != nil {
		return nodes.Node{}, err
	}
	if !allowed {
		return nodes.Node{}, ErrScopeDenied
	}
	return node, nil
}

// resolveToolNode resolves a tool's id argument. Numeric IDs are preferred.
// If the model passed a filename or base name instead, it is resolved against
// files already shown in this request, and ACL/scope checks still apply.
func (s *Service) resolveToolNode(ctx context.Context, state *requestState, raw string) (nodes.Node, error) {
	value := strings.TrimSpace(raw)
	if id, err := parseToolID(value); err == nil {
		return s.readableNode(ctx, state, id)
	}
	ids := state.findKnownFileIDs(value)
	switch len(ids) {
	case 0:
		return nodes.Node{}, errors.New("invalid ID: use the numeric id from a list_folder or search_files result, not a file name")
	case 1:
		return s.readableNode(ctx, state, ids[0])
	default:
		return nodes.Node{}, errors.New("ambiguous file name: use the numeric id from the listing")
	}
}

func (s *Service) snapshotForNode(ctx context.Context, node nodes.Node) FileSnapshot {
	mimeType := ""
	if node.MimeType != nil {
		mimeType = *node.MimeType
	}
	size := int64(0)
	if node.SizeBytes != nil {
		size = *node.SizeBytes
	}
	status, err := s.files.GetNodeIndexStatus(ctx, node.ID)
	if err != nil {
		status = "skipped"
	}
	return FileSnapshot{
		ID:          node.ID,
		Name:        node.Name,
		FileType:    searchengine.FileType(mimeType, node.Name),
		Extension:   searchengine.Extension(node.Name),
		MimeType:    mimeType,
		SizeBytes:   size,
		IndexStatus: status,
		UploadedAt:  node.ModifiedAt.Time,
	}
}

func (s *Service) addMediaNote(out map[string]any, snapshot FileSnapshot) {
	if isImageMime(snapshot.MimeType) {
		if s.config().VisionEnabled {
			out["media_note"] = "This is an image. Call read_file with this file's numeric id to attach the image for visual inspection."
		} else {
			out["media_note"] = "Vision is not enabled for the configured model; only metadata is available."
		}
		return
	}
	if strings.HasPrefix(snapshot.MimeType, "audio/") {
		if s.config().AudioEnabled {
			out["media_note"] = "This is an audio file. Call read_file with this file's numeric id to attach the audio for listening, transcription, or description."
		} else {
			out["media_note"] = "Audio understanding is not enabled for the configured model; only metadata is available."
		}
	}
}

func snapshotFromSearchFile(file filesearch.File) FileSnapshot {
	return FileSnapshot{
		ID:               file.ID,
		Name:             file.Name,
		FileType:         file.FileType,
		Extension:        file.Extension,
		MimeType:         file.MimeType,
		SizeBytes:        file.SizeBytes,
		IndexStatus:      file.IndexStatus,
		UploadedAt:       file.UploadedAt,
		Score:            file.Score,
		TimestampSeconds: file.TimestampSeconds,
	}
}

func fileSnapshotMap(file FileSnapshot) map[string]any {
	out := map[string]any{
		"id":           strconv.FormatInt(file.ID, 10),
		"name":         file.Name,
		"file_type":    file.FileType,
		"extension":    file.Extension,
		"mime_type":    file.MimeType,
		"size_bytes":   file.SizeBytes,
		"index_status": file.IndexStatus,
		"uploaded_at":  file.UploadedAt.Format(time.RFC3339),
		"is_image":     isImageMime(file.MimeType),
	}
	if file.TimestampSeconds != nil {
		out["timestamp_seconds"] = *file.TimestampSeconds
	}
	return out
}

func inScope(scope *scopeContext, path string, nodeID int64) bool {
	if scope == nil {
		return true
	}
	if scope.Kind == "file" {
		return nodeID == scope.NodeID
	}
	return nodeID == scope.NodeID || path == scope.Path || strings.HasPrefix(path, scope.Path+".")
}

// --- Tool inputs ---

type searchFilesInput struct {
	Query    string `json:"query" jsonschema_description:"Natural language description or keywords describing the files to find."`
	FolderID string `json:"folder_id,omitempty" jsonschema_description:"Optional folder ID to search inside, including subfolders."`
	Limit    int    `json:"limit,omitempty" jsonschema_description:"Maximum number of files to return, 1 to 10. Default 5."`
}

type ragSearchInput struct {
	Query    string `json:"query" jsonschema_description:"Natural-language question or topic to retrieve relevant document passages for."`
	FolderID string `json:"folder_id,omitempty" jsonschema_description:"Optional folder ID to restrict retrieval to that folder and its subfolders."`
	FileID   string `json:"file_id,omitempty" jsonschema_description:"Optional file ID to restrict retrieval to one file."`
	Limit    int    `json:"limit,omitempty" jsonschema_description:"Maximum number of passages to return, 1 to 12. Default 6."`
}

type listFolderInput struct {
	FolderID string `json:"folder_id,omitempty" jsonschema_description:"Folder ID to list. Omit to list the user's root folder, or the selected folder scope."`
	Limit    int    `json:"limit,omitempty" jsonschema_description:"Maximum number of items to return, 1 to 50. Default 30."`
}

type getFileDetailsInput struct {
	FileID string `json:"file_id" jsonschema_description:"The file or folder's numeric ID copied from a previous tool result (the id field), as a numeric string. Never pass a file name."`
}

type readFileInput struct {
	FileID    string `json:"file_id" jsonschema_description:"The file's numeric ID copied from a previous tool result (the id field), as a numeric string. Never pass a file name."`
	Query     string `json:"query,omitempty" jsonschema_description:"Optional words to focus on the most relevant text excerpts."`
	MaxChunks int    `json:"max_chunks,omitempty" jsonschema_description:"Maximum number of text excerpts, 1 to 8. Default 4."`
}

type listCategoryInput struct {
	Query string `json:"query,omitempty" jsonschema_description:"Optional search terms to filter by file or folder name or path. Omit to list all items in the category."`
	Limit int    `json:"limit,omitempty" jsonschema_description:"Maximum number of items to return."`
}

type emptyInput struct{}

// --- Tools ---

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

type filesearchChunk struct {
	page    *int32
	ordinal int
	content string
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
