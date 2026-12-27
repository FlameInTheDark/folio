package chatservice

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	chatdb "github.com/FlameInTheDark/folio/internal/database/chat"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/filesearch"
	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	genkitollama "github.com/firebase/genkit/go/plugins/ollama"
	"github.com/jackc/pgx/v5"
)

func (s *Service) SearchTurn(ctx context.Context, uid int64, input SearchInput) (Turn, error) {
	question := strings.TrimSpace(input.Question)
	if (question == "" && input.Reference == nil) || utf8.RuneCountInString(question) > s.config().MaxQuestionChars {
		return Turn{}, ErrBadRequest
	}
	if input.Reference != nil && len(input.Reference.Data) == 0 {
		return Turn{}, ErrReferenceInvalid
	}
	if s.search == nil {
		return Turn{}, ErrUnableToSearch
	}
	displayQuestion := question
	if input.Reference != nil {
		name := strings.TrimSpace(input.Reference.Name)
		if name == "" {
			name = "reference file"
		}
		if displayQuestion == "" {
			displayQuestion = "Similar to " + name
		} else {
			displayQuestion += " (reference: " + name + ")"
		}
	}
	scopeCtx, scopeSnapshot, err := s.resolveScope(ctx, uid, input.FolderID, input.FileID)
	if err != nil {
		return Turn{}, err
	}
	req := filesearch.Request{UserID: uid, Query: question, Limit: 20}
	if input.Reference != nil {
		req.Reference = &filesearch.ReferenceFile{
			Name:     input.Reference.Name,
			MimeType: input.Reference.MimeType,
			Data:     input.Reference.Data,
		}
	}
	if scopeCtx != nil {
		if scopeCtx.Kind == "file" {
			id := scopeCtx.NodeID
			req.FileID = &id
		} else {
			id := scopeCtx.NodeID
			req.FolderID = &id
		}
	}
	result, err := s.search.Search(ctx, req)
	if err != nil {
		if errors.Is(err, filesearch.ErrBadRequest) || errors.Is(err, filesearch.ErrInvalidFolder) {
			return Turn{}, ErrBadRequest
		}
		if errors.Is(err, filesearch.ErrReferenceUnsupported) {
			return Turn{}, ErrReferenceUnsupported
		}
		if errors.Is(err, filesearch.ErrReferenceEmpty) {
			return Turn{}, ErrReferenceEmpty
		}
		if errors.Is(err, filesearch.ErrReferenceInvalid) {
			return Turn{}, ErrReferenceInvalid
		}
		if errors.Is(err, filesearch.ErrFolderNotFound) || errors.Is(err, filesearch.ErrFileNotFound) ||
			errors.Is(err, filesearch.ErrFolderNotAllowed) || errors.Is(err, filesearch.ErrFileNotAllowed) {
			return Turn{}, ErrScopeDenied
		}
		if errors.Is(err, filesearch.ErrAIUnavailable) {
			return Turn{}, ErrSearchUnavailable
		}
		if errors.Is(err, filesearch.ErrUnableToEmbed) {
			if input.Reference != nil {
				return Turn{}, ErrReferenceEmbedding
			}
			return Turn{}, ErrSearchUnavailable
		}
		return Turn{}, ErrUnableToSearch
	}
	results := make([]FileSnapshot, 0, len(result.Items))
	for _, item := range result.Items {
		results = append(results, FileSnapshot{
			ID:               item.ID,
			Name:             item.Name,
			FileType:         item.FileType,
			Extension:        item.Extension,
			MimeType:         item.MimeType,
			SizeBytes:        item.SizeBytes,
			IndexStatus:      item.IndexStatus,
			UploadedAt:       item.UploadedAt,
			Score:            item.Score,
			TimestampSeconds: item.TimestampSeconds,
		})
	}

	save, err := s.saveHistory(ctx, uid)
	if err != nil {
		return Turn{}, err
	}
	if !save {
		now := time.Now()
		return Turn{
			ID:        s.id.Generate().Int64(),
			Mode:      "files",
			Question:  displayQuestion,
			Scope:     scopeSnapshot,
			Status:    "completed",
			Results:   results,
			Citations: []FileSnapshot{},
			ToolCalls: []ToolTrace{},
			CreatedAt: now,
			UpdatedAt: now,
		}, nil
	}

	title := makeTitle(displayQuestion)
	var turnRow chatdb.AiTurn
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.chatQ.WithTx(tx)
		var conv chatdb.AiConversation
		if input.ConversationID != nil {
			var err error
			conv, err = q.GetConversationForUpdate(ctx, chatdb.GetConversationForUpdateParams{
				ID:      *input.ConversationID,
				OwnerID: uid,
			})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrNotFound
				}
				return err
			}
			firstMode, err := q.GetConversationFirstTurnMode(ctx, conv.ID)
			if err != nil {
				return err
			}
			if firstMode != "" && firstMode != "files" {
				return ErrModeMismatch
			}
			streaming, err := q.HasStreamingTurn(ctx, conv.ID)
			if err != nil {
				return err
			}
			if streaming {
				return ErrBusy
			}
		} else {
			var err error
			conv, err = q.CreateConversation(ctx, chatdb.CreateConversationParams{
				ID:      s.id.Generate().Int64(),
				OwnerID: uid,
				Title:   title,
			})
			if err != nil {
				return err
			}
		}
		if conv.Title == "" {
			if err := q.SetConversationTitleIfEmpty(ctx, chatdb.SetConversationTitleIfEmptyParams{
				Title: title,
				ID:    conv.ID,
			}); err != nil {
				return err
			}
			conv.Title = title
		}
		ordinal, err := q.GetNextTurnOrdinal(ctx, conv.ID)
		if err != nil {
			return err
		}
		turnRow, err = q.CreateTurn(ctx, chatdb.CreateTurnParams{
			ID:             s.id.Generate().Int64(),
			ConversationID: conv.ID,
			Ordinal:        ordinal,
			Mode:           "files",
			Question:       displayQuestion,
			Scope:          marshalScope(scopeSnapshot),
			Status:         "completed",
			Model:          "",
		})
		if err != nil {
			return err
		}
		resultsJSON, _ := json.Marshal(results)
		turnRow, err = q.FinishTurn(ctx, chatdb.FinishTurnParams{
			Status:    "completed",
			Answer:    "",
			Error:     "",
			Results:   resultsJSON,
			Citations: []byte("[]"),
			ToolCalls: []byte("[]"),
			Usage:     []byte("{}"),
			ID:        turnRow.ID,
		})
		if err != nil {
			return err
		}
		return q.TouchConversation(ctx, conv.ID)
	})
	if err != nil {
		return Turn{}, err
	}
	return turnFromRow(turnRow), nil
}

