package database

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pkg/errors"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	notifdb "github.com/FlameInTheDark/folio/internal/database/notifications"
	"github.com/FlameInTheDark/folio/internal/database/settings"
	storageusage "github.com/FlameInTheDark/folio/internal/database/storageeusage"
	"github.com/FlameInTheDark/folio/internal/database/users"
)

type DB struct {
	Pool *pgxpool.Pool

	Users         *users.Queries
	Nodes         *nodes.Queries
	Settings      *settings.Queries
	Files         *files.Queries
	StorageUsage  *storageusage.Queries
	Notifications *notifdb.Queries
}

func NewDatabase(ctx context.Context, dsn string) (*DB, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, errors.Wrap(err, "unable to connect to the database")
	}

	err = Migrate(pool)
	if err != nil {
		return nil, err
	}

	return &DB{
		Pool:          pool,
		Users:         users.New(pool),
		Nodes:         nodes.New(pool),
		Settings:      settings.New(pool),
		StorageUsage:  storageusage.New(pool),
		Notifications: notifdb.New(pool),
	}, nil
}

func (db *DB) Close() {
	db.Pool.Close()
}
