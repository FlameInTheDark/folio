package drive

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	maxShareLinkTTLSeconds = int64(10 * 365 * 24 * time.Hour / time.Second)
	shareLinkCacheTTL      = 20 * time.Second
	shareLinkVersionKey    = "sharelinks:version"
)

type cachedShareLinkResolution struct {
	Link nodes.ShareLink `json:"link"`
	Root nodes.Node      `json:"root"`
}

func newShareLinkToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashShareLinkToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

// ShareLinkExpired reports whether a share link has passed its expiry time.
func ShareLinkExpired(link nodes.ShareLink, now time.Time) bool {
	return link.ExpiresAt.Valid && !link.ExpiresAt.Time.After(now)
}

// OwnedShareableNode loads a node and verifies that userID owns it and that the
// root node is not being shared.
func (s *Service) OwnedShareableNode(ctx context.Context, userID, nodeID int64) (nodes.Node, error) {
	node, err := s.nodes.GetNode(ctx, nodeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, httpError(http.StatusNotFound, "not found")
		}
		return nodes.Node{}, httpError(http.StatusInternalServerError, "unable to get node")
	}
	if node.DeletedAt.Valid {
		return nodes.Node{}, httpError(http.StatusNotFound, "not found")
	}
	if node.Kind == nodes.NodeKindRoot {
		return nodes.Node{}, httpError(http.StatusBadRequest, "bad request")
	}
	if node.OwnerID != userID {
		return nodes.Node{}, httpError(http.StatusForbidden, "write not allowed")
	}
	return node, nil
}

func (s *Service) ListShareLinks(ctx context.Context, userID, nodeID int64) ([]nodes.ShareLink, error) {
	if _, err := s.OwnedShareableNode(ctx, userID, nodeID); err != nil {
		return nil, err
	}
	rows, err := s.nodes.ListShareLinksForNode(ctx, nodeID)
	if err != nil {
		return nil, httpError(http.StatusInternalServerError, "unable to list node shares")
	}
	return rows, nil
}

func (s *Service) CreateShareLink(ctx context.Context, userID, nodeID int64, rawMode string, ttlSeconds int64) (nodes.ShareLink, string, error) {
	mode := strings.ToLower(strings.TrimSpace(rawMode))
	if mode == "" {
		mode = "permitted"
	}
	if mode != "everyone" && mode != "permitted" {
		return nodes.ShareLink{}, "", httpError(http.StatusBadRequest, "bad request")
	}
	if ttlSeconds < 0 || ttlSeconds > maxShareLinkTTLSeconds {
		return nodes.ShareLink{}, "", httpError(http.StatusBadRequest, "bad request")
	}
	if _, err := s.OwnedShareableNode(ctx, userID, nodeID); err != nil {
		return nodes.ShareLink{}, "", err
	}
	token, err := newShareLinkToken()
	if err != nil {
		return nodes.ShareLink{}, "", httpError(http.StatusInternalServerError, "unable to update node share")
	}
	now := time.Now()
	var expiresAt pgtype.Timestamptz
	if ttlSeconds > 0 {
		expiresAt = pgtype.Timestamptz{Time: now.Add(time.Duration(ttlSeconds) * time.Second), Valid: true}
	}
	link, err := s.nodes.CreateShareLink(ctx, nodes.CreateShareLinkParams{
		ID:        s.id.Generate().Int64(),
		NodeID:    nodeID,
		TokenHash: hashShareLinkToken(token),
		Role:      nodes.ShareRoleViewer,
		Mode:      mode,
		ExpiresAt: expiresAt,
		CreatedBy: userID,
	})
	if err != nil {
		return nodes.ShareLink{}, "", httpError(http.StatusInternalServerError, "unable to update node share")
	}
	return link, token, nil
}

