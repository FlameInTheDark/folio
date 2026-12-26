package chatservice

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"text/template"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/snowflake"
	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	genkitollama "github.com/firebase/genkit/go/plugins/ollama"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/FlameInTheDark/folio/internal/cache"
	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
	chatdb "github.com/FlameInTheDark/folio/internal/database/chat"
	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/database/settings"
	storageusage "github.com/FlameInTheDark/folio/internal/database/storageeusage"
	userdb "github.com/FlameInTheDark/folio/internal/database/users"
	"github.com/FlameInTheDark/folio/internal/filesearch"
	"github.com/FlameInTheDark/folio/internal/nodecache"
	searchengine "github.com/FlameInTheDark/folio/internal/search"
	"github.com/FlameInTheDark/folio/internal/storage"
	"github.com/FlameInTheDark/folio/internal/userprefs"
)

type Config struct {
	Model             string
	Available         bool
	UnavailableReason string
	ToolsEnabled      bool
	VisionEnabled     bool
	AudioEnabled      bool
	MaxToolRounds     int
	HistoryTurns      int
	HistoryChars      int
	MaxQuestionChars  int
	RequestTimeout    time.Duration
	Temperature       float64
	MaxOutputTokens   int
	NumCtx            int
	MaxConcurrent     int
}

func normalizeConfig(cfg Config) Config {
	if cfg.Model == "" {
		cfg.Model = "ollama/gemma4:e4b"
	}
	if cfg.MaxToolRounds <= 0 {
		cfg.MaxToolRounds = 4
	}
	if cfg.HistoryTurns <= 0 {
		cfg.HistoryTurns = 20
	}
	if cfg.HistoryChars <= 0 {
		cfg.HistoryChars = 12000
	}
	if cfg.MaxQuestionChars <= 0 {
		cfg.MaxQuestionChars = 4000
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 300 * time.Second
	}
	if cfg.Temperature <= 0 {
		cfg.Temperature = 0.2
	}
	if cfg.MaxOutputTokens <= 0 {
		cfg.MaxOutputTokens = 1024
	}
	if cfg.NumCtx <= 0 {
		cfg.NumCtx = 8192
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = 1
	}
	return cfg
}

type Service struct {
	mu            sync.RWMutex
	pendingMu     sync.Mutex
	confirmations map[string]*pendingConfirmation
	pool          *pgxpool.Pool
	chatQ         *chatdb.Queries
	nodes         *nodes.Queries
	files         *dbfiles.Queries
	settings      *settings.Queries
	storage       *storageusage.Queries
	users         *userdb.Queries
	blobs         storage.Storage
	search        *filesearch.Service
	engine        searchengine.Engine
	g             *genkit.Genkit
	id            *snowflake.Node
	cfg           Config
	tools         []ai.ToolRef
	limiter       chan struct{}
	calendar      *calendarservice.Service
	calendarOn    func(context.Context) bool
	skills        []skillDefinition
	cache         *cache.Cache
	nodeCache     *nodecache.Store
	prefs         *userprefs.Store
}

func New(
	pool *pgxpool.Pool,
	search *filesearch.Service,
	engine searchengine.Engine,
	objects storage.Storage,
	calendar *calendarservice.Service,
	calendarOn func(context.Context) bool,
	g *genkit.Genkit,
	id *snowflake.Node,
	cfg Config,
) *Service {
	cfg = normalizeConfig(cfg)
	settingsQ := settings.New(pool)
	s := &Service{
		pool:       pool,
		chatQ:      chatdb.New(pool),
		nodes:      nodes.New(pool),
		files:      dbfiles.New(pool),
		settings:   settingsQ,
		storage:    storageusage.New(pool),
		users:      userdb.New(pool),
		blobs:      objects,
		search:     search,
		engine:     engine,
		g:          g,
		id:         id,
		cfg:        cfg,
		limiter:    make(chan struct{}, cfg.MaxConcurrent),
		calendar:   calendar,
		calendarOn: calendarOn,
		skills:     loadEmbeddedSkills(),
		prefs:      userprefs.NewStore(settingsQ, nil),
	}
	s.defineTools()
	return s
}

