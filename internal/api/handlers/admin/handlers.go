package admin

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/ingest"
	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/gofiber/fiber/v3"
)

func convertSettings(s adminservice.Settings) AdminSettings {
	return AdminSettings{
		Workspace:    AdminWorkspaceSettings{Name: s.Workspace.Name, ContactEmail: s.Workspace.ContactEmail},
		Registration: AdminRegistrationSettings{InviteOnly: s.Registration.InviteOnly},
		Storage: AdminStorageSettings{
			DefaultQuotaBytes: s.Storage.DefaultQuotaBytes, MaxUploadBytes: s.Storage.MaxUploadBytes,
			TrashRetentionDays: s.Storage.TrashRetentionDays, Versioning: s.Storage.Versioning,
		},
		AI: AdminAISettings{
			Enabled: s.AI.Enabled, IndexNewUploadsByDefault: s.AI.IndexNewUploadsByDefault,
			ReingestOnUpdate: s.AI.ReingestOnUpdate,
			ProcessMedia:     s.AI.ProcessMedia, DescriptionsEnabled: !s.AI.DescriptionsDisabled,
			ProviderID: s.AI.ProviderID, EmbeddingProviderID: s.AI.EmbeddingProviderID, ChatModel: s.AI.ChatModel,
			EmbeddingModel: s.AI.EmbeddingModel, EmbeddingDimensions: s.AI.EmbeddingDimensions,
			Ingest: AdminIngestSettings{
				ChunkSize: s.AI.Ingest.ChunkSize, ChunkOverlap: s.AI.Ingest.ChunkOverlap,
				VideoFrames: s.AI.Ingest.VideoFrames, VideoAudioSeconds: s.AI.Ingest.VideoAudioSeconds,
				PDFPages: s.AI.Ingest.PDFPages, MaxMediaBytes: s.AI.Ingest.MaxMediaBytes,
				MaxTextBytes: s.AI.Ingest.MaxTextBytes,
			},
			RetrievalMinScore: s.AI.RetrievalMinScore, RetrievalScoreRatio: s.AI.RetrievalScoreRatio,
		},
		Security: AdminSecuritySettings{
			RequireMFA: s.Security.RequireMFA, SessionLifetimeHours: s.Security.SessionLifetimeHours,
			ActivityRetentionDays:     s.Security.ActivityRetentionDays,
			NotificationRetentionDays: s.Security.NotificationRetentionDays,
		},
		WebDAV:   AdminWebDAVSettings{Enabled: s.WebDAV.Enabled},
		Calendar: AdminCalendarSettings{Enabled: s.Calendar.Enabled},
	}
}

func convertSettingsToService(s AdminSettings) adminservice.Settings {
	return adminservice.Settings{
		Workspace:    adminservice.WorkspaceSettings{Name: s.Workspace.Name, ContactEmail: s.Workspace.ContactEmail},
		Registration: adminservice.RegistrationSettings{InviteOnly: s.Registration.InviteOnly},
		Storage: adminservice.StorageSettings{
			DefaultQuotaBytes: s.Storage.DefaultQuotaBytes, MaxUploadBytes: s.Storage.MaxUploadBytes,
			TrashRetentionDays: s.Storage.TrashRetentionDays, Versioning: s.Storage.Versioning,
		},
		AI: adminservice.AISettings{
			Enabled: s.AI.Enabled, IndexNewUploadsByDefault: s.AI.IndexNewUploadsByDefault,
			ReingestOnUpdate: s.AI.ReingestOnUpdate,
			ProcessMedia:     s.AI.ProcessMedia, DescriptionsDisabled: !s.AI.DescriptionsEnabled,
			ProviderID: s.AI.ProviderID, EmbeddingProviderID: s.AI.EmbeddingProviderID, ChatModel: s.AI.ChatModel,
			EmbeddingModel: s.AI.EmbeddingModel, EmbeddingDimensions: s.AI.EmbeddingDimensions,
			Ingest: ingest.ProfileConfig{
				ChunkSize: s.AI.Ingest.ChunkSize, ChunkOverlap: s.AI.Ingest.ChunkOverlap,
				VideoFrames: s.AI.Ingest.VideoFrames, VideoAudioSeconds: s.AI.Ingest.VideoAudioSeconds,
				PDFPages: s.AI.Ingest.PDFPages, MaxMediaBytes: s.AI.Ingest.MaxMediaBytes,
				MaxTextBytes: s.AI.Ingest.MaxTextBytes,
			},
			RetrievalMinScore: s.AI.RetrievalMinScore, RetrievalScoreRatio: s.AI.RetrievalScoreRatio,
		},
		Security: adminservice.SecuritySettings{
			RequireMFA: s.Security.RequireMFA, SessionLifetimeHours: s.Security.SessionLifetimeHours,
			ActivityRetentionDays:     s.Security.ActivityRetentionDays,
			NotificationRetentionDays: s.Security.NotificationRetentionDays,
		},
		WebDAV:   adminservice.WebDAVSettings{Enabled: s.WebDAV.Enabled},
		Calendar: adminservice.CalendarSettings{Enabled: s.Calendar.Enabled},
	}
}

