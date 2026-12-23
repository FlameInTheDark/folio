package webdav

import (
	"strconv"
	"time"

	webdavsvc "github.com/FlameInTheDark/folio/internal/webdav"
)

type StatusResponse struct {
	Enabled         bool   `json:"enabled"`
	WebDAVEnabled   bool   `json:"webdav_enabled"`
	CalendarEnabled bool   `json:"calendar_enabled"`
	URL             string `json:"url"`
	CalDAVURL       string `json:"caldav_url"`
	Username        string `json:"username"`
}

type CredentialItem struct {
	ID         string     `json:"id" example:"7284105190000001024"`
	Label      string     `json:"label" example:"Work laptop"`
	ReadOnly   bool       `json:"read_only"`
	CreatedAt  time.Time  `json:"created_at" swaggertype:"string" format:"date-time"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty" swaggertype:"string" format:"date-time"`
}

type CredentialListResponse struct {
	Items []CredentialItem `json:"items"`
}

type CreateCredentialRequest struct {
	Label    string `json:"label" example:"Work laptop"`
	ReadOnly bool   `json:"read_only" example:"false"`
}

type CreateCredentialResponse struct {
	ID         string     `json:"id" example:"7284105190000001024"`
	Label      string     `json:"label" example:"Work laptop"`
	ReadOnly   bool       `json:"read_only"`
	CreatedAt  time.Time  `json:"created_at" swaggertype:"string" format:"date-time"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty" swaggertype:"string" format:"date-time"`
	Password   string     `json:"password" example:"folio_dav_..."`
	URL        string     `json:"url" example:"https://folio.example.com/dav/"`
	CalDAVURL  string     `json:"caldav_url" example:"https://folio.example.com/caldav/"`
	Username   string     `json:"username" example:"user@example.com"`
}

func toCredentialItem(c webdavsvc.Credential) CredentialItem {
	return CredentialItem{
		ID:         strconv.FormatInt(c.ID, 10),
		Label:      c.Label,
		ReadOnly:   c.ReadOnly,
		CreatedAt:  c.CreatedAt,
		LastUsedAt: c.LastUsedAt,
	}
}
