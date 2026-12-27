package drive

import (
	"context"
	"net/http"
	"testing"
	"time"

	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestCleanName(t *testing.T) {
	name, err := CleanName("  report.pdf  ")
	if err != nil || name != "report.pdf" {
		t.Fatalf("CleanName() = %q, %v", name, err)
	}
	for _, invalid := range []string{"", "   ", "a/b", "CON.txt", "bad:name"} {
		if _, err := CleanName(invalid); err == nil {
			t.Errorf("CleanName(%q) = nil error, want error", invalid)
		}
	}
}

func TestMergePolicyAndChecks(t *testing.T) {
	profile := int64(7)
	retention := int32(30)
	maxSize := int64(100)
	generate := true
	reingest := false
	rows := []dbfiles.FolderPolicy{
		{
			Mode:                 dbfiles.IngestModeAuto,
			IngestProfileID:      &profile,
			RetentionDays:        &retention,
			MaxFileSize:          &maxSize,
			AllowedMimes:         []string{"image/*", "application/pdf"},
			GenerateDescriptions: &generate,
			ReingestOnUpdate:     &reingest,
		},
		{
			Mode:            dbfiles.IngestModeOff,
			AllowedMimes:    []string{"text/plain"},
			MaxFileSize:     ptrInt64(999),
			RetentionDays:   ptrInt32(10),
			IngestProfileID: ptrInt64(9),
		},
	}
	pol := MergePolicy(rows)
	if pol.Mode != dbfiles.IngestModeAuto || pol.ProfileID != 7 || pol.RetentionDays != 30 || pol.MaxFileSize != 100 {
		t.Fatalf("MergePolicy() = %+v", pol)
	}
	if pol.GenerateDescriptions == nil || !*pol.GenerateDescriptions || pol.ReingestOnUpdate == nil || *pol.ReingestOnUpdate {
		t.Fatalf("pointer overrides not copied: %+v", pol)
	}
	if len(pol.AllowedMimes) != 2 || pol.AllowedMimes[0] != "image/*" {
		t.Fatalf("AllowedMimes = %v", pol.AllowedMimes)
	}
	if got := MergePolicy(nil); got.Mode != dbfiles.IngestModeOff {
		t.Fatalf("MergePolicy(nil).Mode = %q, want off", got.Mode)
	}

	if err := pol.CheckSize(100); err != nil {
		t.Fatalf("CheckSize(100) error = %v", err)
	}
	if err := pol.CheckSize(101); StatusOf(err) != http.StatusRequestEntityTooLarge {
		t.Fatalf("CheckSize(101) error = %v", err)
	}
	if err := pol.CheckMime("image/png"); err != nil {
		t.Fatalf("CheckMime(image/png) error = %v", err)
	}
	if err := pol.CheckMime("application/pdf"); err != nil {
		t.Fatalf("CheckMime(application/pdf) error = %v", err)
	}
	if err := pol.CheckMime("text/plain"); StatusOf(err) != http.StatusForbidden {
		t.Fatalf("CheckMime(text/plain) error = %v", err)
	}
}

func ptrInt64(v int64) *int64 { return &v }
func ptrInt32(v int32) *int32 { return &v }

func TestBlobKeyAndShareLinkExpiry(t *testing.T) {
	if got := BlobKey(12, 34); got != "blobs/12/34" {
		t.Fatalf("BlobKey() = %q", got)
	}
	now := time.Now()
	if ShareLinkExpired(nodes.ShareLink{}, now) {
		t.Fatal("non-expiring link should not be expired")
	}
	if ShareLinkExpired(nodes.ShareLink{ExpiresAt: pgtype.Timestamptz{Time: now.Add(time.Minute), Valid: true}}, now) {
		t.Fatal("future expiry should not be expired")
	}
	if !ShareLinkExpired(nodes.ShareLink{ExpiresAt: pgtype.Timestamptz{Time: now, Valid: true}}, now) {
		t.Fatal("expiry at now should be expired")
	}
}

func TestStartUploadRejectsNegativeSize(t *testing.T) {
	_, err := (&Service{}).StartUpload(context.Background(), UploadStartInput{SizeBytes: -1})
	if StatusOf(err) != http.StatusBadRequest || err == nil || err.Error() != "invalid file size" {
		t.Fatalf("StartUpload(negative size) error = %v", err)
	}
}
