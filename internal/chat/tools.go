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
	node, err := s.getNode(ctx, id)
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
	allowed, err := s.canReadNode(ctx, id, state.userID)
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

type filesearchChunk struct {
	page    *int32
	ordinal int
	content string
}
