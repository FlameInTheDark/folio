package admin

import (
	"encoding/json"
	"time"
)

type AdminWorkspaceSettings struct {
	Name         string `json:"name" example:"My workspace"`
	ContactEmail string `json:"contact_email" example:"admin@example.com"`
}

type AdminRegistrationSettings struct {
	InviteOnly bool `json:"invite_only"`
}

type AdminStorageSettings struct {
	DefaultQuotaBytes  int64 `json:"default_quota_bytes"`
	MaxUploadBytes     int64 `json:"max_upload_bytes"`
	TrashRetentionDays int   `json:"trash_retention_days"`
	Versioning         bool  `json:"versioning"`
}

type AdminIngestSettings struct {
	ChunkSize         int   `json:"chunk_size"`
	ChunkOverlap      int   `json:"chunk_overlap"`
	VideoFrames       int   `json:"video_frames"`
	VideoAudioSeconds int   `json:"video_audio_seconds"`
	PDFPages          int   `json:"pdf_pages"`
	MaxMediaBytes     int64 `json:"max_media_bytes"`
	MaxTextBytes      int64 `json:"max_text_bytes"`
}

type AdminAISettings struct {
	Enabled                  bool                `json:"enabled"`
	IndexNewUploadsByDefault bool                `json:"index_new_uploads_by_default"`
	ReingestOnUpdate         bool                `json:"reingest_on_update"`
	ProcessMedia             bool                `json:"process_media"`
	DescriptionsEnabled      bool                `json:"descriptions_enabled"`
	ProviderID               int64               `json:"provider_id,string" swaggertype:"string"`
	EmbeddingProviderID      int64               `json:"embedding_provider_id,string" swaggertype:"string"`
	ChatModel                string              `json:"chat_model"`
	EmbeddingModel           string              `json:"embedding_model"`
	EmbeddingDimensions      int                 `json:"embedding_dimensions"`
	Ingest                   AdminIngestSettings `json:"ingest"`
	RetrievalMinScore        float64             `json:"retrieval_min_score"`
	RetrievalScoreRatio      float64             `json:"retrieval_score_ratio"`
}

type AdminSecuritySettings struct {
	RequireMFA                bool `json:"require_mfa"`
	SessionLifetimeHours      int  `json:"session_lifetime_hours"`
	ActivityRetentionDays     int  `json:"activity_retention_days"`
	NotificationRetentionDays int  `json:"notification_retention_days"`
}

type AdminWebDAVSettings struct {
	Enabled bool `json:"enabled"`
}

type AdminCalendarSettings struct {
	Enabled bool `json:"enabled"`
}

type AdminSettings struct {
	Workspace    AdminWorkspaceSettings    `json:"workspace"`
	Registration AdminRegistrationSettings `json:"registration"`
	Storage      AdminStorageSettings      `json:"storage"`
	AI           AdminAISettings           `json:"ai"`
	Security     AdminSecuritySettings     `json:"security"`
	WebDAV       AdminWebDAVSettings       `json:"webdav"`
	Calendar     AdminCalendarSettings     `json:"calendar"`
}

type AdminRequestSettings struct {
	Settings AdminSettings `json:"settings"`
	Version  int32         `json:"version"`
}

type AdminResponseSettings struct {
	Settings AdminSettings `json:"settings"`
	Version  int32         `json:"version"`
}

type AdminPublicInstance struct {
	WorkspaceName            string `json:"workspace_name"`
	InviteOnly               bool   `json:"invite_only"`
	AIEnabled                bool   `json:"ai_enabled"`
	AIDescriptionsEnabled    bool   `json:"ai_descriptions_enabled"`
	IndexNewUploadsByDefault bool   `json:"index_new_uploads_by_default"`
	AIReingestOnUpdate       bool   `json:"ai_reingest_on_update"`
	MaxUploadBytes           int64  `json:"max_upload_bytes"`
	DefaultQuotaBytes        int64  `json:"default_quota_bytes"`
	TrashRetentionDays       int    `json:"trash_retention_days"`
	Versioning               bool   `json:"versioning"`
	RequireMFA               bool   `json:"require_mfa"`
	WebDAVEnabled            bool   `json:"webdav_enabled"`
	CalendarEnabled          bool   `json:"calendar_enabled"`
}

type AdminInvitation struct {
	ID          int64      `json:"id,string" swaggertype:"string"`
	Email       string     `json:"email"`
	SystemAdmin bool       `json:"system_admin"`
	CreatedBy   int64      `json:"created_by,string" swaggertype:"string"`
	CreatorName string     `json:"creator_name"`
	ExpiresAt   time.Time  `json:"expires_at" swaggertype:"string" format:"date-time"`
	AcceptedAt  *time.Time `json:"accepted_at,omitempty" swaggertype:"string" format:"date-time"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty" swaggertype:"string" format:"date-time"`
	CreatedAt   time.Time  `json:"created_at" swaggertype:"string" format:"date-time"`
	Status      string     `json:"status" enums:"pending,accepted,revoked,expired"`
}

type AdminInvitationDelivery struct {
	ID          int64      `json:"id,string" swaggertype:"string"`
	Email       string     `json:"email"`
	SystemAdmin bool       `json:"system_admin"`
	CreatedBy   int64      `json:"created_by,string" swaggertype:"string"`
	CreatorName string     `json:"creator_name"`
	ExpiresAt   time.Time  `json:"expires_at" swaggertype:"string" format:"date-time"`
	AcceptedAt  *time.Time `json:"accepted_at,omitempty" swaggertype:"string" format:"date-time"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty" swaggertype:"string" format:"date-time"`
	CreatedAt   time.Time  `json:"created_at" swaggertype:"string" format:"date-time"`
	Status      string     `json:"status" enums:"pending,accepted,revoked,expired"`
	InviteURL   string     `json:"invite_url"`
	EmailSent   bool       `json:"email_sent"`
	EmailError  string     `json:"email_error,omitempty"`
}