func (s *Service) DeleteShareLink(ctx context.Context, userID, nodeID, linkID int64) error {
	if _, err := s.OwnedShareableNode(ctx, userID, nodeID); err != nil {
		return err
	}
	n, err := s.nodes.DeleteShareLink(ctx, nodes.DeleteShareLinkParams{ID: linkID, NodeID: nodeID})
	if err != nil {
		return httpError(http.StatusInternalServerError, "unable to remove node share")
	}
	if n == 0 {
		return httpError(http.StatusNotFound, "not found")
	}
	if s.cache != nil {
		s.cache.Bump(ctx, shareLinkVersionKey)
	}
	return nil
}

func (s *Service) ResolveShareLink(ctx context.Context, token string, userID int64) (nodes.ShareLink, nodes.Node, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nodes.ShareLink{}, nodes.Node{}, httpError(http.StatusNotFound, "not found")
	}
	tokenHash := hashShareLinkToken(token)
	cacheKey := ""
	if s.cache != nil {
		cacheKey = fmt.Sprintf("sharelinks:resolve:%d:%s:%d", s.cache.Version(ctx, shareLinkVersionKey), tokenHash, userID)
		var cached cachedShareLinkResolution
		if s.cache.GetJSON(ctx, cacheKey, &cached) {
			if ShareLinkExpired(cached.Link, time.Now()) {
				return nodes.ShareLink{}, nodes.Node{}, httpError(http.StatusGone, "share link expired")
			}
			return cached.Link, cached.Root, nil
		}
	}
	link, err := s.nodes.GetShareLinkByTokenHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.ShareLink{}, nodes.Node{}, httpError(http.StatusNotFound, "not found")
		}
		return nodes.ShareLink{}, nodes.Node{}, httpError(http.StatusInternalServerError, "unable to get node")
	}
	if ShareLinkExpired(link, time.Now()) {
		return nodes.ShareLink{}, nodes.Node{}, httpError(http.StatusGone, "share link expired")
	}
	root, err := s.nodes.GetNode(ctx, link.NodeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.ShareLink{}, nodes.Node{}, httpError(http.StatusNotFound, "not found")
		}
		return nodes.ShareLink{}, nodes.Node{}, httpError(http.StatusInternalServerError, "unable to get node")
	}
	if root.DeletedAt.Valid {
		return nodes.ShareLink{}, nodes.Node{}, httpError(http.StatusNotFound, "not found")
	}
	if link.Mode == "permitted" {
		if userID <= 0 {
			return nodes.ShareLink{}, nodes.Node{}, httpError(http.StatusUnauthorized, "authentication required")
		}
		allowed, err := s.nodes.CanReadNode(ctx, nodes.CanReadNodeParams{NodeID: root.ID, UserID: userID})
		if err != nil {
			return nodes.ShareLink{}, nodes.Node{}, httpError(http.StatusInternalServerError, "unable to check write permissions")
		}
		if !allowed {
			return nodes.ShareLink{}, nodes.Node{}, httpError(http.StatusForbidden, "read not allowed")
		}
	}
	if cacheKey != "" {
		s.cache.SetJSON(ctx, cacheKey, cachedShareLinkResolution{Link: link, Root: root}, shareLinkCacheTTL)
	}
	return link, root, nil
}

func (s *Service) ShareNodeInScope(ctx context.Context, rootID, nodeID int64) (nodes.Node, error) {
	allowed, err := s.nodes.IsNodeInSubtree(ctx, nodes.IsNodeInSubtreeParams{RootID: rootID, NodeID: nodeID})
	if err != nil {
		return nodes.Node{}, httpError(http.StatusInternalServerError, "unable to get node")
	}
	if !allowed {
		return nodes.Node{}, httpError(http.StatusNotFound, "not found")
	}
	node, err := s.nodes.GetNode(ctx, nodeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, httpError(http.StatusNotFound, "not found")
		}
		return nodes.Node{}, httpError(http.StatusInternalServerError, "unable to get node")
	}
	if node.DeletedAt.Valid {
		return nodes.Node{}, httpError(http.StatusNotFound, "not found")
	}
	return node, nil
}
