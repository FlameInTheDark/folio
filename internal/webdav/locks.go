package webdav

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"time"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/drive"
	"github.com/FlameInTheDark/folio/internal/nodelocks"
	"github.com/bwmarrin/snowflake"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	dav "github.com/migadu/go-webdav"
)

const (
	maxLockTTL      = time.Hour
	maxLocksPerUser = 1000
	maxSharedLocks  = 64
)

type lockSystem struct {
	pool  *pgxpool.Pool
	drive *drive.Service
	id    *snowflake.Node
}

func newLockToken() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("opaquelocktoken:%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func lockTTL(requested time.Duration) time.Duration {
	if requested <= 0 || requested > maxLockTTL {
		return maxLockTTL
	}
	return requested
}

func toDAVLock(l nodelocks.Lock) dav.Lock {
	remaining := time.Until(l.ExpiresAt)
	if remaining < 0 {
		remaining = 0
	}
	return dav.Lock{
		Token:     l.Token,
		Root:      l.RootPath,
		Recursive: l.Recursive,
		Shared:    l.Shared,
		Owner:     l.OwnerXML,
		Timeout:   remaining,
		Expires:   l.ExpiresAt,
	}
}

func (ls *lockSystem) resolve(ctx context.Context, userID int64, davPath string) (*nodes.Node, *nodes.Node, error) {
	clean, rel, err := davPathToRel(davPath)
	if err != nil {
		return nil, nil, err
	}
	_ = clean
	n, err := ls.drive.Resolve(ctx, userID, rel)
	if err == nil {
		return &n, nil, nil
	}
	if drive.StatusOf(err) != http.StatusNotFound {
		return nil, nil, driveError(err)
	}
	parent, _, err := ls.drive.ResolveParent(ctx, userID, rel)
	if err != nil {
		if drive.StatusOf(err) == http.StatusNotFound {
			return nil, nil, nil
		}
		return nil, nil, driveError(err)
	}
	return nil, &parent, nil
}

const lockSelect = `SELECT l.id, l.node_id, l.owner_id, l.created_by, l.token, l.source, l.root_path,
	l.shared, l.recursive, l.owner_xml, l.expires_at, l.created_at FROM node_locks l `

func (ls *lockSystem) Create(ctx context.Context, lock dav.Lock) (dav.Lock, error) {
	info := requestInfoFrom(ctx)
	root := path.Clean(lock.Root)
	if root == "." {
		root = "/dav"
	}
	if _, _, err := davPathToRel(root); err != nil {
		return dav.Lock{}, dav.NewHTTPError(http.StatusBadRequest, errors.New("invalid lock path"))
	}
	target, parent, err := ls.resolve(ctx, info.UserID, root)
	if err != nil {
		return dav.Lock{}, err
	}
	timeout := lockTTL(lock.Timeout)
	now := time.Now().UTC()
	expires := now.Add(timeout)
	token := newLockToken()

	var created nodelocks.Lock
	err = pgx.BeginFunc(ctx, ls.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('folio-webdav-locks:' || $1::bigint::text)::bigint)`, info.UserID); err != nil {
			return err
		}
		var total int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM node_locks WHERE owner_id = $1::bigint AND expires_at > now()`, info.UserID).Scan(&total); err != nil {
			return err
		}
		if total >= maxLocksPerUser {
			return dav.NewHTTPError(http.StatusInsufficientStorage, errors.New("too many active locks"))
		}

		var rows pgx.Rows
		var qerr error
		if target != nil {
			rows, qerr = tx.Query(ctx, lockSelect+`
				LEFT JOIN nodes locked ON locked.id = l.node_id
				JOIN nodes tgt ON tgt.id = $2::bigint
				WHERE l.owner_id = $1::bigint AND l.expires_at > now()
				  AND (
				    l.node_id = tgt.id
				    OR (l.recursive AND locked.path @> tgt.path)
				    OR ($3::boolean AND locked.path <@ tgt.path)
				    OR (l.node_id IS NULL AND l.root_path = $4::text)
				  )`, info.UserID, target.ID, lock.Recursive, root)
		} else if parent != nil {
			rows, qerr = tx.Query(ctx, lockSelect+`
				LEFT JOIN nodes locked ON locked.id = l.node_id
				JOIN nodes par ON par.id = $2::bigint
				WHERE l.owner_id = $1::bigint AND l.expires_at > now()
				  AND (
				    l.node_id = par.id
				    OR (l.recursive AND locked.path @> par.path)
				    OR (l.node_id IS NULL AND l.root_path = $3::text)
				  )`, info.UserID, parent.ID, root)
		} else {
			rows, qerr = tx.Query(ctx, lockSelect+`
				WHERE l.owner_id = $1::bigint AND l.expires_at > now()
				  AND l.node_id IS NULL AND l.root_path = $2::text`, info.UserID, root)
		}
		if qerr != nil {
			return qerr
		}
		conflicts := 0
		overlapping := 0
		for rows.Next() {
			cand, err := nodelocks.ScanLock(rows)
			if err != nil {
				rows.Close()
				return err
			}
			overlapping++
			if !(lock.Shared && cand.Shared) {
				conflicts++
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if conflicts > 0 {
			return fmt.Errorf("%w: resource is locked", dav.ErrLocked)
		}
		if lock.Shared && overlapping >= maxSharedLocks {
			return dav.NewHTTPError(http.StatusInsufficientStorage, errors.New("too many shared locks"))
		}
		var nodeID *int64
		if target != nil {
			v := target.ID
			nodeID = &v
		}
		row := tx.QueryRow(ctx, `INSERT INTO node_locks
			(id, node_id, owner_id, created_by, token, source, root_path, shared, recursive, owner_xml, expires_at, created_at)
			VALUES ($1::bigint, $2::bigint, $3::bigint, $3::bigint, $4::text, 'webdav', $5::text,
			        $6::boolean, $7::boolean, $8::text, $9::timestamptz, now())
			RETURNING `+lockColumnsNoAlias,
			ls.id.Generate().Int64(), nodeID, info.UserID, token, root, lock.Shared, lock.Recursive, lock.Owner, expires)
		var saved nodelocks.Lock
		if err := row.Scan(&saved.ID, &saved.NodeID, &saved.OwnerID, &saved.CreatedBy, &saved.Token, &saved.Source,
			&saved.RootPath, &saved.Shared, &saved.Recursive, &saved.OwnerXML, &saved.ExpiresAt, &saved.CreatedAt); err != nil {
			return err
		}
		created = saved
		return nil
	})
	if err != nil {
		var httpErr *dav.HTTPError
		if errors.As(err, &httpErr) {
			return dav.Lock{}, httpErr
		}
		if errors.Is(err, dav.ErrLocked) {
			return dav.Lock{}, err
		}
		return dav.Lock{}, dav.NewHTTPError(http.StatusInternalServerError, err)
	}
	return toDAVLock(created), nil
}