func (s *Service) isSystemAdmin(ctx context.Context, uid int64) bool {
	if s == nil || s.users == nil || uid == 0 {
		return false
	}
	user, err := s.users.GetUserByID(ctx, uid)
	if err != nil {
		return false
	}
	return user.SystemAdmin
}

func (s *Service) PrepareChat(ctx context.Context, uid int64, input ChatInput) (*PreparedChat, error) {
	if !s.Available() {
		return nil, ErrUnavailable
	}
	question := strings.TrimSpace(input.Question)
	if question == "" || utf8.RuneCountInString(question) > s.config().MaxQuestionChars {
		return nil, ErrBadRequest
	}
	scopeCtx, scopeSnapshot, err := s.resolveScope(ctx, uid, input.FolderID, input.FileID)
	if err != nil {
		return nil, err
	}
	save, err := s.saveHistory(ctx, uid)
	if err != nil {
		return nil, err
	}
	systemAdmin := s.isSystemAdmin(ctx, uid)
	timezone, loc := s.resolveChatTimezone(ctx, uid, input.Timezone)
	run := &PreparedChat{
		svc:         s,
		uid:         uid,
		question:    question,
		scopeCtx:    scopeCtx,
		scope:       scopeSnapshot,
		persisted:   save,
		timezone:    timezone,
		loc:         loc,
		createdAt:   time.Now(),
		systemAdmin: systemAdmin,
	}
	if !save {
		run.turnID = s.id.Generate().Int64()
		run.history = normalizeHistory(input.History, s.config().HistoryTurns)
		return run, nil
	}

	title := makeTitle(question)
	var convID int64
	var convTitle string
	var turnID int64
	var ordinal int32
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.chatQ.WithTx(tx)
		var conv chatdb.AiConversation
		if input.ConversationID != nil {
			var err error
			conv, err = q.GetConversationForUpdate(ctx, chatdb.GetConversationForUpdateParams{
				ID:      *input.ConversationID,
				OwnerID: uid,
			})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrNotFound
				}
				return err
			}
			firstMode, err := q.GetConversationFirstTurnMode(ctx, conv.ID)
			if err != nil {
				return err
			}
			if firstMode != "" && firstMode != "chat" {
				return ErrModeMismatch
			}
			streaming, err := q.HasStreamingTurn(ctx, conv.ID)
			if err != nil {
				return err
			}
			if streaming {
				return ErrBusy
			}
		} else {
			var err error
			conv, err = q.CreateConversation(ctx, chatdb.CreateConversationParams{
				ID:      s.id.Generate().Int64(),
				OwnerID: uid,
				Title:   title,
			})
			if err != nil {
				return err
			}
		}
		if conv.Title == "" {
			if err := q.SetConversationTitleIfEmpty(ctx, chatdb.SetConversationTitleIfEmptyParams{
				Title: title,
				ID:    conv.ID,
			}); err != nil {
				return err
			}
			conv.Title = title
		}
		ord, err := q.GetNextTurnOrdinal(ctx, conv.ID)
		if err != nil {
			return err
		}
		turn, err := q.CreateTurn(ctx, chatdb.CreateTurnParams{
			ID:             s.id.Generate().Int64(),
			ConversationID: conv.ID,
			Ordinal:        ord,
			Mode:           "chat",
			Question:       question,
			Scope:          marshalScope(scopeSnapshot),
			Status:         "streaming",
			Model:          s.config().Model,
		})
		if err != nil {
			return err
		}
		if err := q.TouchConversation(ctx, conv.ID); err != nil {
			return err
		}
		convID = conv.ID
		convTitle = conv.Title
		turnID = turn.ID
		ordinal = ord
		return nil
	})
	if err != nil {
		return nil, err
	}
	run.conversationID = convID
	run.conversationTitle = convTitle
	run.turnID = turnID
	run.ordinal = ordinal
	return run, nil
}

