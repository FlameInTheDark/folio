package drive

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/jackc/pgx/v5"
)

type DescriptionResult struct {
	Node        nodes.Node
	Description files.FileDescription
	Exists      bool
}

func (s *Service) readableFileDescriptionNode(ctx context.Context, userID, nodeID int64) (nodes.Node, error) {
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
	allowed, err := s.nodes.CanReadNode(ctx, nodes.CanReadNodeParams{NodeID: nodeID, UserID: userID})
	if err != nil {
		return nodes.Node{}, httpError(http.StatusInternalServerError, "unable to check write permissions")
	}
	if !allowed {
		return nodes.Node{}, httpError(http.StatusForbidden, "read not allowed")
	}
	if node.Kind != nodes.NodeKindFile {
		return nodes.Node{}, httpError(http.StatusBadRequest, "not a file")
	}
	return node, nil
}

func (s *Service) ownedFileDescriptionNode(ctx context.Context, userID, nodeID int64) (nodes.Node, error) {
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
	if node.Kind != nodes.NodeKindFile {
		return nodes.Node{}, httpError(http.StatusBadRequest, "not a file")
	}
	if node.OwnerID != userID {
		return nodes.Node{}, httpError(http.StatusForbidden, "write not allowed")
	}
	return node, nil
}

func (s *Service) loadDescriptionResult(ctx context.Context, node nodes.Node) (DescriptionResult, error) {
	desc, err := s.files.GetFileDescription(ctx, node.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DescriptionResult{Node: node}, nil
		}
		return DescriptionResult{}, httpError(http.StatusInternalServerError, "unable to get node")
	}
	return DescriptionResult{Node: node, Description: desc, Exists: true}, nil
}

func (s *Service) queueDescriptionRefresh(ctx context.Context, nodeID int64) {
	var indexEventID, ingestEventID int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.files.WithTx(tx)
		indexID, err := q.UpsertFileIndexEvent(ctx, nodeID)
		if err != nil {
			return err
		}
		ingestID, err := q.UpsertFileIngestEvent(ctx, nodeID)
		if err != nil {
			return err
		}
		indexEventID, ingestEventID = indexID, ingestID
		return nil
	})
	if err != nil {
		slog.Warn("unable to queue description reindex", slog.Int64("node_id", nodeID), slog.String("error", err.Error()))
		return
	}
	if s.queue != nil && indexEventID != 0 {
		if err := s.queue.Enqueue(ctx, strconv.FormatInt(indexEventID, 10)); err != nil {
			slog.Warn("unable to enqueue search event", slog.Int64("event_id", indexEventID), slog.String("error", err.Error()))
		}
	}
	if s.ingestQueue != nil && ingestEventID != 0 {
		if err := s.ingestQueue.Enqueue(ctx, strconv.FormatInt(ingestEventID, 10)); err != nil {
			slog.Warn("unable to enqueue ingest event", slog.Int64("event_id", ingestEventID), slog.String("error", err.Error()))
		}
	}
}

func (s *Service) GetFileDescription(ctx context.Context, userID, nodeID int64) (DescriptionResult, error) {
	node, err := s.readableFileDescriptionNode(ctx, userID, nodeID)
	if err != nil {
		return DescriptionResult{}, err
	}
	return s.loadDescriptionResult(ctx, node)
}

func (s *Service) UpdateUserDescription(ctx context.Context, userID, nodeID int64, text string) (DescriptionResult, error) {
	node, err := s.ownedFileDescriptionNode(ctx, userID, nodeID)
	if err != nil {
		return DescriptionResult{}, err
	}
	if err := s.files.UpsertUserDescription(ctx, files.UpsertUserDescriptionParams{NodeID: nodeID, Text: text, UserID: userID}); err != nil {
		return DescriptionResult{}, httpError(http.StatusInternalServerError, "unable to get node")
	}
	s.queueDescriptionRefresh(ctx, nodeID)
	return s.loadDescriptionResult(ctx, node)
}

func (s *Service) EditAIDescription(ctx context.Context, userID, nodeID int64, text string) (DescriptionResult, error) {
	node, err := s.ownedFileDescriptionNode(ctx, userID, nodeID)
	if err != nil {
		return DescriptionResult{}, err
	}
	if node.CurrentVersionID == nil {
		return DescriptionResult{}, httpError(http.StatusConflict, "description is required")
	}
	if err := s.files.EditAIDescription(ctx, files.EditAIDescriptionParams{NodeID: nodeID, Text: text, VersionID: *node.CurrentVersionID}); err != nil {
		return DescriptionResult{}, httpError(http.StatusInternalServerError, "unable to get node")
	}
	s.queueDescriptionRefresh(ctx, nodeID)
	return s.loadDescriptionResult(ctx, node)
}

func (s *Service) DeleteAIDescription(ctx context.Context, userID, nodeID int64) (DescriptionResult, error) {
	node, err := s.ownedFileDescriptionNode(ctx, userID, nodeID)
	if err != nil {
		return DescriptionResult{}, err
	}
	if err := s.files.DeleteAIDescription(ctx, nodeID); err != nil {
		return DescriptionResult{}, httpError(http.StatusInternalServerError, "unable to get node")
	}
	s.queueDescriptionRefresh(ctx, nodeID)
	return s.loadDescriptionResult(ctx, node)
}

func (s *Service) RegenerateAIDescription(ctx context.Context, userID, nodeID int64) (DescriptionResult, error) {
	if _, err := s.ownedFileDescriptionNode(ctx, userID, nodeID); err != nil {
		return DescriptionResult{}, err
	}
	if s.admin != nil {
		settings, err := s.admin.GetSettings(ctx)
		if err != nil {
			return DescriptionResult{}, httpError(http.StatusInternalServerError, "unable to get node")
		}
		if !settings.AI.Enabled || settings.AI.DescriptionsDisabled {
			return DescriptionResult{}, httpError(http.StatusConflict, "AI descriptions are unavailable")
		}
		if runtime := s.admin.Runtime(); runtime != nil {
			status, statusErr := runtime.Status(ctx)
			if statusErr != nil {
				return DescriptionResult{}, httpError(http.StatusInternalServerError, "unable to get node")
			}
			if !status.Enabled || !status.EmbeddingAvailable || !status.ChatAvailable {
				return DescriptionResult{}, httpError(http.StatusConflict, "AI descriptions are unavailable")
			}
		}
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.files.WithTx(tx)
		if err := q.ClearAIDescriptionForRegenerate(ctx, nodeID); err != nil {
			return err
		}
		return q.ForceVersionDescription(ctx, nodeID)
	})
	if err != nil {
		return DescriptionResult{}, httpError(http.StatusInternalServerError, "unable to get node")
	}
	node, err := s.nodes.GetNode(ctx, nodeID)
	if err != nil {
		return DescriptionResult{}, httpError(http.StatusInternalServerError, "unable to get node")
	}
	result, err := s.loadDescriptionResult(ctx, node)
	if err != nil {
		return DescriptionResult{}, err
	}
	s.queueDescriptionRefresh(ctx, nodeID)
	return result, nil
}
