package config

import (
	"fmt"
	"os"

	"github.com/ilyakaznacheev/cleanenv"
	"github.com/pkg/errors"
)

const defaultFile = "./config.yml"

type Config struct {
	Server        Server           `yaml:"server"`
	Database      Database         `yaml:"database"`
	Auth          Auth             `yaml:"auth"`
	SMTP          SMTP             `yaml:"smtp"`
	Qdrant        Qdrant           `yaml:"qdrant"`
	S3            S3Config         `yaml:"s3"`
	Search        OpenSearchConfig `yaml:"search"`
	KeyDB         KeyDBConfig      `yaml:"keydb"`
	Ollama        OllamaConfig     `yaml:"ollama"`
	AISearch      AISearchConfig   `yaml:"ai_search"`
	Chat          ChatConfig       `yaml:"chat"`
	WOPI          WOPIConfig       `yaml:"wopi"`
	WebDAV        WebDAVConfig     `yaml:"webdav"`
	Metadata      MetadataConfig   `yaml:"metadata"`
	EncryptionKey string           `yaml:"encryption_key" env:"APP_ENCRYPTION_KEY" env-default:"CHANGE-ME-encryption-key-change-in-production"`
}

type Server struct {
	Address     string   `yaml:"address" env:"SERVER_ADDRESS" env-default:":3000"`
	PublicURL   string   `yaml:"public_url" env:"PUBLIC_BASE_URL" env-default:"http://localhost:3000"`
	CORSOrigins []string `yaml:"cors_origin" env:"SERVER_CORS_ORIGIN" env-default:"http://localhost:3000,http://storage.localhost:9000"`
}

type Database struct {
	Hostname     string `yaml:"hostname" env:"DB_HOST" env-default:"localhost"`
	Port         int    `yaml:"port" env:"DB_PORT" env-default:"5432"`
	Database     string `yaml:"database" env:"DB_DATABASE" env-default:"postgres"`
	Username     string `yaml:"username" env:"DB_USERNAME" env-default:"postgres"`
	Password     string `yaml:"password" env:"DB_PASSWORD" env-default:"mysecretpassword"`
	SSL          string `yaml:"ssl" env:"DB_SSL" env-default:"disable"`
	PoolMaxConns int    `yaml:"pool_max_conns" env:"DB_POOL_MAX_CONNS" env-default:"10"`
	PoolMinConns int    `yaml:"pool_min_conns" env:"DB_POOL_MIN_CONNS" env-default:"2"`
}

type Auth struct {
	KratosPublicURI     string `yaml:"kratos_public_uri" env:"KRATOS_PUBLIC_URL" env-default:"http://kratos:4433"`
	KratosAdminURI      string `yaml:"kratos_admin_uri" env:"KRATOS_ADMIN_URL" env-default:"http://kratos:4434"`
	KratosWebhookSecret string `yaml:"kratos_webhook_secret" env:"KRATOS_WEBHOOK_SECRET" env-default:"CHANGE-ME-long-random-string"`
}

type SMTP struct {
	Host        string `yaml:"host" env:"SMTP_HOST" env-default:""`
	Port        int    `yaml:"port" env:"SMTP_PORT" env-default:"1025"`
	Username    string `yaml:"username" env:"SMTP_USERNAME" env-default:""`
	Password    string `yaml:"password" env:"SMTP_PASSWORD" env-default:""`
	FromAddress string `yaml:"from_address" env:"SMTP_FROM_ADDRESS" env-default:"no-reply@folio.local"`
	FromName    string `yaml:"from_name" env:"SMTP_FROM_NAME" env-default:"Folio"`
}

type Qdrant struct {
	Host                string `yaml:"host" env:"QDRANT_HOST" env-default:"qdrant"`
	Port                int    `yaml:"port" env:"QDRANT_PORT" env-default:"6334"`
	APIKey              string `yaml:"api_key" env:"QDRANT_API_KEY" env-default:"change_me_qdrant"`
	UseTLS              bool   `yaml:"use_tls" env:"QDRANT_USE_TLS" env-default:"false"`
	Collection          string `yaml:"collection" env:"QDRANT_COLLECTION" env-default:"files"`
	EmbeddingDimensions int    `yaml:"embedding_dimensions" env:"QDRANT_EMBEDDING_DIMENSIONS" env-default:"768"`
	UpsertBatch         int    `yaml:"upsert_batch" env:"QDRANT_UPSERT_BATCH" env-default:"64"`
	SearchTopK          int    `yaml:"search_top_k" env:"QDRANT_SEARCH_TOP_K" env-default:"5"`
}

type S3Config struct {
	Endpoint  string `yaml:"endpoint" env:"S3_ENDPOINT" env-default:"http://storage.localhost:9000"`
	AccessKey string `yaml:"access_key" env:"S3_ACCESS_KEY" env-default:"rustfsadmin"`
	SecretKey string `yaml:"secret_key" env:"S3_SECRET_KEY" env-default:"rustfsadmin"`
	Bucket    string `yaml:"bucket" env:"S3_BUCKET" env-default:"files"`
	Region    string `yaml:"region" env:"S3_REGION" env-default:"us-east-1"`
}

type OpenSearchConfig struct {
	URL      string `yaml:"url" env:"OPENSEARCH_URL" env-default:"http://search-engine:9200"`
	Index    string `yaml:"index" env:"OPENSEARCH_INDEX" env-default:"files"`
	Username string `yaml:"username" env:"OPENSEARCH_USERNAME"`
	Password string `yaml:"password" env:"OPENSEARCH_PASSWORD"`
}

type KeyDBConfig struct {
	Address  string `yaml:"address" env:"KEYDB_ADDRESS" env-default:"keydb:6379"`
	Password string `yaml:"password" env:"KEYDB_PASSWORD" env-default:"change_me_keydb"`
	DB       int    `yaml:"db" env:"KEYDB_DB" env-default:"0"`
}