func (r *PreparedChat) Timeout() time.Duration {
	return r.svc.Timeout()
}

func (s *Service) resolveScope(ctx context.Context, uid int64, folderID, fileID *int64) (*scopeContext, *Scope, error) {
	if folderID != nil && fileID != nil {
		return nil, nil, ErrBadRequest
	}
	var id int64
	kind := ""
	switch {
	case fileID != nil:
		id = *fileID
		kind = "file"
	case folderID != nil:
		id = *folderID
		kind = "folder"
	default:
		return nil, nil, nil
	}
	if id <= 0 {
		return nil, nil, ErrBadRequest
	}
	node, err := s.getNode(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, ErrScopeDenied
		}
		return nil, nil, err
	}
	if node.DeletedAt.Valid {
		return nil, nil, ErrScopeDenied
	}
	if kind == "file" && node.Kind != nodes.NodeKindFile {
		return nil, nil, ErrScopeDenied
	}
	if kind == "folder" && node.Kind == nodes.NodeKindFile {
		return nil, nil, ErrScopeDenied
	}
	allowed, err := s.canReadNode(ctx, id, uid)
	if err != nil {
		return nil, nil, err
	}
	if !allowed {
		return nil, nil, ErrScopeDenied
	}
	name := node.Name
	if node.Kind == nodes.NodeKindRoot {
		name = "My files"
	}
	return &scopeContext{
		NodeID:  node.ID,
		Kind:    string(node.Kind),
		Name:    name,
		Path:    node.Path,
		OwnerID: node.OwnerID,
	}, &Scope{
		NodeID: node.ID,
		Kind:   string(node.Kind),
		Name:   name,
	}, nil
}

