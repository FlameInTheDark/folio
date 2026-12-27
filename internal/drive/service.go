package drive

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/cache"
	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/nodelocks"
	"github.com/FlameInTheDark/folio/internal/queue"
	"github.com/FlameInTheDark/folio/internal/storage"
	"github.com/bwmarrin/snowflake"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Error carries the HTTP status WebDAV should report for a drive operation.
type Error struct {
	Status  int
	Message string
	Cause   error
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return http.StatusText(e.Status)
}

func (e *Error) Unwrap() error { return e.Cause }

func httpError(status int, message string) error {
	return &Error{Status: status, Message: message}
}

// StatusOf returns the HTTP status for an error.
func StatusOf(err error) int {
	var de *Error
	if errors.As(err, &de) {
		return de.Status
	}
	if err == nil {
		return http.StatusOK
	}
	return http.StatusInternalServerError
}

type Service struct {
	pool          *pgxpool.Pool
	admin         *adminservice.Service
	nodes         *nodes.Queries
	files         *dbfiles.Queries
	storage       storage.Storage
	queue         queue.Queue
	ingestQueue   queue.Queue
	metadataQueue queue.Queue
	id            *snowflake.Node
	cache         *cache.Cache
}

func New(pool *pgxpool.Pool, store storage.Storage, tasks, ingestTasks queue.Queue, id *snowflake.Node, adminService *adminservice.Service) *Service {
	return &Service{
		pool:        pool,
		admin:       adminService,
		nodes:       nodes.New(pool),
		files:       dbfiles.New(pool),
		storage:     store,
		queue:       tasks,
		ingestQueue: ingestTasks,
		id:          id,
	}
}

func (s *Service) Nodes() *nodes.Queries { return s.nodes }
func (s *Service) Files() *dbfiles.Queries {
	return s.files
}
func (s *Service) Pool() *pgxpool.Pool { return s.pool }

func (s *Service) SetCache(c *cache.Cache) {
	if s != nil {
		s.cache = c
	}
}

func (s *Service) SetMetadataQueue(q queue.Queue) {
	if s != nil {
		s.metadataQueue = q
	}
}

type Policy struct {
	Mode                 dbfiles.IngestMode
	ProfileID            int64
	RetentionDays        int32
	MaxFileSize          int64
	AllowedMimes         []string
	GenerateDescriptions *bool
	ReingestOnUpdate     *bool
}

// MergePolicy resolves a folder policy chain ordered deepest ancestor first.
func MergePolicy(rows []dbfiles.FolderPolicy) Policy {
	p := Policy{Mode: dbfiles.IngestModeInherit}
	modeSet := false
	for _, r := range rows {
		if !modeSet && r.Mode != dbfiles.IngestModeInherit {
			p.Mode = r.Mode
			modeSet = true
		}
		if p.ProfileID == 0 && r.IngestProfileID != nil {
			p.ProfileID = *r.IngestProfileID
		}
		if p.RetentionDays == 0 && r.RetentionDays != nil {
			p.RetentionDays = *r.RetentionDays
		}
		if p.MaxFileSize == 0 && r.MaxFileSize != nil {
			p.MaxFileSize = *r.MaxFileSize
		}
		if p.AllowedMimes == nil && r.AllowedMimes != nil {
			p.AllowedMimes = r.AllowedMimes
		}
		if p.GenerateDescriptions == nil && r.GenerateDescriptions != nil {
			v := *r.GenerateDescriptions
			p.GenerateDescriptions = &v
		}
		if p.ReingestOnUpdate == nil && r.ReingestOnUpdate != nil {
			v := *r.ReingestOnUpdate
			p.ReingestOnUpdate = &v
		}
	}
	if p.Mode == dbfiles.IngestModeInherit {
		p.Mode = dbfiles.IngestModeOff
	}
	return p
}

// PolicyFor loads and resolves the effective folder policy for a folder.
func PolicyFor(ctx context.Context, f *dbfiles.Queries, folderID int64) (Policy, error) {
	rows, err := f.ListPolicyChain(ctx, folderID)
	if err != nil {
		return Policy{}, err
	}
	return MergePolicy(rows), nil
}

func (s *Service) policyFor(ctx context.Context, f *dbfiles.Queries, folderID int64) (Policy, error) {
	return PolicyFor(ctx, f, folderID)
}

