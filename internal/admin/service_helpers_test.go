package admin

import (
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestInvitationTokenHelpers(t *testing.T) {
	first := HashInvitationToken(" token ")
	if len(first) != 64 {
		t.Fatalf("HashInvitationToken length = %d", len(first))
	}
	if _, err := hex.DecodeString(first); err != nil {
		t.Fatalf("HashInvitationToken is not hex: %v", err)
	}
	if first != HashInvitationToken("token") {
		t.Fatal("HashInvitationToken should trim whitespace")
	}
	if first == HashInvitationToken("other") {
		t.Fatal("different tokens should hash differently")
	}

	token, err := newInvitationToken()
	if err != nil {
		t.Fatalf("newInvitationToken() error = %v", err)
	}
	if len(token) != 43 || strings.ContainsAny(token, "+/=") {
		t.Fatalf("newInvitationToken() = %q, want 43 url-safe chars without padding", token)
	}
	second, err := newInvitationToken()
	if err != nil || second == token {
		t.Fatalf("second newInvitationToken() = %q, %v; want unique token", second, err)
	}
}

func TestInvitationStatus(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	future := pgtype.Timestamptz{Time: now.Add(time.Hour), Valid: true}
	past := pgtype.Timestamptz{Time: now.Add(-time.Hour), Valid: true}
	nowTS := pgtype.Timestamptz{Time: now, Valid: true}

	if got := invitationStatus(now, past, past, past); got != "revoked" {
		t.Fatalf("revoked status = %q", got)
	}
	if got := invitationStatus(now, pgtype.Timestamptz{Time: now, Valid: true}, pgtype.Timestamptz{}, past); got != "accepted" {
		t.Fatalf("accepted status = %q", got)
	}
	if got := invitationStatus(now, pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{}); got != "expired" {
		t.Fatalf("missing expiry status = %q", got)
	}
	if got := invitationStatus(now, pgtype.Timestamptz{}, pgtype.Timestamptz{}, nowTS); got != "expired" {
		t.Fatalf("expiry equal to now status = %q", got)
	}
	if got := invitationStatus(now, pgtype.Timestamptz{}, pgtype.Timestamptz{}, past); got != "expired" {
		t.Fatalf("past expiry status = %q", got)
	}
	if got := invitationStatus(now, pgtype.Timestamptz{}, pgtype.Timestamptz{}, future); got != "pending" {
		t.Fatalf("future expiry status = %q", got)
	}
}

func TestTimePointerAndUUIDString(t *testing.T) {
	if timePtr(pgtype.Timestamptz{}) != nil {
		t.Fatal("invalid timestamp should return nil")
	}
	ts := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	ptr := timePtr(pgtype.Timestamptz{Time: ts, Valid: true})
	if ptr == nil || !ptr.Equal(ts) {
		t.Fatalf("timePtr() = %v, want %v", ptr, ts)
	}

	if got := uuidString(pgtype.UUID{}); got != "" {
		t.Fatalf("uuidString(invalid) = %q, want empty", got)
	}
	uuid := pgtype.UUID{
		Bytes: [16]byte{0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef},
		Valid: true,
	}
	if got := uuidString(uuid); got != "01234567-89ab-cdef-0123-456789abcdef" {
		t.Fatalf("uuidString() = %q", got)
	}
}

func TestNormalizeForSave(t *testing.T) {
	settings := Settings{}
	settings.Workspace.Name = "  My Workspace  "
	settings.Workspace.ContactEmail = " admin@example.com "
	settings.AI.ChatModel = " model "
	settings.AI.EmbeddingModel = " embed "
	settings.Storage.DefaultQuotaBytes = 123
	got := settings.NormalizeForSave()
	if got.Workspace.Name != "My Workspace" || got.Workspace.ContactEmail != "admin@example.com" ||
		got.AI.ChatModel != "model" || got.AI.EmbeddingModel != "embed" || got.Storage.DefaultQuotaBytes != 123 {
		t.Fatalf("NormalizeForSave() = %+v", got)
	}
}

func TestValidateProviderInput(t *testing.T) {
	kind, name, baseURL, err := validateProviderInput("", "  Local  ", " http://localhost:11434/ ")
	if err != nil || kind != "ollama" || name != "Local" || baseURL != "http://localhost:11434" {
		t.Fatalf("validateProviderInput(default) = %q, %q, %q, %v", kind, name, baseURL, err)
	}
	kind, name, baseURL, err = validateProviderInput("OpenAI", "Compat", "https://api.example.test/v1/")
	if err != nil || kind != "openai-compatible" || name != "Compat" || baseURL != "https://api.example.test/v1" {
		t.Fatalf("validateProviderInput(openai alias) = %q, %q, %q, %v", kind, name, baseURL, err)
	}
	kind, name, baseURL, err = validateProviderInput("openrouter", "Router", "")
	if err != nil || kind != "openrouter" || name != "Router" || baseURL != "https://openrouter.ai/api/v1" {
		t.Fatalf("validateProviderInput(openrouter) = %q, %q, %q, %v", kind, name, baseURL, err)
	}

	invalid := []struct {
		kind, name, baseURL string
	}{
		{"bogus", "Name", "http://localhost"},
		{"ollama", "", "http://localhost"},
		{"ollama", strings.Repeat("a", 81), "http://localhost"},
		{"ollama", "Name", ""},
		{"ollama", "Name", "ftp://localhost"},
		{"ollama", "Name", "not-a-url"},
		{"openrouter", "Name", "://bad"},
	}
	for _, tc := range invalid {
		if _, _, _, err := validateProviderInput(tc.kind, tc.name, tc.baseURL); err == nil {
			t.Errorf("validateProviderInput(%q, %q, %q) = nil error, want error", tc.kind, tc.name, tc.baseURL)
		}
	}
}

func TestSecretEncryptionRoundTrip(t *testing.T) {
	service := &Service{cfg: Config{EncryptionKey: "test-key"}}
	encrypted, err := service.encryptSecret("sk-secret-value")
	if err != nil {
		t.Fatalf("encryptSecret() error = %v", err)
	}
	if encrypted == "sk-secret-value" || strings.Contains(encrypted, "sk-secret") {
		t.Fatalf("encryptSecret() did not encrypt: %q", encrypted)
	}
	decrypted, err := service.decryptSecret(encrypted)
	if err != nil || decrypted != "sk-secret-value" {
		t.Fatalf("decryptSecret() = %q, %v", decrypted, err)
	}

	// Encryption must use a random nonce.
	again, err := service.encryptSecret("sk-secret-value")
	if err != nil || again == encrypted {
		t.Fatalf("encryptSecret() repeated nonce: %q vs %q, %v", again, encrypted, err)
	}

	defaultService := &Service{}
	encryptedDefault, err := defaultService.encryptSecret("value")
	if err != nil {
		t.Fatalf("default encryptSecret() error = %v", err)
	}
	if decrypted, err := defaultService.decryptSecret(encryptedDefault); err != nil || decrypted != "value" {
		t.Fatalf("default decryptSecret() = %q, %v", decrypted, err)
	}
	if _, err := service.decryptSecret(encryptedDefault); err == nil {
		t.Fatal("decryptSecret with wrong key should fail")
	}
	if _, err := service.decryptSecret("not-base64!"); err == nil {
		t.Fatal("invalid base64 should fail")
	}
	if _, err := service.decryptSecret("AAAA"); err == nil {
		t.Fatal("truncated ciphertext should fail")
	}
}
