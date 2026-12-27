package admin

import (
	"strings"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/ingest"
	"github.com/FlameInTheDark/folio/internal/llm"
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
