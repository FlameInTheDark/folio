package metadata

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/queue"
)

const maxWorkerErrorLength = 500

type Worker struct {
	service *Service
	files   *files.Queries
	cfg     Config
}

func NewWorker(service *Service) *Worker {
	cfg := DefaultConfig()
	if service != nil {
		cfg = service.Config()
	}
	var queries *files.Queries
	if service != nil {
		queries = service.files
	}
	return &Worker{service: service, files: queries, cfg: cfg}
}

func (w *Worker) Run(ctx context.Context) {
	slog.Info("metadata worker started")
	defer slog.Info("metadata worker stopped")
	if w.service == nil {
		return
	}

	var wg sync.WaitGroup
	active := &sync.Map{}
	sem := make(chan struct{}, w.cfg.Concurrency)
	dispatch := func(event files.Outbox) {
		if _, loaded := active.Load(event.ID); loaded {
			return
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return
		}
		if _, loaded := active.LoadOrStore(event.ID, struct{}{}); loaded {
			<-sem
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				active.Delete(event.ID)
				<-sem
			}()
			if err := w.processEvent(ctx, event); err != nil && ctx.Err() == nil {
				slog.Warn(
					"metadata event failed",
					slog.Int64("event_id", event.ID),
					slog.Int64("node_id", event.AggregateID),
					slog.String("error", safeLogError(err)),
				)
			}
		}()
	}

	w.drainOutbox(ctx, dispatch)
	ticker := time.NewTicker(w.cfg.PollInterval)
	defer ticker.Stop()

loop:
	for ctx.Err() == nil {
		if w.service.queue != nil {
			rawID, err := w.service.queue.Dequeue(ctx, time.Second)
			if err == nil {
				if event, ok := w.loadQueuedEvent(ctx, rawID); ok {
					dispatch(event)
				}
			} else if ctx.Err() == nil && !errors.Is(err, queue.ErrEmpty) {
				slog.Warn("unable to read metadata queue", slog.String("error", err.Error()))
				select {
				case <-ctx.Done():
				case <-time.After(500 * time.Millisecond):
				}
			}
		} else {
			select {
			case <-ctx.Done():
			case <-time.After(w.cfg.PollInterval):
			}
		}
		select {
		case <-ctx.Done():
			break loop
		case <-ticker.C:
			w.drainOutbox(ctx, dispatch)
		default:
		}
	}
	wg.Wait()
}

func (w *Worker) drainOutbox(ctx context.Context, dispatch func(files.Outbox)) {
	events, err := w.files.ListReadyOutboxEvents(ctx, files.ListReadyOutboxEventsParams{
		EventType:   EventFileMetadata,
		MaxAttempts: int32(w.cfg.MaxAttempts),
		BatchSize:   int32(w.cfg.BatchSize),
	})
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("unable to list metadata outbox events", slog.String("error", err.Error()))
		}
		return
	}
	for _, event := range events {
		if ctx.Err() != nil {
			return
		}
		dispatch(event)
	}
}

func (w *Worker) loadQueuedEvent(ctx context.Context, rawID string) (files.Outbox, bool) {
	eventID, err := strconv.ParseInt(strings.TrimSpace(rawID), 10, 64)
	if err != nil {
		slog.Warn("invalid metadata queue message", slog.String("value", rawID))
		return files.Outbox{}, false
	}
	event, err := w.files.GetOutboxEvent(ctx, eventID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
			slog.Warn("unable to load metadata outbox event", slog.Int64("event_id", eventID), slog.String("error", err.Error()))
		}
		return files.Outbox{}, false
	}
	if event.ProcessedAt.Valid || event.EventType != EventFileMetadata || event.Attempts >= int32(w.cfg.MaxAttempts) {
		return files.Outbox{}, false
	}
	return event, true
}

