package chatservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	chatdb "github.com/FlameInTheDark/folio/internal/database/chat"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/database/settings"
	"github.com/firebase/genkit/go/ai"
	"github.com/jackc/pgx/v5"
)

func (s *Service) RecoverInterrupted(ctx context.Context) error {
	if s == nil {
		return nil
	}
	return s.chatQ.FailAllStreamingTurns(ctx)
}

func (s *Service) saveHistory(ctx context.Context, uid int64) (bool, error) {
	var row settings.UserSetting
	var err error
	if s.prefs != nil {
		row, err = s.prefs.Row(ctx, uid)
	} else {
		row, err = s.settings.GetUserSettings(ctx, uid)
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return true, nil
		}
		return false, err
	}
	var parsed struct {
		AI struct {
			SaveSearchHistory *bool `json:"save_search_history"`
		} `json:"ai"`
	}
	if err := json.Unmarshal(row.Settings, &parsed); err != nil {
		return true, nil
	}
	if parsed.AI.SaveSearchHistory == nil {
		return true, nil
	}
	return *parsed.AI.SaveSearchHistory, nil
}

func (s *Service) ListConversations(ctx context.Context, uid int64, limit int, mode string) ([]Conversation, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	if mode != "" && mode != "files" && mode != "chat" {
		return nil, ErrBadRequest
	}
	rows, err := s.chatQ.ListConversations(ctx, chatdb.ListConversationsParams{
		OwnerID:  uid,
		Mode:     mode,
		PageSize: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	items := make([]Conversation, 0, len(rows))
	for _, row := range rows {
		items = append(items, Conversation{
			ID:           row.ID,
			Mode:         row.Mode,
			Title:        row.Title,
			LastQuestion: row.LastQuestion,
			TurnCount:    row.TurnCount,
			CreatedAt:    row.CreatedAt.Time,
			UpdatedAt:    row.UpdatedAt.Time,
		})
	}
	return items, nil
}

func (s *Service) GetConversation(ctx context.Context, uid, conversationID int64) (ConversationDetail, error) {
	conv, err := s.chatQ.GetConversationForOwner(ctx, chatdb.GetConversationForOwnerParams{
		ID:      conversationID,
		OwnerID: uid,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ConversationDetail{}, ErrNotFound
		}
		return ConversationDetail{}, err
	}
	rows, err := s.chatQ.ListTurns(ctx, conversationID)
	if err != nil {
		return ConversationDetail{}, err
	}
	turns := make([]Turn, 0, len(rows))
	mode := "chat"
	for i, row := range rows {
		turn := turnFromRow(row)
		if i == 0 && turn.Mode != "" {
			mode = turn.Mode
		}
		turn.Answer = s.normalizeAnswerLinks(ctx, uid, nil, turn.Citations, turn.Scope, turn.Answer)
		turns = append(turns, turn)
	}
	return ConversationDetail{
		Conversation: Conversation{
			ID:        conv.ID,
			Mode:      mode,
			Title:     conv.Title,
			TurnCount: int64(len(turns)),
			CreatedAt: conv.CreatedAt.Time,
			UpdatedAt: conv.UpdatedAt.Time,
		},
		Turns: turns,
	}, nil
}

func (s *Service) RenameConversation(ctx context.Context, uid, conversationID int64, title string) (Conversation, error) {
	title = cleanTitle(title)
	if title == "" {
		return Conversation{}, ErrBadRequest
	}
	conv, err := s.chatQ.UpdateConversationTitle(ctx, chatdb.UpdateConversationTitleParams{
		Title:   title,
		ID:      conversationID,
		OwnerID: uid,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Conversation{}, ErrNotFound
		}
		return Conversation{}, err
	}
	mode, err := s.chatQ.GetConversationFirstTurnMode(ctx, conv.ID)
	if err != nil || mode == "" {
		mode = "chat"
	}
	return Conversation{
		ID:        conv.ID,
		Mode:      mode,
		Title:     conv.Title,
		CreatedAt: conv.CreatedAt.Time,
		UpdatedAt: conv.UpdatedAt.Time,
	}, nil
}

func (s *Service) DeleteConversation(ctx context.Context, uid, conversationID int64) error {
	n, err := s.chatQ.DeleteConversation(ctx, chatdb.DeleteConversationParams{
		ID:      conversationID,
		OwnerID: uid,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) DeleteAllConversations(ctx context.Context, uid int64) error {
	return s.chatQ.DeleteUserConversations(ctx, uid)
}

func (s *Service) scopeContextBlock(ctx context.Context, r *PreparedChat, state *requestState) string {
	if r.scopeCtx == nil || state == nil {
		return ""
	}
	node, err := s.readableNode(ctx, state, r.scopeCtx.NodeID)
	if err != nil {
		return ""
	}
	if node.Kind == nodes.NodeKindFile {
		snapshot := s.snapshotForNode(ctx, node)
		state.rememberFile(snapshot)
		pathInfo := s.pathInfoForNode(ctx, state.userID, node.ID)
		var b strings.Builder
		fmt.Fprintf(&b, "Selected file: %s (id %d)\n", snapshot.Name, snapshot.ID)
		fmt.Fprintf(&b, "Readable path: %s\n", pathInfo.Path)
		if link := breadcrumbLink(node.ID, pathInfo.Path); link != "" {
			fmt.Fprintf(&b, "Path link: %s\n", link)
		}
		fmt.Fprintf(&b, "MIME type: %s; type: %s; size: %d bytes; index status: %s\n",
			snapshot.MimeType, snapshot.FileType, snapshot.SizeBytes, snapshot.IndexStatus)
		if isImageMime(snapshot.MimeType) {
			if s.config().VisionEnabled && s.blobs != nil {
				attachment, err := s.imageAttachmentForNode(ctx, node)
				if err == nil && state.queueImage(attachment) {
					b.WriteString("The actual image content is attached to the user's message. Inspect it directly with your vision capability. Do not say that you can only see metadata or cannot view images.\n")
				} else {
					if err != nil {
						slog.Warn("unable to attach scoped chat image",
							slog.Int64("node_id", node.ID),
							slog.String("error", err.Error()),
						)
					}
					b.WriteString("Image content could not be attached for visual inspection. Only metadata is available.\n")
				}
			} else {
				b.WriteString("Vision is not enabled for the configured chat model. Only metadata is available.\n")
			}
			return b.String()
		}
		if strings.HasPrefix(snapshot.MimeType, "audio/") {
			if s.config().AudioEnabled && s.blobs != nil {
				attachment, err := s.audioAttachmentForNode(ctx, node)
				if err == nil && state.queueAudio(attachment) {
					b.WriteString("The actual audio content is attached to the user's message. Listen to it directly with your audio capability. If asked to transcribe lyrics, speech, or describe the audio, answer from what you hear. Do not say that you can only access metadata or cannot read audio.\n")
				} else {
					if err != nil {
						slog.Warn("unable to attach scoped chat audio",
							slog.Int64("node_id", node.ID),
							slog.String("error", err.Error()),
						)
					}
					b.WriteString("Audio content could not be attached for listening. Only metadata is available.\n")
				}
			} else {
				b.WriteString("Audio understanding is not enabled for the configured chat model. Only metadata is available.\n")
			}
			return b.String()
		}
		if strings.HasPrefix(snapshot.MimeType, "video/") {
			b.WriteString("Video content is not extracted as text. Only metadata is available.\n")
			return b.String()
		}
		rows, err := s.files.GetFileChunks(ctx, dbfilesGetFileChunksParams(node.ID))
		if err == nil {
			excerpts := s.excerptsFromRows(rows, "", 6)
			if len(excerpts) > 0 {
				b.WriteString("Extracted content excerpts from this file:\n")
				for i, excerpt := range excerpts {
					text, _ := excerpt["text"].(string)
					if page, ok := excerpt["page"]; ok {
						fmt.Fprintf(&b, "[Excerpt %d, page %v]\n%s\n", i+1, page, text)
					} else {
						fmt.Fprintf(&b, "[Excerpt %d]\n%s\n", i+1, text)
					}
				}
			} else {
				b.WriteString("No extracted text chunks are available yet; use the file metadata and tools.\n")
			}
		}
		return b.String()
	}

	pathInfo := s.pathInfoForNode(ctx, state.userID, node.ID)
	var b strings.Builder
	fmt.Fprintf(&b, "Selected folder: %s (id %d)\n", node.Name, node.ID)
	fmt.Fprintf(&b, "Readable path: %s\n", pathInfo.Path)
	if link := breadcrumbLink(node.ID, pathInfo.Path); link != "" {
		fmt.Fprintf(&b, "Path link: %s\n", link)
	}
	rows, err := s.nodes.ListChildrenForTool(ctx, nodes.ListChildrenForToolParams{
		ParentID: node.ID,
		PageSize: 50,
	})
	if err == nil && len(rows) > 0 {
		b.WriteString("Direct children:\n")
		for _, row := range rows {
			kind := string(row.Kind)
			if row.SizeBytes != nil {
				fmt.Fprintf(&b, "- [%s] %s (id %d, %d bytes)\n", kind, row.Name, row.ID, *row.SizeBytes)
			} else {
				fmt.Fprintf(&b, "- [%s] %s (id %d)\n", kind, row.Name, row.ID)
			}
		}
	}
	return b.String()
}

func (s *Service) systemPrompt(r *PreparedChat, scopeContext string) string {
	loc := time.UTC
	timezone := "UTC"
	if r != nil && r.loc != nil {
		loc = r.loc
		if strings.TrimSpace(r.timezone) != "" {
			timezone = r.timezone
		} else {
			timezone = loc.String()
		}
	}
	now := time.Now().In(loc)
	var scope *Scope
	if r != nil {
		scope = r.scope
	}
	data := systemPromptData{
		Today:        now.Format("2006-01-02"),
		CurrentTime:  now.Format("Monday, 2006-01-02 15:04 MST (UTC-07:00)"),
		Timezone:     timezone,
		Scope:        scope,
		ScopeContext: strings.TrimSpace(scopeContext),
		Skills:       s.visibleSkills(r != nil && r.systemAdmin),
	}
	var b strings.Builder
	if err := parsedSystemPrompt.Execute(&b, data); err != nil {
		return "You are Folio AI, a helpful assistant inside a personal file manager. Use tools to inspect files and answer in clear Markdown."
	}
	return strings.TrimSpace(b.String()) + "\n"
}

func toolHistoryNote(traces []ToolTrace) string {
	parts := make([]string, 0, 4)
	for _, trace := range traces {
		note := strings.TrimSpace(trace.ResultNote)
		if note == "" {
			continue
		}
		parts = append(parts, note)
		if len(parts) >= 6 {
			break
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return truncateRunes("Tool result context (reuse these exact IDs for follow-up actions):\n- "+strings.Join(parts, "\n- "), 2400)
}

func (s *Service) historyMessages(ctx context.Context, r *PreparedChat, state *requestState) ([]*ai.Message, error) {
	type item struct {
		mode      string
		question  string
		answer    string
		results   []FileSnapshot
		cites     []FileSnapshot
		toolCalls []ToolTrace
	}
	var items []item
	if r.persisted {
		rows, err := s.chatQ.ListTurns(ctx, r.conversationID)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.ID == r.turnID || row.Status != "completed" {
				continue
			}
			turn := turnFromRow(row)
			items = append(items, item{
				mode:      turn.Mode,
				question:  turn.Question,
				answer:    turn.Answer,
				results:   turn.Results,
				cites:     turn.Citations,
				toolCalls: turn.ToolCalls,
			})
		}
	} else {
		for _, h := range r.history {
			items = append(items, item{
				mode:      h.Mode,
				question:  h.Question,
				answer:    h.Answer,
				results:   h.Results,
				cites:     h.Citations,
				toolCalls: h.ToolCalls,
			})
		}
	}
	cfg := s.config()
	if len(items) > cfg.HistoryTurns {
		items = items[len(items)-cfg.HistoryTurns:]
	}
	groups := make([][]*ai.Message, 0, len(items))
	for _, it := range items {
		q := truncateRunes(strings.TrimSpace(it.question), 2000)
		if q == "" {
			continue
		}
		for _, file := range it.results {
			state.rememberKnownFile(file)
		}
		for _, file := range it.cites {
			state.rememberKnownFile(file)
		}
		if it.mode == "files" {
			var names []string
			for _, f := range it.results {
				if len(names) < 8 {
					names = append(names, s.historyFileRef(ctx, state, f))
				}
			}
			if len(names) == 0 {
				names = []string{"no files found"}
			}
			groups = append(groups, []*ai.Message{
				ai.NewUserTextMessage("Search my files for: " + q),
				ai.NewModelTextMessage("Matched files: " + strings.Join(names, "; ")),
			})
			continue
		}
		a := truncateRunes(strings.TrimSpace(it.answer), 4000)
		notes := toolHistoryNote(it.toolCalls)
		if a == "" && notes == "" {
			continue
		}
		if refs := s.referencedFilesNote(ctx, state, it.cites); refs != "" {
			if a != "" {
				a += "\n\n"
			}
			a += refs
		}
		if notes != "" {
			if a != "" {
				a += "\n\n"
			}
			a += notes
		}
		groups = append(groups, []*ai.Message{
			ai.NewUserTextMessage(q),
			ai.NewModelTextMessage(a),
		})
	}

	var chosen [][]*ai.Message
	total := 0
	for i := len(groups) - 1; i >= 0; i-- {
		chars := 0
		for _, m := range groups[i] {
			chars += utf8.RuneCountInString(m.Text())
		}
		if total+chars > cfg.HistoryChars && len(chosen) > 0 {
			break
		}
		chosen = append(chosen, groups[i])
		total += chars
	}
	out := make([]*ai.Message, 0)
	for i := len(chosen) - 1; i >= 0; i-- {
		out = append(out, chosen[i]...)
	}
	return out, nil
}

func (s *Service) historyFileRef(ctx context.Context, state *requestState, file FileSnapshot) string {
	if file.ID == 0 {
		return file.Name
	}
	info := s.pathInfoForNode(ctx, state.userID, file.ID)
	if info.Path != "" && info.Path != "file" {
		if link := breadcrumbLink(file.ID, info.Path); link != "" {
			return fmt.Sprintf("%s (id %d) - path: %s - breadcrumb link: %s", file.Name, file.ID, info.Path, link)
		}
		return fmt.Sprintf("%s (id %d) - path: %s", file.Name, file.ID, info.Path)
	}
	return fmt.Sprintf("%s (id %d)", file.Name, file.ID)
}

func (s *Service) referencedFilesNote(ctx context.Context, state *requestState, files []FileSnapshot) string {
	if len(files) == 0 {
		return ""
	}
	seen := map[int64]bool{}
	refs := make([]string, 0, min(len(files), 8))
	for _, file := range files {
		if file.ID == 0 || seen[file.ID] {
			continue
		}
		seen[file.ID] = true
		refs = append(refs, s.historyFileRef(ctx, state, file))
		if len(refs) >= 8 {
			break
		}
	}
	if len(refs) == 0 {
		return ""
	}
	return "Files referenced in this turn: " + strings.Join(refs, "; ") + ". Use these exact numeric IDs for tools and these exact readable paths when referring to their locations. When showing a location, copy the breadcrumb link exactly; never write the path as plain text."
}

func turnFromRow(row chatdb.AiTurn) Turn {
	turn := Turn{
		ID:             row.ID,
		ConversationID: row.ConversationID,
		Ordinal:        int(row.Ordinal),
		Mode:           row.Mode,
		Question:       row.Question,
		Status:         row.Status,
		Answer:         row.Answer,
		Error:          row.Error,
		Results:        []FileSnapshot{},
		Citations:      []FileSnapshot{},
		ToolCalls:      []ToolTrace{},
		Model:          row.Model,
		CreatedAt:      row.CreatedAt.Time,
		UpdatedAt:      row.UpdatedAt.Time,
	}
	if len(row.Scope) > 0 && string(row.Scope) != "{}" && string(row.Scope) != "null" {
		var scope Scope
		if err := json.Unmarshal(row.Scope, &scope); err == nil && scope.NodeID != 0 {
			turn.Scope = &scope
		}
	}
	if len(row.Results) > 0 {
		_ = json.Unmarshal(row.Results, &turn.Results)
		if turn.Results == nil {
			turn.Results = []FileSnapshot{}
		}
	}
	if len(row.Citations) > 0 {
		_ = json.Unmarshal(row.Citations, &turn.Citations)
		if turn.Citations == nil {
			turn.Citations = []FileSnapshot{}
		}
	}
	if len(row.ToolCalls) > 0 {
		_ = json.Unmarshal(row.ToolCalls, &turn.ToolCalls)
		if turn.ToolCalls == nil {
			turn.ToolCalls = []ToolTrace{}
		}
	}
	if len(row.Usage) > 0 {
		_ = json.Unmarshal(row.Usage, &turn.Usage)
	}
	return turn
}

func marshalScope(scope *Scope) []byte {
	if scope == nil {
		return []byte("{}")
	}
	raw, err := json.Marshal(scope)
	if err != nil {
		return []byte("{}")
	}
	return raw
}

func makeTitle(question string) string {
	title := cleanTitle(question)
	if title == "" {
		return "New chat"
	}
	return title
}

func cleanTitle(title string) string {
	title = strings.Join(strings.Fields(strings.TrimSpace(title)), " ")
	return truncateRunes(title, 80)
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit])
}

func normalizeHistory(input []HistoryTurn, maxTurns int) []HistoryTurn {
	if maxTurns <= 0 {
		maxTurns = 20
	}
	if len(input) > maxTurns {
		input = input[len(input)-maxTurns:]
	}
	out := make([]HistoryTurn, 0, len(input))
	for _, turn := range input {
		mode := turn.Mode
		if mode != "files" && mode != "chat" {
			mode = "chat"
		}
		q := truncateRunes(strings.TrimSpace(turn.Question), 2000)
		if q == "" {
			continue
		}
		out = append(out, HistoryTurn{
			Mode:      mode,
			Question:  q,
			Answer:    truncateRunes(strings.TrimSpace(turn.Answer), 4000),
			Results:   turn.Results,
			Citations: turn.Citations,
			ToolCalls: append([]ToolTrace{}, turn.ToolCalls...),
		})
	}
	return out
}
