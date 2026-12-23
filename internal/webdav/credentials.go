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

	dbwebdav "github.com/FlameInTheDark/folio/internal/database/webdav"
	"github.com/bwmarrin/snowflake"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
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
	q  *dbwebdav.Queries
	id *snowflake.Node
}

func NewCredentialStore(pool *pgxpool.Pool, id *snowflake.Node) *CredentialStore {
	return &CredentialStore{q: dbwebdav.New(pool), id: id}
}

func credentialFromRow(id int64, label string, readOnly bool, createdAt, lastUsedAt pgtype.Timestamptz) Credential {
	c := Credential{
		ID:        id,
		Label:     label,
		ReadOnly:  readOnly,
		CreatedAt: createdAt.Time,
	}
	if lastUsedAt.Valid {
		t := lastUsedAt.Time
		c.LastUsedAt = &t
	}
	return c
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
	rows, err := s.q.ListWebDAVCredentials(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Credential, 0, len(rows))
	for _, row := range rows {
		out = append(out, credentialFromRow(row.ID, row.Label, row.ReadOnly, row.CreatedAt, row.LastUsedAt))
	}
	return out, nil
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
	row, err := s.q.CreateWebDAVCredential(ctx, dbwebdav.CreateWebDAVCredentialParams{
		ID:           s.id.Generate().Int64(),
		UserID:       userID,
		Label:        label,
		PasswordHash: hashToken(token),
		ReadOnly:     readOnly,
	})
	if err != nil {
		return Credential{}, "", err
	}
	return credentialFromRow(row.ID, row.Label, row.ReadOnly, row.CreatedAt, row.LastUsedAt), token, nil
}

func (s *CredentialStore) Delete(ctx context.Context, userID, id int64) (bool, error) {
	affected, err := s.q.DeleteWebDAVCredential(ctx, dbwebdav.DeleteWebDAVCredentialParams{
		ID:     id,
		UserID: userID,
	})
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// Authenticate validates an email + app password pair and returns the active
// user. Disabled accounts are rejected.
func (s *CredentialStore) Authenticate(ctx context.Context, email, password string) (AuthPrincipal, error) {
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return AuthPrincipal{}, ErrUnauthorized
	}
	row, err := s.q.AuthenticateWebDAVCredential(ctx, dbwebdav.AuthenticateWebDAVCredentialParams{
		PasswordHash: hashToken(password),
		Email:        email,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AuthPrincipal{}, ErrUnauthorized
		}
		return AuthPrincipal{}, err
	}
	if row.DisabledAt.Valid {
		return AuthPrincipal{}, ErrUnauthorized
	}
	_ = s.q.TouchWebDAVCredentialLastUsed(ctx, row.ID)
	return AuthPrincipal{
		CredentialID: row.ID,
		UserID:       row.UserID,
		Email:        row.Email,
		Name:         row.Name,
		ReadOnly:     row.ReadOnly,
	}, nil
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="Folio WebDAV", charset="UTF-8"`)
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}