func (r *PreparedChat) Execute(ctx context.Context, emit func(Event) error) error {
	svc := r.svc
	meta := MetaEvent{
		TurnID:    r.turnID,
		Mode:      "chat",
		Persisted: r.persisted,
	}
	if r.persisted {
		meta.ConversationID = r.conversationID
		meta.Title = r.conversationTitle
	}
	if err := emit(Event{Name: "meta", Data: meta}); err != nil {
		_, _ = svc.finishRun(r, "cancelled", "", "", nil, nil, Usage{}, ctx)
		return err
	}

	state := newRequestState(r.uid, r.scopeCtx)
	state.turnID = r.turnID
	state.conversationID = r.conversationID
	state.persisted = r.persisted
	state.systemAdmin = r.systemAdmin
	if r.loc != nil {
		state.loc = r.loc
		state.timezone = r.timezone
	}
	runCtx := withRequestState(ctx, state)
	select {
	case svc.limiter <- struct{}{}:
	default:
		_ = emit(Event{Name: "status", Data: StatusEvent{Stage: "queued"}})
		select {
		case svc.limiter <- struct{}{}:
		case <-ctx.Done():
			_, _ = svc.finishRun(r, "cancelled", "", "", nil, nil, Usage{}, ctx)
			return ctx.Err()
		}
	}
	defer func() { <-svc.limiter }()
	_ = emit(Event{Name: "status", Data: StatusEvent{Stage: "thinking"}})
	answer, usage, runErr := svc.runModel(runCtx, r, state, emit)
	citations := state.citationsList()
	traces := state.tracesList()
	if runErr == nil {
		answer = svc.normalizeAnswerLinks(runCtx, r.uid, state, citations, r.scope, answer)
	}
	if runErr != nil {
		status := "failed"
		errorMessage := "Unable to generate a response."
		if errors.Is(runErr, context.Canceled) || errors.Is(runErr, context.DeadlineExceeded) || ctx.Err() != nil {
			status = "cancelled"
			errorMessage = ""
		} else {
			slog.Warn("chat generation failed",
				slog.Int64("user_id", r.uid),
				slog.Int64("conversation_id", r.conversationID),
				slog.String("error", runErr.Error()),
			)
		}
		_, _ = svc.finishRun(r, status, answer, errorMessage, citations, traces, usage, ctx)
		if status == "failed" {
			_ = emit(Event{Name: "error", Data: ErrorEvent{Error: "Unable to generate a response."}})
		}
		return runErr
	}
	turn, err := svc.finishRun(r, "completed", answer, "", citations, traces, usage, ctx)
	if err != nil {
		_ = emit(Event{Name: "error", Data: ErrorEvent{Error: "Unable to save the response."}})
		return err
	}
	return emit(Event{Name: "done", Data: DoneEvent{Turn: turn}})
}

