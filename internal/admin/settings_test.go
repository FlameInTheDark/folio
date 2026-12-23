package admin

import (
	"testing"
)

func TestDefaultSettingsAreValid(t *testing.T) {
	settings := DefaultSettings(Defaults{})
	if err := settings.Validate(); err != nil {
		t.Fatalf("default settings should be valid: %v", err)
	}
	pub := settings.Public()
	if !pub.AIEnabled || !pub.AIDescriptionsEnabled || pub.InviteOnly || pub.WebDAVEnabled || settings.WebDAV.Enabled {
		t.Fatalf("unexpected public defaults: %+v", pub)
	}
}

func TestSettingsValidationRejectsInvalidValues(t *testing.T) {
	base := DefaultSettings(Defaults{})
	tests := []struct {
		name   string
		mutate func(*Settings)
	}{
		{"empty workspace", func(s *Settings) { s.Workspace.Name = " " }},
		{"bad contact", func(s *Settings) { s.Workspace.ContactEmail = "not-an-email" }},
		{"small quota", func(s *Settings) { s.Storage.DefaultQuotaBytes = 10 }},
		{"bad upload limit", func(s *Settings) { s.Storage.MaxUploadBytes = 10 }},
		{"bad trash retention", func(s *Settings) { s.Storage.TrashRetentionDays = 0 }},
		{"empty chat model", func(s *Settings) { s.AI.ChatModel = "" }},
		{"bad dimensions", func(s *Settings) { s.AI.EmbeddingDimensions = 0 }},
		{"overlap not smaller than chunk", func(s *Settings) {
			s.AI.Ingest.ChunkSize = 100
			s.AI.Ingest.ChunkOverlap = 100
		}},
		{"bad min score", func(s *Settings) { s.AI.RetrievalMinScore = 1.5 }},
		{"bad score ratio", func(s *Settings) { s.AI.RetrievalScoreRatio = 0 }},
		{"bad session lifetime", func(s *Settings) { s.Security.SessionLifetimeHours = 0 }},
		{"bad activity retention", func(s *Settings) { s.Security.ActivityRetentionDays = 0 }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			settings := base
			tc.mutate(&settings)
			if err := settings.Validate(); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}
}

func TestNormalizeFillsMissingFields(t *testing.T) {
	defaults := Defaults{ChatModel: "chat", EmbeddingModel: "embed", EmbeddingDimensions: 512}
	normalized := (Settings{}).Normalize(defaults)
	if normalized.AI.ChatModel != "chat" || normalized.AI.EmbeddingModel != "embed" || normalized.AI.EmbeddingDimensions != 512 {
		t.Fatalf("AI defaults not applied: %+v", normalized.AI)
	}
	if normalized.Security.SessionLifetimeHours != DefaultSessionHours {
		t.Fatalf("session lifetime = %d", normalized.Security.SessionLifetimeHours)
	}
	if normalized.AI.Ingest.ChunkSize == 0 || normalized.Storage.DefaultQuotaBytes == 0 {
		t.Fatalf("defaults not applied: %+v", normalized)
	}
}