func convertInvitation(inv adminservice.InvitationView) AdminInvitation {
	return AdminInvitation{
		ID: inv.ID, Email: inv.Email, SystemAdmin: inv.SystemAdmin, CreatedBy: inv.CreatedBy,
		CreatorName: inv.CreatorName, ExpiresAt: inv.ExpiresAt, AcceptedAt: inv.AcceptedAt,
		RevokedAt: inv.RevokedAt, CreatedAt: inv.CreatedAt, Status: inv.Status,
	}
}

func convertInvitationDelivery(d adminservice.InvitationDelivery) AdminInvitationDelivery {
	return AdminInvitationDelivery{
		ID: d.ID, Email: d.Email, SystemAdmin: d.SystemAdmin, CreatedBy: d.CreatedBy,
		CreatorName: d.CreatorName, ExpiresAt: d.ExpiresAt, AcceptedAt: d.AcceptedAt,
		RevokedAt: d.RevokedAt, CreatedAt: d.CreatedAt, Status: d.Status,
		InviteURL: d.InviteURL, EmailSent: d.EmailSent, EmailError: d.EmailError,
	}
}

func convertMember(m adminservice.MemberView) AdminMember {
	return AdminMember{
		ID: m.ID, Name: m.Name, Email: m.Email, SystemAdmin: m.SystemAdmin, Disabled: m.Disabled,
		DisabledAt: m.DisabledAt, CreatedAt: m.CreatedAt, UsedBytes: m.UsedBytes,
		ReservedBytes: m.ReservedBytes, QuotaBytes: m.QuotaBytes,
	}
}

