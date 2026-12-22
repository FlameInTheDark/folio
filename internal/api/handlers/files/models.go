package files

import (
	"time"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
)

type StartUploadRequest struct {
	ParentID       int64  `json:"parent_id,string" swaggertype:"string" example:"7284105190000001024"`
	Name           string `json:"name" example:"report.pdf"`
	SizeBytes      int64  `json:"size_bytes" example:"1048576"`
	MimeType       string `json:"mime_type" example:"application/pdf"`
	SHA256         string `json:"sha256"`
	Overwrite      bool   `json:"overwrite"`
	IndexForSearch *bool  `json:"index_for_search" example:"true"`
}

type StartUploadResponse struct {
	UploadID  int64               `json:"upload_id,string" swaggertype:"string" example:"7284105300000005120"`
	Method    string              `json:"method" example:"PUT"`
	URL       string              `json:"url"`
	Headers   map[string][]string `json:"headers"`
	ExpiresAt time.Time           `json:"expires_at" swaggertype:"string" format:"date-time"`
}

type DownloadResponse struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at" swaggertype:"string" format:"date-time"`
}

type FileItem struct {
	ID          int64     `json:"id,string" swaggertype:"string" example:"7284105132478210048"`
	Name        string    `json:"name"`
	SizeBytes   int64     `json:"size_bytes"`
	MimeType    string    `json:"mime_type"`
	IndexStatus string    `json:"index_status" enums:"pending,processing,indexed,skipped,failed" example:"indexed"`
	ModifiedAt  time.Time `json:"modified_at" swaggertype:"string" format:"date-time"`
	HasACL      bool      `json:"has_acl"`
}

func toFileItem(n nodes.Node, indexStatus string) FileItem {
	return FileItem{
		ID:          n.ID,
		Name:        n.Name,
		SizeBytes:   *n.SizeBytes,
		MimeType:    *n.MimeType,
		IndexStatus: indexStatus,
		ModifiedAt:  n.ModifiedAt.Time,
		HasACL:      n.HasAcl,
	}
}