func (s *Service) finishRun(
	r *PreparedChat,
	status, answer, errorMessage string,
	citations []FileSnapshot,
	traces []ToolTrace,
	usage Usage,
	ctx context.Context,
) (Turn, error) {
	if citations == nil {
		citations = []FileSnapshot{}
	}
	if traces == nil {
		traces = []ToolTrace{}
	}
	now := time.Now()
	if !r.persisted {
		return Turn{
			ID:             r.turnID,
			ConversationID: 0,
			Ordinal:        0,
			Mode:           "chat",
			Question:       r.question,
			Scope:          r.scope,
			Status:         status,
			Answer:         answer,
			Error:          errorMessage,
			Results:        []FileSnapshot{},
			Citations:      citations,
			ToolCalls:      traces,
			Usage:          usage,
			Model:          s.config().Model,
			CreatedAt:      r.createdAt,
			UpdatedAt:      now,
		}, nil
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	citationsJSON, _ := json.Marshal(citations)
	tracesJSON, _ := json.Marshal(traces)
	usageJSON, _ := json.Marshal(usage)
	row, err := s.chatQ.FinishTurn(finishCtx, chatdb.FinishTurnParams{
		Status:    status,
		Answer:    answer,
		Error:     errorMessage,
		Results:   []byte("[]"),
		Citations: citationsJSON,
		ToolCalls: tracesJSON,
		Usage:     usageJSON,
		ID:        r.turnID,
	})
	if err != nil {
		slog.Error("unable to finish chat turn", slog.Int64("turn_id", r.turnID), slog.String("error", err.Error()))
		return Turn{}, err
	}
	if err := s.chatQ.TouchConversation(finishCtx, r.conversationID); err != nil {
		slog.Warn("unable to touch conversation", slog.Int64("conversation_id", r.conversationID), slog.String("error", err.Error()))
	}
	return turnFromRow(row), nil
}

func modelConfig(cfg Config) any {
	temp := cfg.Temperature
	maxTokens := cfg.MaxOutputTokens
	if strings.HasPrefix(cfg.Model, "ollama/") {
		numCtx := cfg.NumCtx
		return &genkitollama.GenerateContentConfig{
			Think:       genkitollama.ThinkEnabled(false),
			Temperature: &temp,
			NumPredict:  &maxTokens,
			NumCtx:      &numCtx,
		}
	}
	return map[string]any{
		"temperature": temp,
		"max_tokens":  maxTokens,
	}
}

func (s *Service) runModel(
	ctx context.Context,
	r *PreparedChat,
	state *requestState,
	emit func(Event) error,
) (string, Usage, error) {
	historyMessages, err := s.historyMessages(ctx, r, state)
	if err != nil {
		return "", Usage{}, err
	}
	allMessages := make([]*ai.Message, 0, len(historyMessages)+1)
	allMessages = append(allMessages, historyMessages...)
	allMessages = append(allMessages, ai.NewUserTextMessage(r.question))

	cfg := s.config()
	opts := []ai.GenerateOption{
		ai.WithModelName(cfg.Model),
		ai.WithSystem(s.systemPrompt(r, s.scopeContextBlock(ctx, r, state))),
		ai.WithMessages(allMessages...),
		ai.WithConfig(modelConfig(cfg)),
		ai.WithMaxTurns(max(1, cfg.MaxToolRounds+1)),
		ai.WithUse(s.toolMiddleware(state, emit)),
	}
	if s.ToolsEnabled() {
		opts = append(opts, ai.WithTools(s.tools...))
	}

	started := time.Now()
	var streamed strings.Builder
	usage := Usage{}
	var finalAnswer string
	var runErr error
	for item, err := range genkit.GenerateStream(ctx, s.g, opts...) {
		if err != nil {
			runErr = err
			if item != nil && item.Response != nil {
				applyUsage(&usage, item.Response)
				if text := strings.TrimSpace(item.Response.Text()); text != "" {
					finalAnswer = text
				}
			}
			break
		}
		if item.Done {
			if item.Response != nil {
				applyUsage(&usage, item.Response)
				if text := strings.TrimSpace(item.Response.Text()); text != "" {
					finalAnswer = text
				}
			}
			break
		}
		if item.Chunk == nil {
			continue
		}
		for _, part := range item.Chunk.Content {
			if !part.IsText() || item.Chunk.Role == ai.RoleTool {
				continue
			}
			if part.Text == "" {
				continue
			}
			streamed.WriteString(part.Text)
			if err := emit(Event{Name: "token", Data: TokenEvent{Text: part.Text}}); err != nil {
				runErr = err
				break
			}
		}
		if runErr != nil {
			break
		}
	}
	if runErr == nil {
		usage.TotalDurationMS = time.Since(started).Milliseconds()
	}
	answer := strings.TrimSpace(finalAnswer)
	if answer == "" {
		answer = strings.TrimSpace(streamed.String())
	}
	if answer == "" && runErr != nil {
		answer = strings.TrimSpace(streamed.String())
	}
	return answer, usage, runErr
}

func applyUsage(usage *Usage, resp *ai.ModelResponse) {
	if resp == nil {
		return
	}
	src := resp.TotalUsage
	if src == nil {
		src = resp.Usage
	}
	if src == nil {
		return
	}
	usage.PromptTokens = src.InputTokens
	usage.CompletionTokens = src.OutputTokens
}