func convertProvider(p adminservice.ProviderView) AdminProvider {
	return AdminProvider{
		ID: p.ID, Kind: p.Kind, Name: p.Name, BaseURL: p.BaseURL, Enabled: p.Enabled,
		HasAPIKey: p.HasAPIKey, APIKeyLast4: p.APIKeyLast4, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func parseID(c fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

func queryInt(c fiber.Ctx, name string, fallback int) int {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
}

func writeServiceError(c fiber.Ctx, err error, fallback string) error {
	switch {
	case errors.Is(err, adminservice.ErrVersionConflict), errors.Is(err, adminservice.ErrLastAdmin), errors.Is(err, adminservice.ErrInvitationGone), errors.Is(err, adminservice.ErrEmailExists):
		return api.Error(c, fiber.StatusConflict, err.Error())
	case errors.Is(err, adminservice.ErrNotFound):
		return api.Error(c, fiber.StatusNotFound, err.Error())
	case errors.Is(err, adminservice.ErrInvalidInput), errors.Is(err, adminservice.ErrInvalidSettings), errors.Is(err, adminservice.ErrInvalidProvider):
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	default:
		return api.Error(c, fiber.StatusInternalServerError, fallback)
	}
}

// Instance returns public instance settings needed before login
// @ID getInstance
// @Summary      Get public instance settings
// @Description  Returns workspace name, registration mode, and safe default settings. Does not require authentication.
// @Tags         instance
// @Produce      json
// @Success      200  {object}  AdminPublicInstance
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /instance [get]
func (e *PublicEntity) Instance(c fiber.Ctx) error {
	settings, err := e.svc.GetSettings(c.Context())
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to get instance settings")
	}
	pub := settings.Public()
	return c.JSON(AdminPublicInstance{
		WorkspaceName: pub.WorkspaceName, InviteOnly: pub.InviteOnly, AIEnabled: pub.AIEnabled,
		AIDescriptionsEnabled:    pub.AIDescriptionsEnabled,
		IndexNewUploadsByDefault: pub.IndexNewUploadsByDefault, AIReingestOnUpdate: pub.AIReingestOnUpdate,
		MaxUploadBytes:    pub.MaxUploadBytes,
		DefaultQuotaBytes: pub.DefaultQuotaBytes, TrashRetentionDays: pub.TrashRetentionDays,
		Versioning: pub.Versioning, RequireMFA: pub.RequireMFA, WebDAVEnabled: pub.WebDAVEnabled,
		CalendarEnabled: pub.CalendarEnabled,
	})
}

// ValidateInvitation validates an invitation token
// @ID validateInvitation
// @Summary      Validate an invitation token
// @Description  Checks whether an invitation token is pending and still valid. Used by the registration page.
// @Tags         invitations
// @Produce      json
// @Param        token path string true "Invitation token"
// @Success      200  {object}  AdminInvitationValidation
// @Router       /auth/invitations/{token} [get]
func (e *PublicEntity) ValidateInvitation(c fiber.Ctx) error {
	token := strings.TrimSpace(c.Params("token"))
	validation := e.svc.ValidateInvitation(c.Context(), token)
	return c.JSON(AdminInvitationValidation{
		Valid: validation.Valid, Email: validation.Email, SystemAdmin: validation.SystemAdmin,
		ExpiresAt: validation.ExpiresAt, Reason: validation.Reason,
	})
}

// GetSettings returns admin settings
// @ID getAdminSettings
// @Summary      Get admin settings
// @Description  Returns all instance settings and the optimistic concurrency version.
// @Tags         admin
// @Produce      json
// @Success      200  {object}  AdminResponseSettings
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/settings [get]
func (e *Entity) GetSettings(c fiber.Ctx) error {
	settings, version, err := e.svc.GetSettingsWithVersion(c.Context())
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to get settings")
	}
	return c.JSON(AdminResponseSettings{Settings: convertSettings(settings), Version: version})
}

// UpdateSettings updates admin settings
// @ID updateAdminSettings
// @Summary      Update admin settings
// @Description  Validates and saves instance settings. Requires the current settings version and returns 409 on conflict.
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        request body AdminRequestSettings true "Updated settings"
// @Success      200  {object}  AdminResponseSettings
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      409  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/settings [patch]
func (e *Entity) UpdateSettings(c fiber.Ctx) error {
	param := new(AdminRequestSettings)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, "bad request")
	}
	actorID := auth.UserIDFrom(c)
	settings, version, err := e.svc.SaveSettings(c.Context(), actorID, param.Version, convertSettingsToService(param.Settings))
	if err != nil {
		return writeServiceError(c, err, "unable to update settings")
	}
	return c.JSON(AdminResponseSettings{Settings: convertSettings(settings), Version: version})
}

// ListMembers lists workspace members
// @ID listAdminMembers
// @Summary      List workspace members
// @Description  Returns all members with role, disabled state, and storage usage.
// @Tags         admin
// @Produce      json
// @Success      200  {object}  AdminResponseMembers
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/members [get]
func (e *Entity) ListMembers(c fiber.Ctx) error {
	members, err := e.svc.ListMembers(c.Context())
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to list members")
	}
	items := make([]AdminMember, 0, len(members))
	for _, member := range members {
		items = append(items, convertMember(member))
	}
	return c.JSON(AdminResponseMembers{Items: items})
}