func (s *Service) SetCache(c *cache.Cache) {
	if s == nil {
		return
	}
	s.cache = c
	s.nodeCache = nodecache.New(s.nodes, c)
	if s.prefs != nil {
		s.prefs.SetCache(c)
	}
}

func (s *Service) getNode(ctx context.Context, id int64) (nodes.Node, error) {
	if s.nodeCache != nil {
		return s.nodeCache.GetNode(ctx, id)
	}
	return s.nodes.GetNode(ctx, id)
}

func (s *Service) canReadNode(ctx context.Context, nodeID, userID int64) (bool, error) {
	if s.nodeCache != nil {
		return s.nodeCache.CanRead(ctx, nodeID, userID)
	}
	return s.nodes.CanReadNode(ctx, nodes.CanReadNodeParams{NodeID: nodeID, UserID: userID})
}

func (s *Service) ancestors(ctx context.Context, id int64) ([]nodes.ListAncestorsRow, error) {
	if s.nodeCache != nil {
		return s.nodeCache.Ancestors(ctx, id)
	}
	return s.nodes.ListAncestors(ctx, id)
}

func (s *Service) findShareRoot(ctx context.Context, nodeID, userID int64) (int64, error) {
	if s.nodeCache != nil {
		return s.nodeCache.FindShareRoot(ctx, nodeID, userID)
	}
	return s.nodes.FindShareRoot(ctx, nodes.FindShareRootParams{NodeID: nodeID, UserID: userID})
}

func (s *Service) config() Config {
	if s == nil {
		return normalizeConfig(Config{})
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *Service) UpdateConfig(cfg Config) {
	if s == nil {
		return
	}
	cfg = normalizeConfig(cfg)
	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()
}

func (s *Service) SetModelState(model string, available, toolsEnabled, visionEnabled, audioEnabled bool, reason string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if strings.TrimSpace(model) != "" {
		s.cfg.Model = model
	}
	s.cfg.Available = available
	s.cfg.ToolsEnabled = toolsEnabled
	s.cfg.VisionEnabled = visionEnabled
	s.cfg.AudioEnabled = audioEnabled
	s.cfg.UnavailableReason = reason
	s.mu.Unlock()
}

func (s *Service) Model() string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Model
}

func (s *Service) Available() bool {
	if s == nil || s.g == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Available
}

func (s *Service) UnavailableReason() string {
	if s == nil {
		return "chat is unavailable"
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.UnavailableReason
}

func (s *Service) ToolsEnabled() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	available := s.g != nil && s.cfg.Available && s.cfg.ToolsEnabled && len(s.tools) > 0
	s.mu.RUnlock()
	return available
}

func (s *Service) SemanticSearchAvailable() bool {
	return s != nil && s.search != nil && s.search.Available()
}

func (s *Service) Timeout() time.Duration {
	if s == nil {
		return 5 * time.Minute
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.RequestTimeout
}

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

type SearchInput struct {
	ConversationID *int64
	Question       string
	FolderID       *int64
	FileID         *int64
	Reference      *ReferenceFile
}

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

type ChatInput struct {
	ConversationID *int64
	Question       string
	FolderID       *int64
	FileID         *int64
	Timezone       string
	History        []HistoryTurn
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

type PreparedChat struct {
	svc               *Service
	uid               int64
	question          string
	scopeCtx          *scopeContext
	scope             *Scope
	persisted         bool
	timezone          string
	loc               *time.Location
	conversationID    int64
	conversationTitle string
	turnID            int64
	ordinal           int32
	history           []HistoryTurn
	createdAt         time.Time
	systemAdmin       bool
}

func (r *PreparedChat) Timeout() time.Duration {
	return r.svc.Timeout()
}

type scopeContext struct {
	NodeID  int64
	Kind    string
	Name    string
	Path    string
	OwnerID int64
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

//go:embed prompts/system.tmpl
var systemPromptSource string

var parsedSystemPrompt = template.Must(template.New("system.tmpl").Parse(systemPromptSource))

type systemPromptData struct {
	Today        string
	CurrentTime  string
	Timezone     string
	Scope        *Scope
	ScopeContext string
	Skills       []skillDefinition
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
