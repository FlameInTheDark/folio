package webdav

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/bwmarrin/snowflake"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrUnauthorized = errors.New("invalid webdav credentials")
	ErrCredential   = errors.New("invalid credential")
)

type Credential struct {
	ID         int64      `json:"id,string" swaggertype:"string"`
	Label      string     `json:"label"`
	ReadOnly   bool       `json:"read_only"`
	CreatedAt  time.Time  `json:"created_at" swaggertype:"string" format:"date-time"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty" swaggertype:"string" format:"date-time"`
}

type AuthPrincipal struct {
	CredentialID int64
	UserID       int64
	Email        string
	Name         string
	ReadOnly     bool
}

type CredentialStore struct {
	pool *pgxpool.Pool
	id   *snowflake.Node
}

func NewCredentialStore(pool *pgxpool.Pool, id *snowflake.Node) *CredentialStore {
	return &CredentialStore{pool: pool, id: id}
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func generateToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "folio_dav_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

func (s *CredentialStore) List(ctx context.Context, userID int64) ([]Credential, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, label, read_only, created_at, last_used_at
		FROM webdav_credentials WHERE user_id = $1::bigint
		ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Credential, 0)
	for rows.Next() {
		var c Credential
		if err := rows.Scan(&c.ID, &c.Label, &c.ReadOnly, &c.CreatedAt, &c.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *CredentialStore) Create(ctx context.Context, userID int64, label string, readOnly bool) (Credential, string, error) {
	label = strings.TrimSpace(label)
	if label == "" || len([]rune(label)) > 80 {
		return Credential{}, "", ErrCredential
	}
	token, err := generateToken()
	if err != nil {
		return Credential{}, "", err
	}
	c := Credential{ID: s.id.Generate().Int64(), Label: label, ReadOnly: readOnly, CreatedAt: time.Now().UTC()}
	if _, err := s.pool.Exec(ctx, `INSERT INTO webdav_credentials (id, user_id, label, password_hash, read_only, created_at)
		VALUES ($1::bigint, $2::bigint, $3::text, $4::text, $5::boolean, now())`,
		c.ID, userID, label, hashToken(token), readOnly); err != nil {
		return Credential{}, "", err
	}
	return c, token, nil
}

func (s *CredentialStore) Delete(ctx context.Context, userID, id int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM webdav_credentials WHERE id = $1::bigint AND user_id = $2::bigint`, id, userID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// Authenticate validates an email + app password pair and returns the active
// user. Disabled accounts are rejected.
func (s *CredentialStore) Authenticate(ctx context.Context, email, password string) (AuthPrincipal, error) {
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return AuthPrincipal{}, ErrUnauthorized
	}
	var p AuthPrincipal
	var disabledAt *time.Time
	err := s.pool.QueryRow(ctx, `SELECT c.id, c.user_id, c.read_only, u.email, u.name, u.disabled_at
		FROM webdav_credentials c
		JOIN users u ON u.id = c.user_id
		WHERE c.password_hash = $1::text AND lower(u.email) = lower($2::text)`,
		hashToken(password), email).Scan(&p.CredentialID, &p.UserID, &p.ReadOnly, &p.Email, &p.Name, &disabledAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AuthPrincipal{}, ErrUnauthorized
		}
		return AuthPrincipal{}, err
	}
	if disabledAt != nil {
		return AuthPrincipal{}, ErrUnauthorized
	}
	_, _ = s.pool.Exec(ctx, `UPDATE webdav_credentials
		SET last_used_at = now()
		WHERE id = $1::bigint
		  AND (last_used_at IS NULL OR last_used_at < now() - interval '5 minutes')`, p.CredentialID)
	return p, nil
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="Folio WebDAV", charset="UTF-8"`)
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}