// UpdateMember updates a member's role or disabled state
// @ID updateAdminMember
// @Summary      Update a member
// @Description  Promotes/demotes a system administrator or disables/reactivates a member. The last active administrator cannot be removed or disabled.
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        id      path string                   true "Member ID"
// @Param        request body AdminRequestUpdateMember true "Member changes"
// @Success      200     {object}  AdminMember
// @Failure      400     {object}  api.ApiErrorResponse
// @Failure      401     {object}  api.ApiErrorResponse
// @Failure      403     {object}  api.ApiErrorResponse
// @Failure      404     {object}  api.ApiErrorResponse
// @Failure      409     {object}  api.ApiErrorResponse
// @Failure      500     {object}  api.ApiErrorResponse
// @Router       /admin/members/{id} [patch]
func (e *Entity) UpdateMember(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid member id")
	}
	param := new(AdminRequestUpdateMember)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, "bad request")
	}
	if param.SystemAdmin == nil && param.Disabled == nil {
		return api.Error(c, fiber.StatusBadRequest, "no changes supplied")
	}
	actorID := auth.UserIDFrom(c)
	result, err := e.svc.UpdateMember(c.Context(), actorID, id, param.SystemAdmin, param.Disabled)
	if err != nil {
		return writeServiceError(c, err, "unable to update member")
	}
	if e.kratosAdmin != nil && result.KratosID != "" {
		kctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if result.NowDisabled {
			if err := e.kratosAdmin.RevokeSessions(kctx, result.KratosID); err != nil {
				slog.Warn("unable to revoke disabled member sessions", slog.Int64("member_id", id), slog.String("error", err.Error()))
			}
			if err := e.kratosAdmin.SetIdentityState(kctx, result.KratosID, false); err != nil {
				slog.Warn("unable to mark kratos identity inactive", slog.Int64("member_id", id), slog.String("error", err.Error()))
			}
		} else if result.NowActive {
			if err := e.kratosAdmin.SetIdentityState(kctx, result.KratosID, true); err != nil {
				slog.Warn("unable to mark kratos identity active", slog.Int64("member_id", id), slog.String("error", err.Error()))
			}
		}
	}
	return c.JSON(convertMember(result.Member))
}

// RevokeMemberSessions revokes all sessions for a member
// @ID revokeAdminMemberSessions
// @Summary      Revoke member sessions
// @Description  Signs a member out of all active Kratos sessions.
// @Tags         admin
// @Param        id path string true "Member ID"
// @Success      204
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      502  {object}  api.ApiErrorResponse
// @Router       /admin/members/{id}/revoke-sessions [post]
func (e *Entity) RevokeMemberSessions(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid member id")
	}
	kratosID, err := e.svc.GetMemberKratosID(c.Context(), id)
	if err != nil {
		return writeServiceError(c, err, "unable to load member")
	}
	if e.kratosAdmin == nil {
		return api.Error(c, fiber.StatusBadGateway, "kratos admin api is unavailable")
	}
	kctx, cancel := context.WithTimeout(c.Context(), 8*time.Second)
	defer cancel()
	if err := e.kratosAdmin.RevokeSessions(kctx, kratosID); err != nil {
		return api.Error(c, fiber.StatusBadGateway, "unable to revoke member sessions")
	}
	_ = e.svc.Audit(c.Context(), auth.UserIDFrom(c), "member.sessions_revoked", "member", strconv.FormatInt(id, 10), nil)
	e.svc.InvalidateAuthCache(c.Context())
	return c.SendStatus(fiber.StatusNoContent)
}

// ListInvitations lists invitations
// @ID listAdminInvitations
// @Summary      List invitations
// @Description  Returns pending, accepted, revoked, and expired invitations.
// @Tags         admin
// @Produce      json
// @Param        limit  query int false "Page size" minimum(1) maximum(500) default(200)
// @Param        offset query int false "Offset" minimum(0) default(0)
// @Success      200  {object}  AdminResponseInvitations
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/invitations [get]
func (e *Entity) ListInvitations(c fiber.Ctx) error {
	items, err := e.svc.ListInvitations(c.Context(), queryInt(c, "limit", 200), queryInt(c, "offset", 0))
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to list invitations")
	}
	out := make([]AdminInvitation, 0, len(items))
	for _, item := range items {
		out = append(out, convertInvitation(item))
	}
	return c.JSON(AdminResponseInvitations{Items: out})
}

// CreateInvitation creates a workspace invitation
// @ID createAdminInvitation
// @Summary      Create an invitation
// @Description  Creates an invitation and returns a copyable invite link. If SMTP is configured, an invitation email is also sent.
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        request body AdminRequestInvitation true "Invitation details"
// @Success      201  {object}  AdminInvitationDelivery
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      409  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/invitations [post]
func (e *Entity) CreateInvitation(c fiber.Ctx) error {
	param := new(AdminRequestInvitation)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, "bad request")
	}
	actorID := auth.UserIDFrom(c)
	delivery, err := e.svc.CreateInvitation(c.Context(), actorID, param.Email, param.SystemAdmin, param.ExpiresInDays)
	if err != nil {
		return writeServiceError(c, err, "unable to create invitation")
	}
	return c.Status(fiber.StatusCreated).JSON(convertInvitationDelivery(delivery))
}