type AdminInvitationValidation struct {
	Valid       bool       `json:"valid"`
	Email       string     `json:"email,omitempty"`
	SystemAdmin bool       `json:"system_admin,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty" swaggertype:"string" format:"date-time"`
	Reason      string     `json:"reason,omitempty"`
}

type AdminRequestInvitation struct {
	Email         string `json:"email" example:"colleague@example.com"`
	SystemAdmin   bool   `json:"system_admin"`
	ExpiresInDays int    `json:"expires_in_days" example:"7"`
}

type AdminRequestResendInvitation struct {
	ExpiresInDays int `json:"expires_in_days" example:"7"`
}

type AdminResponseInvitations struct {
	Items []AdminInvitation `json:"items"`
}

type AdminMember struct {
	ID            int64      `json:"id,string" swaggertype:"string"`
	Name          string     `json:"name"`
	Email         string     `json:"email"`
	SystemAdmin   bool       `json:"system_admin"`
	Disabled      bool       `json:"disabled"`
	DisabledAt    *time.Time `json:"disabled_at,omitempty" swaggertype:"string" format:"date-time"`
	CreatedAt     time.Time  `json:"created_at" swaggertype:"string" format:"date-time"`
	UsedBytes     int64      `json:"used_bytes"`
	ReservedBytes int64      `json:"reserved_bytes"`
	QuotaBytes    *int64     `json:"quota_bytes,omitempty"`
}

type AdminResponseMembers struct {
	Items []AdminMember `json:"items"`
}

type AdminRequestUpdateMember struct {
	SystemAdmin *bool `json:"system_admin,omitempty"`
	Disabled    *bool `json:"disabled,omitempty"`
}

type AdminAuditEntry struct {
	ID         int64           `json:"id,string" swaggertype:"string"`
	ActorID    *int64          `json:"actor_id,omitempty" swaggertype:"string"`
	ActorName  string          `json:"actor_name"`
	ActorEmail string          `json:"actor_email"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Metadata   json.RawMessage `json:"metadata" swaggertype:"object"`
	CreatedAt  time.Time       `json:"created_at" swaggertype:"string" format:"date-time"`
}

type AdminResponseAudit struct {
	Items []AdminAuditEntry `json:"items"`
	Total int64             `json:"total"`
}

type AdminProvider struct {
	ID          int64     `json:"id,string" swaggertype:"string"`
	Kind        string    `json:"kind" enums:"ollama,openrouter,openai-compatible"`
	Name        string    `json:"name"`
	BaseURL     string    `json:"base_url"`
	Enabled     bool      `json:"enabled"`
	HasAPIKey   bool      `json:"has_api_key"`
	APIKeyLast4 string    `json:"api_key_last4,omitempty"`
	CreatedAt   time.Time `json:"created_at" swaggertype:"string" format:"date-time"`
	UpdatedAt   time.Time `json:"updated_at" swaggertype:"string" format:"date-time"`
}

type AdminResponseProviders struct {
	Items []AdminProvider `json:"items"`
}

type AdminRequestProvider struct {
	Kind    string  `json:"kind" enums:"ollama,openrouter,openai-compatible" example:"ollama"`
	Name    string  `json:"name" example:"Ollama"`
	BaseURL string  `json:"base_url" example:"http://ollama:11434"`
	APIKey  *string `json:"api_key,omitempty"`
	Enabled *bool   `json:"enabled,omitempty"`
}

type AdminModel struct {
	Name         string   `json:"name"`
	Capabilities []string `json:"capabilities"`
	Chat         bool     `json:"chat"`
	Embedding    bool     `json:"embedding"`
	Tools        bool     `json:"tools"`
	Vision       bool     `json:"vision"`
}

type AdminResponseModels struct {
	Items []AdminModel `json:"items"`
}

type AdminProviderTestResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type AdminCounts struct {
	Total      int64 `json:"total"`
	Pending    int64 `json:"pending"`
	Processing int64 `json:"processing"`
	Indexed    int64 `json:"indexed"`
	Failed     int64 `json:"failed"`
	Skipped    int64 `json:"skipped"`
}

type AdminAIStatus struct {
	Enabled             bool          `json:"enabled"`
	Provider            AdminProvider `json:"provider"`
	ProviderHealthy     bool          `json:"provider_healthy"`
	ProviderError       string        `json:"provider_error,omitempty"`
	EmbeddingAvailable  bool          `json:"embedding_available"`
	EmbeddingModel      string        `json:"embedding_model"`
	EmbeddingDimensions int           `json:"embedding_dimensions"`
	EmbeddingError      string        `json:"embedding_error,omitempty"`
	ChatAvailable       bool          `json:"chat_available"`
	ChatModel           string        `json:"chat_model"`
	ChatToolsEnabled    bool          `json:"chat_tools_enabled"`
	ChatVisionEnabled   bool          `json:"chat_vision_enabled"`
	ChatAudioEnabled    bool          `json:"chat_audio_enabled"`
	ChatReason          string        `json:"chat_reason,omitempty"`
	ProcessMedia        bool          `json:"process_media"`
	Counts              AdminCounts   `json:"counts"`
	LastAppliedAt       *time.Time    `json:"last_applied_at,omitempty" swaggertype:"string" format:"date-time"`
}

type AdminReindexResponse struct {
	Queued int `json:"queued"`
}
