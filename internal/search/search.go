package search

import (
	"context"
	"time"
)

const EventFileIndex = "file_index"

type Document struct {
	FileID      int64     `json:"file_id"`
	OwnerID     int64     `json:"owner_id"`
	Path        string    `json:"path"`
	Name        string    `json:"name"`
	FileType    string    `json:"file_type"`
	Extension   string    `json:"extension"`
	MimeType    string    `json:"mime_type"`
	SizeBytes   int64     `json:"size_bytes"`
	UploadedAt  time.Time `json:"uploaded_at"`
	Description string    `json:"description,omitempty"`
	Content     string    `json:"content,omitempty"`
}

type FileFilter struct {
	OwnerID        int64
	PathPrefix     string
	FileType       string
	Extension      string
	MimeType       string
	MinSize        *int64
	MaxSize        *int64
	UploadedAfter  *time.Time
	UploadedBefore *time.Time
}

type SortField string

const (
	SortRelevance  SortField = "relevance"
	SortName       SortField = "name"
	SortSize       SortField = "size"
	SortUploadedAt SortField = "uploaded_at"
	SortFileType   SortField = "file_type"
	SortExtension  SortField = "extension"
)

type SortOrder string

const (
	SortAsc  SortOrder = "asc"
	SortDesc SortOrder = "desc"
)

type Query struct {
	Text   string
	Filter FileFilter
	Sort   SortField
	Order  SortOrder
	Limit  int
	Offset int
}

type Hit struct {
	Document Document
	Score    float64
}

type Result struct {
	Hits   []Hit
	Total  int64
	TookMS int64
}

type Engine interface {
	EnsureIndex(ctx context.Context) error
	Index(ctx context.Context, doc Document) error
	Delete(ctx context.Context, fileID int64) error
	Search(ctx context.Context, query Query) (Result, error)
	Close() error
}