// ResendInvitation rotates and resends an invitation
// @ID resendAdminInvitation
// @Summary      Resend an invitation
// @Description  Rotates the invite token, extends expiry, and returns a new copyable link. Sends email when SMTP is configured.
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        id      path string                         true "Invitation ID"
// @Param        request body AdminRequestResendInvitation false "New expiry"
// @Success      200     {object}  AdminInvitationDelivery
// @Failure      400     {object}  api.ApiErrorResponse
// @Failure      401     {object}  api.ApiErrorResponse
// @Failure      403     {object}  api.ApiErrorResponse
// @Failure      404     {object}  api.ApiErrorResponse
// @Failure      409     {object}  api.ApiErrorResponse
// @Failure      500     {object}  api.ApiErrorResponse
// @Router       /admin/invitations/{id}/resend [post]
func (e *Entity) ResendInvitation(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid invitation id")
	}
	param := new(AdminRequestResendInvitation)
	_ = c.Bind().Body(param)
	delivery, err := e.svc.ResendInvitation(c.Context(), auth.UserIDFrom(c), id, param.ExpiresInDays)
	if err != nil {
		return writeServiceError(c, err, "unable to resend invitation")
	}
	return c.JSON(convertInvitationDelivery(delivery))
}

// RevokeInvitation revokes a pending invitation
// @ID revokeAdminInvitation
// @Summary      Revoke an invitation
// @Description  Revokes a pending invitation so its link can no longer be used.
// @Tags         admin
// @Param        id path string true "Invitation ID"
// @Success      204
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      409  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/invitations/{id} [delete]
func (e *Entity) RevokeInvitation(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid invitation id")
	}
	if err := e.svc.RevokeInvitation(c.Context(), auth.UserIDFrom(c), id); err != nil {
		return writeServiceError(c, err, "unable to revoke invitation")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// ListAudit returns the admin audit log
// @ID listAdminAudit
// @Summary      List admin activity
// @Description  Returns administrative audit events, newest first.
// @Tags         admin
// @Produce      json
// @Param        limit  query int false "Page size" minimum(1) maximum(200) default(100)
// @Param        offset query int false "Offset" minimum(0) default(0)
// @Success      200  {object}  AdminResponseAudit
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/audit [get]
func (e *Entity) ListAudit(c fiber.Ctx) error {
	page, err := e.svc.ListAudit(c.Context(), queryInt(c, "limit", 100), queryInt(c, "offset", 0))
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to list activity")
	}
	items := make([]AdminAuditEntry, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, AdminAuditEntry{
			ID: item.ID, ActorID: item.ActorID, ActorName: item.ActorName, ActorEmail: item.ActorEmail,
			Action: item.Action, TargetType: item.TargetType, TargetID: item.TargetID,
			Metadata: item.Metadata, CreatedAt: item.CreatedAt,
		})
	}
	return c.JSON(AdminResponseAudit{Items: items, Total: page.Total})
}

// AIStatus returns AI runtime status
// @ID getAdminAIStatus
// @Summary      Get AI and indexing status
// @Description  Reports runtime model availability, provider errors, and file indexing counts.
// @Tags         admin
// @Produce      json
// @Success      200  {object}  AdminAIStatus
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/ai/status [get]
func (e *Entity) AIStatus(c fiber.Ctx) error {
	runtime := e.svc.Runtime()
	if runtime == nil {
		return api.Error(c, fiber.StatusServiceUnavailable, "AI runtime is unavailable")
	}
	status, err := runtime.Status(c.Context())
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to get AI status")
	}
	return c.JSON(AdminAIStatus{
		Enabled: status.Enabled, Provider: convertProvider(status.Provider),
		ProviderHealthy: status.ProviderHealthy, ProviderError: status.ProviderError,
		EmbeddingAvailable: status.EmbeddingAvailable, EmbeddingModel: status.EmbeddingModel,
		EmbeddingDimensions: status.EmbeddingDimensions, EmbeddingError: status.EmbeddingError,
		ChatAvailable: status.ChatAvailable, ChatModel: status.ChatModel,
		ChatToolsEnabled: status.ChatToolsEnabled, ChatVisionEnabled: status.ChatVisionEnabled,
		ChatAudioEnabled: status.ChatAudioEnabled,
		ChatReason:       status.ChatReason, ProcessMedia: status.ProcessMedia,
		Counts: AdminCounts{
			Total: status.Counts.Total, Pending: status.Counts.Pending, Processing: status.Counts.Processing,
			Indexed: status.Counts.Indexed, Failed: status.Counts.Failed, Skipped: status.Counts.Skipped,
		},
		LastAppliedAt: status.LastAppliedAt,
	})
}

