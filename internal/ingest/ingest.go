package ingest

import (
	"errors"
	"sync"
	"time"

	"github.com/bwmarrin/snowflake"
	"github.com/jackc/pgx/v5/pgxpool"

	archivepkg "github.com/FlameInTheDark/folio/internal/archive"
	"github.com/FlameInTheDark/folio/internal/cache"
	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/FlameInTheDark/folio/internal/notifications"
	"github.com/FlameInTheDark/folio/internal/queue"
	"github.com/FlameInTheDark/folio/internal/storage"
	"github.com/FlameInTheDark/folio/internal/vector"
)

const (
	defaultPollInterval = 5 * time.Second
	defaultBatchSize    = 20
	defaultMaxAttempts  = 10
	embedBatchSize      = 8
	maxErrorLength      = 1000
)

var (
	errUnsupported = errors.New("file type is not supported for embedding")
	errEmpty       = errors.New("file has no embeddable content")
	errPolicyOff   = errors.New("AI indexing is disabled for this folder")
)

var textExtensions = map[string]struct{}{
	"txt": {}, "md": {}, "markdown": {}, "csv": {}, "tsv": {}, "json": {}, "log": {},
	"xml": {}, "yaml": {}, "yml": {}, "html": {}, "htm": {}, "css": {},
	"js": {}, "jsx": {}, "ts": {}, "tsx": {}, "go": {}, "rs": {}, "py": {},
	"java": {}, "kt": {}, "swift": {}, "c": {}, "h": {}, "cpp": {}, "hpp": {},
	"cs": {}, "rb": {}, "php": {}, "sh": {}, "sql": {}, "toml": {}, "ini": {}, "conf": {},
}

type Ingester struct {
	mu             sync.RWMutex
	pool           *pgxpool.Pool
	files          *dbfiles.Queries
	storage        storage.Storage
	embedder       llm.Embedding
	describer      llm.Describer
	vectors        vector.Storage
	queue          queue.Queue
	id             *snowflake.Node
	model          string
	embeddingDims  int
	describerModel string
	enabled        bool
	processMedia   bool
	vision         bool
	audio          bool
	pollInterval   time.Duration
	batchSize      int
	maxAttempts    int
	notifier       *notifications.Service
	archives       *archivepkg.Service
	cache          *cache.Cache
}

type fileIngestPayload struct {
	NodeID    int64 `json:"node_id"`
	OwnerID   int64 `json:"owner_id"`
	VersionID int64 `json:"version_id"`
	ProfileID int64 `json:"profile_id"`
}

type pendingChunk struct {
	Input            llm.EmbedInput
	Source           string
	Page             *int32
	TimestampSeconds *float64
	StartOffset      int32
	EndOffset        int32
	Content          string
	HashContent      []byte
	Vector           []float32
	ChunkID          int64
}

type ingestFolderPolicy struct {
	Mode                 dbfiles.IngestMode
	GenerateDescriptions *bool
}

type textPart struct {
	text  string
	start int32
	end   int32
}
