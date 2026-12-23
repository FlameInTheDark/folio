package files

import (
	"time"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
)

type StartUploadRequest struct {
	ParentID            int64  `json:"parent_id,string" swaggertype:"string" example:"7284105190000001024"`
	Name                string `json:"name" example:"report.pdf"`
	SizeBytes           int64  `json:"size_bytes" example:"1048576"`
	MimeType            string `json:"mime_type" example:"application/pdf"`
	SHA256              string `json:"sha256"`
	Overwrite           bool   `json:"overwrite"`
	IndexForSearch      *bool  `json:"index_for_search" example:"true"`
	GenerateDescription *bool  `json:"generate_description" example:"false"`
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

type CreateFileRequest struct {
	ParentID int64  `json:"parent_id,string" swaggertype:"string" example:"7284105132478210048"`
	Name     string `json:"name" example:"notes.md"`
	Format   string `json:"format" enums:"text,docx,xlsx,pptx,odt,ods,odp" example:"text"`
}

type FileItem struct {
	ID          int64      `json:"id,string" swaggertype:"string" example:"7284105132478210048"`
	Name        string     `json:"name"`
	SizeBytes   int64      `json:"size_bytes"`
	MimeType    string     `json:"mime_type"`
	IndexStatus string     `json:"index_status" enums:"pending,processing,indexed,skipped,failed" example:"indexed"`
	ModifiedAt  time.Time  `json:"modified_at" swaggertype:"string" format:"date-time"`
	IndexedAt   *time.Time `json:"indexed_at,omitempty" swaggertype:"string" format:"date-time"`
	HasACL      bool       `json:"has_acl"`
}

func toFileItem(n nodes.Node, indexStatus string) FileItem {
	var indexedAt *time.Time
	if n.IndexedAt.Valid {
		value := n.IndexedAt.Time
		indexedAt = &value
	}
	return FileItem{
		ID:          n.ID,
		Name:        n.Name,
		SizeBytes:   *n.SizeBytes,
		MimeType:    *n.MimeType,
		IndexStatus: indexStatus,
		ModifiedAt:  n.ModifiedAt.Time,
		IndexedAt:   indexedAt,
		HasACL:      n.HasAcl,
	}
}

type RequestOpenWopi struct {
	Mode string `json:"mode" enums:"view,edit"`
}

type WopiOpenResponse struct {
	URL            string `json:"url"`
	AccessToken    string `json:"access_token"`
	AccessTokenTTL int64  `json:"access_token_ttl"`
	EditorOrigin   string `json:"editor_origin"`
	Mode           string `json:"mode" enums:"view,edit"`
	NodeID         int64  `json:"node_id,string" swaggertype:"string"`
}

type EditorCapabilities struct {
	Enabled      bool     `json:"enabled"`
	Extensions   []string `json:"extensions"`
	EditorOrigin string   `json:"editor_origin,omitempty"`
}

type TextFileResponse struct {
	Name        string     `json:"name,omitempty"`
	Content     string     `json:"content"`
	Version     string     `json:"version"`
	IndexStatus string     `json:"index_status,omitempty" enums:"pending,processing,indexed,skipped,failed"`
	ModifiedAt  *time.Time `json:"modified_at,omitempty" swaggertype:"string" format:"date-time"`
	IndexedAt   *time.Time `json:"indexed_at,omitempty" swaggertype:"string" format:"date-time"`
}

type RequestSaveTextFile struct {
	Content string `json:"content"`
	Version string `json:"version"`
}