// Reindex queues all files for AI indexing
// @ID adminReindex
// @Summary      Reindex all files
// @Description  Marks all active files as pending and queues them for embedding ingestion and search indexing.
// @Tags         admin
// @Produce      json
// @Success      202  {object}  AdminReindexResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      409  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/ai/reindex [post]
func (e *Entity) Reindex(c fiber.Ctx) error {
	runtime := e.svc.Runtime()
	if runtime == nil {
		return api.Error(c, fiber.StatusServiceUnavailable, "AI runtime is unavailable")
	}
	queued, err := runtime.ReindexAll(c.Context(), auth.UserIDFrom(c), "admin_requested")
	if err != nil {
		if strings.Contains(err.Error(), "disabled") {
			return api.Error(c, fiber.StatusConflict, err.Error())
		}
		slog.Error("admin reindex failed", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, "unable to start reindex")
	}
	return c.Status(fiber.StatusAccepted).JSON(AdminReindexResponse{Queued: queued})
}

// ListProviders lists configured AI providers
// @ID listAdminAIProviders
// @Summary      List AI providers
// @Description  Returns configured AI providers without API keys.
// @Tags         admin
// @Produce      json
// @Success      200  {object}  AdminResponseProviders
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/ai/providers [get]
func (e *Entity) ListProviders(c fiber.Ctx) error {
	providers, err := e.svc.ListProviders(c.Context())
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to list providers")
	}
	items := make([]AdminProvider, 0, len(providers))
	for _, provider := range providers {
		items = append(items, convertProvider(provider))
	}
	return c.JSON(AdminResponseProviders{Items: items})
}

// CreateProvider creates an AI provider
// @ID createAdminAIProvider
// @Summary      Create an AI provider
// @Description  Adds an AI provider. Supports Ollama, OpenRouter, and custom OpenAI-compatible API providers.
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        request body AdminRequestProvider true "Provider configuration"
// @Success      201  {object}  AdminProvider
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/ai/providers [post]
func (e *Entity) CreateProvider(c fiber.Ctx) error {
	param := new(AdminRequestProvider)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, "bad request")
	}
	provider, err := e.svc.CreateProvider(c.Context(), auth.UserIDFrom(c), adminservice.ProviderInput{
		Kind: param.Kind, Name: param.Name, BaseURL: param.BaseURL, APIKey: param.APIKey, Enabled: param.Enabled,
	})
	if err != nil {
		return writeServiceError(c, err, "unable to create provider")
	}
	return c.Status(fiber.StatusCreated).JSON(convertProvider(provider))
}

// UpdateProvider updates an AI provider
// @ID updateAdminAIProvider
// @Summary      Update an AI provider
// @Description  Updates provider name, base URL, API key, or enabled state.
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        id      path string               true "Provider ID"
// @Param        request body AdminRequestProvider true "Provider configuration"
// @Success      200     {object}  AdminProvider
// @Failure      400     {object}  api.ApiErrorResponse
// @Failure      401     {object}  api.ApiErrorResponse
// @Failure      403     {object}  api.ApiErrorResponse
// @Failure      404     {object}  api.ApiErrorResponse
// @Failure      500     {object}  api.ApiErrorResponse
// @Router       /admin/ai/providers/{id} [patch]
func (e *Entity) UpdateProvider(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid provider id")
	}
	param := new(AdminRequestProvider)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, "bad request")
	}
	provider, err := e.svc.UpdateProvider(c.Context(), auth.UserIDFrom(c), id, adminservice.ProviderInput{
		Kind: param.Kind, Name: param.Name, BaseURL: param.BaseURL, APIKey: param.APIKey, Enabled: param.Enabled,
	})
	if err != nil {
		return writeServiceError(c, err, "unable to update provider")
	}
	return c.JSON(convertProvider(provider))
}