func (w *Worker) processEvent(ctx context.Context, event files.Outbox) error {
	if event.EventType != EventFileMetadata {
		return nil
	}
	var payload eventPayload
	if len(event.Payload) > 0 {
		_ = json.Unmarshal(event.Payload, &payload)
	}
	nodeID := payload.NodeID
	if nodeID == 0 {
		nodeID = event.AggregateID
	}
	versionID := payload.VersionID

	source, err := w.files.GetFileMetadataSource(ctx, nodeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return w.completeEvent(ctx, event)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return w.failTransient(ctx, event, nodeID, versionID, "unable to load file information")
	}
	if versionID == 0 {
		versionID = source.VersionID
	}
	if source.VersionID != versionID {
		// A newer version superseded this event; the new version has its own event.
		return w.completeEvent(ctx, event)
	}
	affected, err := w.files.MarkFileMetadataProcessing(ctx, files.MarkFileMetadataProcessingParams{
		NodeID:    nodeID,
		VersionID: source.VersionID,
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return w.failTransient(ctx, event, nodeID, source.VersionID, "unable to update metadata status")
	}
	if affected == 0 {
		return w.completeEvent(ctx, event)
	}
	if source.SizeBytes > w.cfg.MaxFileBytes {
		return w.failPermanent(ctx, event, nodeID, source.VersionID, fmt.Sprintf("file exceeds metadata analysis size limit (%d MB)", w.cfg.MaxFileBytes>>20))
	}

	tmpPath, size, sha, err := w.materializeFile(ctx, source)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var tooLarge *fileTooLargeError
		if errors.As(err, &tooLarge) {
			return w.failPermanent(ctx, event, nodeID, source.VersionID, tooLarge.Error())
		}
		return w.failTransient(ctx, event, nodeID, source.VersionID, "unable to read file from storage")
	}
	defer func() { _ = os.Remove(tmpPath) }()

	if sha != "" && source.Sha256 == "" {
		if err := w.files.SetBlobSHA256(ctx, files.SetBlobSHA256Params{S3Key: source.S3Key, Sha256: sha}); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return w.failTransient(ctx, event, nodeID, source.VersionID, "unable to save file checksum")
		}
	}

	extractCtx, cancel := context.WithTimeout(ctx, w.cfg.OverallTimeout)
	defer cancel()
	doc, status, errMsg, err := w.service.extractor.Extract(extractCtx, ExtractInput{
		Path:       tmpPath,
		Name:       source.Name,
		MimeType:   source.MimeType,
		SizeBytes:  size,
		StorageKey: source.S3Key,
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(extractCtx.Err(), context.DeadlineExceeded) {
			return w.failPermanent(ctx, event, nodeID, source.VersionID, "metadata extraction timed out")
		}
		return w.failTransient(ctx, event, nodeID, source.VersionID, "metadata extraction failed")
	}
	if doc == nil {
		return w.failPermanent(ctx, event, nodeID, source.VersionID, "metadata extraction returned no data")
	}
	data, err := encodeDocument(doc, w.cfg.MaxJSONBytes)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return w.failPermanent(ctx, event, nodeID, source.VersionID, "metadata document exceeds the storage limit")
	}
	if status != StatusReady && status != StatusUnsupported {
		status = StatusReady
	}
	saved, err := w.files.SaveFileMetadata(ctx, files.SaveFileMetadataParams{
		Status:           status,
		Metadata:         data,
		Error:            errMsg,
		ExtractorVersion: ExtractorVersion,
		NodeID:           nodeID,
		VersionID:        source.VersionID,
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return w.failTransient(ctx, event, nodeID, source.VersionID, "unable to save metadata")
	}
	if saved == 0 {
		return w.completeEvent(ctx, event)
	}
	return w.completeEvent(ctx, event)
}

type fileTooLargeError struct {
	message string
}

func (e *fileTooLargeError) Error() string { return e.message }

func (w *Worker) materializeFile(ctx context.Context, source files.GetFileMetadataSourceRow) (string, int64, string, error) {
	pattern := "folio-metadata-*" + safeTempExtension(source.Name)
	file, err := os.CreateTemp(w.cfg.TempDir, pattern)
	if err != nil {
		return "", 0, "", err
	}
	tmpPath := file.Name()
	_ = file.Chmod(0o600)
	cleanup := func() {
		_ = file.Close()
		_ = os.Remove(tmpPath)
	}
	reader, err := w.service.storage.OpenRange(ctx, source.S3Key, 0, -1)
	if err != nil {
		cleanup()
		return "", 0, "", err
	}
	defer func() { _ = reader.Close() }()

	wantHash := source.Sha256 == ""
	var hasher hash.Hash
	var writer io.Writer = file
	if wantHash {
		hasher = sha256.New()
		writer = io.MultiWriter(file, hasher)
	}
	written, err := io.Copy(writer, io.LimitReader(reader, w.cfg.MaxFileBytes+1))
	if err != nil {
		cleanup()
		return "", 0, "", err
	}
	if written > w.cfg.MaxFileBytes {
		cleanup()
		return "", 0, "", &fileTooLargeError{message: fmt.Sprintf("file exceeds metadata analysis size limit (%d MB)", w.cfg.MaxFileBytes>>20)}
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", 0, "", err
	}
	sha := ""
	if hasher != nil {
		sha = hex.EncodeToString(hasher.Sum(nil))
	}
	return tmpPath, written, sha, nil
}

func safeTempExtension(name string) string {
	ext := extensionOf(name)
	if ext == "" || len(ext) > 10 {
		return ".bin"
	}
	return "." + ext
}

func (w *Worker) completeEvent(ctx context.Context, event files.Outbox) error {
	return w.files.MarkOutboxProcessed(ctx, event.ID)
}

func (w *Worker) failTransient(ctx context.Context, event files.Outbox, nodeID, versionID int64, message string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := w.files.FailOutboxEvent(ctx, files.FailOutboxEventParams{ID: event.ID, LastError: truncateError(message)}); err != nil {
		return err
	}
	if event.Attempts+1 >= int32(w.cfg.MaxAttempts) && nodeID != 0 && versionID != 0 {
		_, _ = w.files.SaveFileMetadataFailure(context.WithoutCancel(ctx), files.SaveFileMetadataFailureParams{
			Status:    StatusFailed,
			Error:     truncateError(message),
			NodeID:    nodeID,
			VersionID: versionID,
		})
	}
	return errors.New(message)
}

func (w *Worker) failPermanent(ctx context.Context, event files.Outbox, nodeID, versionID int64, message string) error {
	message = truncateError(message)
	if _, err := w.files.SaveFileMetadataFailure(ctx, files.SaveFileMetadataFailureParams{
		Status:    StatusFailed,
		Error:     message,
		NodeID:    nodeID,
		VersionID: versionID,
	}); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return w.failTransient(ctx, event, nodeID, versionID, "unable to update metadata status")
	}
	return w.completeEvent(ctx, event)
}

func truncateError(message string) string {
	message = cleanText(message, maxWorkerErrorLength)
	if len(message) > maxWorkerErrorLength {
		message = message[:maxWorkerErrorLength]
	}
	return message
}

func safeLogError(err error) string {
	if err == nil {
		return ""
	}
	message := err.Error()
	if strings.ContainsAny(message, `/\`) {
		return "metadata event failed"
	}
	return truncateError(message)
}
