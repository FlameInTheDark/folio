package chatservice

import (
	"context"
	_ "embed"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/bwmarrin/snowflake"
	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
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

type SearchInput struct {
	ConversationID *int64
	Question       string
	FolderID       *int64
	FileID         *int64
	Reference      *ReferenceFile
}

type ChatInput struct {
	ConversationID *int64
	Question       string
	FolderID       *int64
	FileID         *int64
	Timezone       string
	History        []HistoryTurn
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

type scopeContext struct {
	NodeID  int64
	Kind    string
	Name    string
	Path    string
	OwnerID int64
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