// DeleteProvider deletes an AI provider
// @ID deleteAdminAIProvider
// @Summary      Delete an AI provider
// @Description  Deletes an AI provider that is not currently selected in AI settings.
// @Tags         admin
// @Param        id path string true "Provider ID"
// @Success      204
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/ai/providers/{id} [delete]
func (e *Entity) DeleteProvider(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid provider id")
	}
	if err := e.svc.DeleteProvider(c.Context(), auth.UserIDFrom(c), id); err != nil {
		return writeServiceError(c, err, "unable to delete provider")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// TestProvider tests connectivity to an AI provider
// @ID testAdminAIProvider
// @Summary      Test an AI provider
// @Description  Calls the provider model listing endpoint and reports success or the connection error.
// @Tags         admin
// @Produce      json
// @Param        id path string true "Provider ID"
// @Success      200  {object}  AdminProviderTestResponse
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Router       /admin/ai/providers/{id}/test [post]
func (e *Entity) TestProvider(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid provider id")
	}
	runtime := e.svc.Runtime()
	if runtime == nil {
		return c.JSON(AdminProviderTestResponse{OK: false, Error: "AI runtime is unavailable"})
	}
	if err := runtime.TestProvider(c.Context(), id); err != nil {
		return c.JSON(AdminProviderTestResponse{OK: false, Error: err.Error()})
	}
	return c.JSON(AdminProviderTestResponse{OK: true})
}

func capabilitySet(capabilities []string) map[string]struct{} {
	set := make(map[string]struct{}, len(capabilities))
	for _, capability := range capabilities {
		value := strings.ToLower(strings.TrimSpace(capability))
		if value != "" {
			set[value] = struct{}{}
		}
	}
	return set
}

func hasAnyCapability(caps map[string]struct{}, names ...string) bool {
	for _, name := range names {
		if _, ok := caps[name]; ok {
			return true
		}
	}
	return false
}

func modelView(m llm.Model) AdminModel {
	caps := capabilitySet(m.Capabilities)
	embedding := hasAnyCapability(caps, "embedding", "embeddings", "embed")
	explicitChat := hasAnyCapability(caps, "completion", "chat", "generate")
	// Only models that explicitly advertise a text/chat capability are shown
	// in the chat model selector. Tools/vision alone are not enough because
	// embedding models may also advertise vision/audio support.
	chat := explicitChat || (!embedding && hasAnyCapability(caps, "tools", "vision"))
	return AdminModel{
		Name: m.Name, Capabilities: m.Capabilities, Chat: chat,
		Embedding: embedding, Tools: hasAnyCapability(caps, "tools"), Vision: hasAnyCapability(caps, "vision"),
	}
}

// ListModels lists models available on an AI provider
// @ID listAdminAIModels
// @Summary      List provider models
// @Description  Returns installed models and their capabilities for the selected provider.
// @Tags         admin
// @Produce      json
// @Param        provider_id query string false "Provider ID (defaults to the selected provider)"
// @Success      200  {object}  AdminResponseModels
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/ai/models [get]
func (e *Entity) ListModels(c fiber.Ctx) error {
	providerID := int64(0)
	if raw := strings.TrimSpace(c.Query("provider_id")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return api.Error(c, fiber.StatusBadRequest, "invalid provider id")
		}
		providerID = parsed
	}
	if providerID == 0 {
		settings, err := e.svc.GetSettings(c.Context())
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, "unable to get settings")
		}
		providerID = settings.AI.ProviderID
	}
	runtime := e.svc.Runtime()
	if runtime == nil {
		return api.Error(c, fiber.StatusServiceUnavailable, "AI runtime is unavailable")
	}
	models, err := runtime.ListModels(c.Context(), providerID)
	if err != nil {
		return api.Error(c, fiber.StatusBadGateway, "unable to list provider models")
	}
	items := make([]AdminModel, 0, len(models))
	for _, model := range models {
		items = append(items, modelView(model))
	}
	return c.JSON(AdminResponseModels{Items: items})
}