type OllamaConfig struct {
	Host                string `yaml:"host" env:"OLLAMA_HOST" env-default:"http://host.docker.internal:11434"`
	Embedding           string `yaml:"embedding" env:"OLLAMA_EMBEDDING" env-default:"embeddinggemma-2:latest"`
	EmbeddingDimensions int    `yaml:"embedding_dimensions" env:"OLLAMA_EMBEDDING_DIMENSIONS" env-default:"768"`
	TextModel           string `yaml:"text_model" env:"OLLAMA_TEXT_MODEL" env-default:"gemma4:e4b"`
	MaxConcurrent       int    `yaml:"max_concurrent" env:"OLLAMA_MAX_CONCURRENT" env-default:"1"`
	ChatMaxConcurrent   int    `yaml:"chat_max_concurrent" env:"OLLAMA_CHAT_MAX_CONCURRENT" env-default:"1"`
	TimeoutSeconds      int    `yaml:"timeout_seconds" env:"OLLAMA_TIMEOUT_SECONDS" env-default:"180"`
}

type AISearchConfig struct {
	MinScore   float64 `yaml:"min_score" env:"AI_SEARCH_MIN_SCORE" env-default:"0.55"`
	ScoreRatio float64 `yaml:"score_ratio" env:"AI_SEARCH_SCORE_RATIO" env-default:"0.94"`
}

type ChatConfig struct {
	MaxToolRounds         int     `yaml:"max_tool_rounds" env:"CHAT_MAX_TOOL_ROUNDS" env-default:"4"`
	HistoryTurns          int     `yaml:"history_turns" env:"CHAT_HISTORY_TURNS" env-default:"20"`
	HistoryChars          int     `yaml:"history_chars" env:"CHAT_HISTORY_CHARS" env-default:"12000"`
	MaxQuestionChars      int     `yaml:"max_question_chars" env:"CHAT_MAX_QUESTION_CHARS" env-default:"4000"`
	RequestTimeoutSeconds int     `yaml:"request_timeout_seconds" env:"CHAT_REQUEST_TIMEOUT_SECONDS" env-default:"300"`
	Temperature           float64 `yaml:"temperature" env:"CHAT_TEMPERATURE" env-default:"0.2"`
	MaxOutputTokens       int     `yaml:"max_output_tokens" env:"CHAT_MAX_OUTPUT_TOKENS" env-default:"2048"`
	NumCtx                int     `yaml:"num_ctx" env:"CHAT_NUM_CTX" env-default:"32768"`
}

type WebDAVConfig struct {
	Address string `yaml:"address" env:"WEBDAV_ADDRESS" env-default:":8081"`
}

type WOPIConfig struct {
	EditorInternalURL string `yaml:"editor_internal_url" env:"WOPI_EDITOR_INTERNAL_URL"`
	EditorPublicURL   string `yaml:"editor_public_url" env:"WOPI_EDITOR_PUBLIC_URL"`
	BaseURL           string `yaml:"base_url" env:"WOPI_BASE_URL" env-default:"http://backend:8080"`
	TokenSecret       string `yaml:"token_secret" env:"WOPI_TOKEN_SECRET"`
	TokenTTLSeconds   int    `yaml:"token_ttl_seconds" env:"WOPI_TOKEN_TTL_SECONDS" env-default:"3600"`
}

type MetadataConfig struct {
	MaxFileBytes           int64  `yaml:"max_file_bytes" env:"METADATA_MAX_FILE_BYTES" env-default:"524288000"`
	Concurrency            int    `yaml:"concurrency" env:"METADATA_CONCURRENCY" env-default:"2"`
	PollIntervalSeconds    int    `yaml:"poll_interval_seconds" env:"METADATA_POLL_INTERVAL_SECONDS" env-default:"5"`
	ExifToolTimeoutSeconds int    `yaml:"exiftool_timeout_seconds" env:"METADATA_EXIFTOOL_TIMEOUT_SECONDS" env-default:"20"`
	FFprobeTimeoutSeconds  int    `yaml:"ffprobe_timeout_seconds" env:"METADATA_FFPROBE_TIMEOUT_SECONDS" env-default:"30"`
	PDFTimeoutSeconds      int    `yaml:"pdf_timeout_seconds" env:"METADATA_PDF_TIMEOUT_SECONDS" env-default:"15"`
	OverallTimeoutSeconds  int    `yaml:"overall_timeout_seconds" env:"METADATA_OVERALL_TIMEOUT_SECONDS" env-default:"120"`
	MaxTags                int    `yaml:"max_tags" env:"METADATA_MAX_TAGS" env-default:"1000"`
	MaxJSONBytes           int    `yaml:"max_json_bytes" env:"METADATA_MAX_JSON_BYTES" env-default:"262144"`
	TempDir                string `yaml:"temp_dir" env:"METADATA_TEMP_DIR" env-default:""`
}

func (d *Database) DSN() string {
	return fmt.Sprintf("user=%s password=%s host=%s port=%d dbname=%s sslmode=%s pool_max_conns=%d pool_min_conns=%d",
		d.Username,
		d.Password,
		d.Hostname,
		d.Port,
		d.Database,
		d.SSL,
		d.PoolMaxConns,
		d.PoolMinConns)
}

var cfg Config

func Load() (*Config, error) {
	err := cleanenv.ReadConfig(getEnv("CONFIG_FILE", defaultFile), &cfg)
	if err != nil {
		envErr := cleanenv.ReadEnv(&cfg)
		if envErr != nil {
			return nil, errors.Wrap(err, "unable to load configuration")
		}
	}
	return &cfg, nil
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}
