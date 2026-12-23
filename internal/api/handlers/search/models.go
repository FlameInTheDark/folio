package search

import "time"

type SearchFileItem struct {
	ID          int64     `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Name        string    `json:"name"`
	FileType    string    `json:"file_type" example:"pdf"`
	Extension   string    `json:"extension" example:"pdf"`
	MimeType    string    `json:"mime_type" example:"application/pdf"`
	SizeBytes   int64     `json:"size_bytes"`
	IndexStatus string    `json:"index_status" enums:"pending,processing,indexed,skipped,failed" example:"indexed"`
	UploadedAt  time.Time `json:"uploaded_at" swaggertype:"string" format:"date-time"`
	Description string    `json:"description,omitempty"`
	Score       float64   `json:"score,omitempty"`
}

type ResponseSearchFiles struct {
	Items  []SearchFileItem `json:"items"`
	Total  int64            `json:"total"`
	TookMS int64            `json:"took_ms"`
}
