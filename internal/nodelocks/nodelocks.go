package nodelocks

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	SourceWebDAV = "webdav"
	SourceWOPI   = "wopi"
)

// Lock is an active node lock. WOPI locks are always exclusive and non-recursive.
type Lock struct {
	ID        int64
	NodeID    *int64
	OwnerID   int64
	CreatedBy int64
	Token     string
	Source    string
	RootPath  string
	Shared    bool
	Recursive bool
	OwnerXML  string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Querier is implemented by pgxpool.Pool, pgx.Tx and generated query wrappers
// that expose raw query methods.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

const lockColumns = `l.id, l.node_id, l.owner_id, l.created_by, l.token, l.source, l.root_path,
	l.shared, l.recursive, l.owner_xml, l.expires_at, l.created_at`

// ScanLock scans a row selected with lockColumns.
func ScanLock(row pgx.Row) (Lock, error) {
	var l Lock
	err := row.Scan(&l.ID, &l.NodeID, &l.OwnerID, &l.CreatedBy, &l.Token, &l.Source, &l.RootPath,
		&l.Shared, &l.Recursive, &l.OwnerXML, &l.ExpiresAt, &l.CreatedAt)
	return l, err
}

// Effective returns the most specific active lock covering nodeID: a lock on the
// node itself, or an ancestor folder's recursive lock. Exact node locks are
// preferred, then WOPI locks, then the most recently expiring lock.
func Effective(ctx context.Context, q Querier, nodeID int64, forUpdate bool) (Lock, bool, error) {
	query := `SELECT ` + lockColumns + `
		FROM node_locks l
		JOIN nodes locked ON locked.id = l.node_id
		JOIN nodes target ON target.id = $1::bigint
		WHERE l.expires_at > now()
		  AND l.owner_id = target.owner_id
		  AND (l.node_id = target.id OR (l.recursive AND locked.path @> target.path))
		ORDER BY (l.node_id = target.id) DESC, (l.source = 'wopi') DESC, l.expires_at DESC
		LIMIT 1`
	if forUpdate {
		query += ` FOR UPDATE OF l`
	}
	lock, err := ScanLock(q.QueryRow(ctx, query, nodeID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Lock{}, false, nil
	}
	if err != nil {
		return Lock{}, false, err
	}
	return lock, true, nil
}

// ListEffective returns all active locks covering nodeID.
func ListEffective(ctx context.Context, q Querier, nodeID int64) ([]Lock, error) {
	rows, err := q.Query(ctx, `SELECT `+lockColumns+`
		FROM node_locks l
		JOIN nodes locked ON locked.id = l.node_id
		JOIN nodes target ON target.id = $1::bigint
		WHERE l.expires_at > now()
		  AND l.owner_id = target.owner_id
		  AND (l.node_id = target.id OR (l.recursive AND locked.path @> target.path))
		ORDER BY l.expires_at, l.id`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows)
}

// ListForSubtree returns active locks covering the subtree rooted at nodeID,
// including recursive locks on ancestors and locks on descendants.
func ListForSubtree(ctx context.Context, q Querier, nodeID int64) ([]Lock, error) {
	rows, err := q.Query(ctx, `SELECT `+lockColumns+`
		FROM node_locks l
		JOIN nodes locked ON locked.id = l.node_id
		JOIN nodes target ON target.id = $1::bigint
		WHERE l.expires_at > now()
		  AND l.owner_id = target.owner_id
		  AND (
		    l.node_id = target.id
		    OR locked.path <@ target.path
		    OR (l.recursive AND locked.path @> target.path)
		  )
		ORDER BY l.expires_at, l.id`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows)
}

// ListByOwner returns all active locks in a user's tree, optionally in a subtree.
func ListByOwner(ctx context.Context, q Querier, ownerID int64) ([]Lock, error) {
	rows, err := q.Query(ctx, `SELECT `+lockColumns+`
		FROM node_locks l
		WHERE l.expires_at > now() AND l.owner_id = $1::bigint
		ORDER BY l.id`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows)
}

func collect(rows pgx.Rows) ([]Lock, error) {
	locks := make([]Lock, 0)
	for rows.Next() {
		l, err := ScanLock(rows)
		if err != nil {
			return nil, err
		}
		locks = append(locks, l)
	}
	return locks, rows.Err()
}

// DeleteExpired removes expired locks.
func DeleteExpired(ctx context.Context, q Querier) error {
	_, err := q.Exec(ctx, `DELETE FROM node_locks WHERE expires_at <= now()`)
	return err
}