// CheckSize enforces the folder size limit.
func (p Policy) CheckSize(size int64) error {
	if p.MaxFileSize > 0 && size > p.MaxFileSize {
		return httpError(http.StatusRequestEntityTooLarge, "file exceeds the folder size limit")
	}
	return nil
}

// CheckMime enforces the folder allowed MIME patterns.
func (p Policy) CheckMime(mimeType string) error {
	if len(p.AllowedMimes) == 0 {
		return nil
	}
	for _, pattern := range p.AllowedMimes {
		pattern = strings.ToLower(strings.TrimSpace(pattern))
		if pattern == mimeType || pattern == "*/*" {
			return nil
		}
		if strings.HasSuffix(pattern, "/*") && strings.HasPrefix(mimeType, strings.TrimSuffix(pattern, "*")) {
			return nil
		}
	}
	return httpError(http.StatusForbidden, "file type is not allowed in this folder")
}

func (s *Service) aiSettings(ctx context.Context) (enabled, autoIndex, reingest, versioning bool, maxUpload int64) {
	enabled, autoIndex, versioning, maxUpload = true, true, true, 500_000_000
	if s.admin == nil {
		return
	}
	settings, err := s.admin.GetSettings(ctx)
	if err != nil {
		return
	}
	return settings.AI.Enabled, settings.AI.IndexNewUploadsByDefault, settings.AI.ReingestOnUpdate, settings.Storage.Versioning, settings.Storage.MaxUploadBytes
}

func (s *Service) shouldReingest(ctx context.Context, f *dbfiles.Queries, ownerID int64, pol Policy) bool {
	if s.admin == nil {
		return false
	}
	settings, err := s.admin.GetSettings(ctx)
	if err != nil || !settings.AI.Enabled || !settings.AI.ReingestOnUpdate || pol.Mode == dbfiles.IngestModeOff {
		return false
	}
	userEnabled := false
	if pol.ReingestOnUpdate == nil {
		if enabled, err := f.GetUserReingestOnUpdate(ctx, ownerID); err == nil {
			userEnabled = enabled
		}
	}
	if pol.ReingestOnUpdate != nil {
		return *pol.ReingestOnUpdate
	}
	return userEnabled
}

func (s *Service) shouldIndexNew(pol Policy, aiEnabled, autoIndex bool) bool {
	if !aiEnabled {
		return false
	}
	switch pol.Mode {
	case dbfiles.IngestModeOff, dbfiles.IngestModeManual:
		return false
	default:
		return autoIndex && (pol.Mode == dbfiles.IngestModeAuto || pol.Mode == dbfiles.IngestModeInherit)
	}
}

func (s *Service) resolveIngestProfile(ctx context.Context, f *dbfiles.Queries, ownerID int64, pol Policy) (int64, error) {
	if pol.ProfileID > 0 {
		return pol.ProfileID, nil
	}
	profile, err := f.EnsureDefaultIngestProfile(ctx, dbfiles.EnsureDefaultIngestProfileParams{
		OwnerID: ownerID,
		Config:  ingestDefaultConfig(),
	})
	if err != nil {
		return 0, err
	}
	return profile.ID, nil
}

func (s *Service) retentionDays(ctx context.Context) int {
	days := 30
	if s.admin != nil {
		if settings, err := s.admin.GetSettings(ctx); err == nil && settings.Storage.TrashRetentionDays > 0 {
			days = settings.Storage.TrashRetentionDays
		}
	}
	return days
}

func (s *Service) hasForeignLock(ctx context.Context, q nodelocks.Querier, nodeID int64, subtree bool) (bool, error) {
	var locks []nodelocks.Lock
	var err error
	if subtree {
		locks, err = nodelocks.ListForSubtree(ctx, q, nodeID)
	} else {
		locks, err = nodelocks.ListEffective(ctx, q, nodeID)
	}
	if err != nil {
		return false, err
	}
	for _, l := range locks {
		if l.Source == nodelocks.SourceWOPI {
			return true, nil
		}
	}
	return false, nil
}

func unexpected(err error, action string) error {
	if err == nil {
		return nil
	}
	return &Error{Status: http.StatusInternalServerError, Message: fmt.Sprintf("unable to %s", action), Cause: err}
}
