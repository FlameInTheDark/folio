package config

import (
	"fmt"
	"os"

	"github.com/ilyakaznacheev/cleanenv"
	"github.com/pkg/errors"
)

const defaultFile = "./config.yml"

type Config struct {
	Server   Server   `yaml:"server"`
	Database Database `yaml:"database"`
	Auth     Auth     `yaml:"auth"`
	Qdrant   Qdrant   `yaml:"qdrant"`
	S3       S3Config `yaml:"s3"`
}

type Server struct {
	Address     string   `yaml:"address" env:"SERVER_ADDRESS" env-default:":3000"`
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
	KratosWebhookSecret string `yaml:"kratos_webhook_secret" env:"KRATOS_WEBHOOK_SECRET" env-default:"CHANGE-ME-long-random-string"`
}

type Qdrant struct {
	Host                string `yaml:"host" env:"QDRANT_HOST" env-default:"qdrant"`
	Port                int    `yaml:"port" env:"QDRANT_PORT" env-default:"6334"`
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