const lockColumnsNoAlias = `id, node_id, owner_id, created_by, token, source, root_path,
	shared, recursive, owner_xml, expires_at, created_at`

func (ls *lockSystem) Refresh(ctx context.Context, token string, timeout time.Duration) (dav.Lock, error) {
	info := requestInfoFrom(ctx)
	ttl := lockTTL(timeout)
	var refreshed nodelocks.Lock
	err := pgx.BeginFunc(ctx, ls.pool, func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `UPDATE node_locks
			SET expires_at = now() + ($3::bigint * interval '1 microsecond')
			WHERE source = 'webdav' AND token = $1::text AND owner_id = $2::bigint AND expires_at > now()
			RETURNING `+lockColumnsNoAlias, token, info.UserID, ttl.Microseconds())
		var l nodelocks.Lock
		if err := row.Scan(&l.ID, &l.NodeID, &l.OwnerID, &l.CreatedBy, &l.Token, &l.Source, &l.RootPath,
			&l.Shared, &l.Recursive, &l.OwnerXML, &l.ExpiresAt, &l.CreatedAt); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return dav.ErrNoSuchLock
			}
			return err
		}
		refreshed = l
		return nil
	})
	if err != nil {
		if errors.Is(err, dav.ErrNoSuchLock) {
			return dav.Lock{}, err
		}
		return dav.Lock{}, dav.NewHTTPError(http.StatusInternalServerError, err)
	}
	return toDAVLock(refreshed), nil
}

func (ls *lockSystem) Unlock(ctx context.Context, token string) error {
	info := requestInfoFrom(ctx)
	tag, err := ls.pool.Exec(ctx, `DELETE FROM node_locks
		WHERE source = 'webdav' AND token = $1::text AND owner_id = $2::bigint AND expires_at > now()`, token, info.UserID)
	if err != nil {
		return dav.NewHTTPError(http.StatusInternalServerError, err)
	}
	if tag.RowsAffected() == 0 {
		return dav.ErrNoSuchLock
	}
	return nil
}

func (ls *lockSystem) Locks(ctx context.Context, davPath string, members bool) ([]dav.Lock, error) {
	info := requestInfoFrom(ctx)
	root := path.Clean(davPath)
	target, _, err := ls.resolve(ctx, info.UserID, root)
	if err != nil {
		return nil, err
	}
	var rows pgx.Rows
	if target != nil {
		rows, err = ls.pool.Query(ctx, lockSelect+`
			JOIN nodes locked ON locked.id = l.node_id
			JOIN nodes tgt ON tgt.id = $2::bigint
			WHERE l.owner_id = $1::bigint AND l.expires_at > now() AND l.source = 'webdav'
			  AND (
			    l.node_id = tgt.id
			    OR (l.recursive AND locked.path @> tgt.path)
			    OR ($3::boolean AND locked.path <@ tgt.path)
			  )
			ORDER BY l.root_path, l.id`, info.UserID, target.ID, members)
	} else {
		rows, err = ls.pool.Query(ctx, lockSelect+`
			WHERE l.owner_id = $1::bigint AND l.expires_at > now() AND l.source = 'webdav'
			  AND l.node_id IS NULL AND l.root_path = $2::text
			ORDER BY l.id`, info.UserID, root)
	}
	if err != nil {
		return nil, dav.NewHTTPError(http.StatusInternalServerError, err)
	}
	defer rows.Close()
	locks := make([]dav.Lock, 0)
	for rows.Next() {
		l, err := nodelocks.ScanLock(rows)
		if err != nil {
			return nil, dav.NewHTTPError(http.StatusInternalServerError, err)
		}
		locks = append(locks, toDAVLock(l))
	}
	if err := rows.Err(); err != nil {
		return nil, dav.NewHTTPError(http.StatusInternalServerError, err)
	}
	sort.Slice(locks, func(i, j int) bool {
		if locks[i].Root != locks[j].Root {
			return locks[i].Root < locks[j].Root
		}
		return locks[i].Token < locks[j].Token
	})
	return locks, nil
}
