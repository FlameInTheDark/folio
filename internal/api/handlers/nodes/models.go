package nodes

import (
	"time"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/jackc/pgx/v5/pgtype"
)

type NodeInfo struct {
	ID   int64  `json:"id,string" swaggertype:"string" example:"7284105132478210048"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type CreateFolderRequest struct {
	ParentID int64   `json:"parent_id,string" swaggertype:"string" example:"7284105132478210048"`
	Name     string  `json:"name" example:"Design"`
	Icon     *string `json:"icon"`
	Color    *string `json:"color"`
}

type RequestNodeIDs struct {
	IDs []string `json:"ids" example:"7284105132478210048"`
}

type RecentFileItem struct {
	ID          int64      `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Name        string     `json:"name"`
	SizeBytes   int64      `json:"size_bytes"`
	MimeType    string     `json:"mime_type"`
	IndexStatus string     `json:"index_status" enums:"pending,processing,indexed,skipped,failed" example:"indexed"`
	ModifiedAt  time.Time  `json:"modified_at" swaggertype:"string" format:"date-time"`
	IndexedAt   *time.Time `json:"indexed_at,omitempty" swaggertype:"string" format:"date-time"`
	HasACL      bool       `json:"has_acl"`
	OpenedAt    time.Time  `json:"opened_at" swaggertype:"string" format:"date-time"`
}

type Breadcrumb struct {
	ID   int64  `json:"id,string" swaggertype:"string" example:"7284105132478210048"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type FileItem struct {
	ID          int64      `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Name        string     `json:"name"`
	SizeBytes   int64      `json:"size_bytes"`
	MimeType    string     `json:"mime_type"`
	IndexStatus string     `json:"index_status" enums:"pending,processing,indexed,skipped,failed" example:"indexed"`
	ModifiedAt  time.Time  `json:"modified_at" swaggertype:"string" format:"date-time"`
	IndexedAt   *time.Time `json:"indexed_at,omitempty" swaggertype:"string" format:"date-time"`
	HasACL      bool       `json:"has_acl"`
}

type FolderItem struct {
	ID         int64     `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Name       string    `json:"name"`
	HasACL     bool      `json:"has_acl"`
	Icon       *string   `json:"icon"`
	Color      *string   `json:"color"`
	ModifiedAt time.Time `json:"modified_at" swaggertype:"string" format:"date-time"`
}

type ResponseListing struct {
	Folders    []FolderItem `json:"folders"`
	Files      []FileItem   `json:"files"`
	NextCursor string       `json:"next_cursor,omitempty"`
}

type TrashItem struct {
	ID         int64     `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Kind       string    `json:"kind" enums:"file,folder"`
	Name       string    `json:"name"`
	SizeBytes  int64     `json:"size_bytes"`
	MimeType   string    `json:"mime_type"`
	ModifiedAt time.Time `json:"modified_at" swaggertype:"string" format:"date-time"`
	HasACL     bool      `json:"has_acl"`
	Icon       *string   `json:"icon"`
	Color      *string   `json:"color"`
	DeletedAt  time.Time `json:"deleted_at" swaggertype:"string" format:"date-time"`
	PurgeAfter time.Time `json:"purge_after" swaggertype:"string" format:"date-time"`
}

type ResponseTrashListing struct {
	Items      []TrashItem `json:"items"`
	NextCursor string      `json:"next_cursor,omitempty"`
}

type NodeOwner struct {
	ID    int64  `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type NodeDetails struct {
	ID          int64      `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Kind        string     `json:"kind" enums:"root,folder,file"`
	Name        string     `json:"name"`
	SizeBytes   int64      `json:"size_bytes"`
	MimeType    string     `json:"mime_type"`
	IndexStatus string     `json:"index_status,omitempty" enums:"pending,processing,indexed,skipped,failed"`
	ModifiedAt  time.Time  `json:"modified_at" swaggertype:"string" format:"date-time"`
	IndexedAt   *time.Time `json:"indexed_at,omitempty" swaggertype:"string" format:"date-time"`
	HasACL      bool       `json:"has_acl"`
	Icon        *string    `json:"icon,omitempty"`
	Color       *string    `json:"color,omitempty"`
	ParentID    string     `json:"parent_id,omitempty"`
	OwnerID     int64      `json:"owner_id,string" swaggertype:"string" example:"7284105190000001024"`
	OwnerName   string     `json:"owner_name"`
	OwnerEmail  string     `json:"owner_email"`
	Role        string     `json:"role" enums:"owner,viewer,editor"`
}

type ResponseSharedNodes struct {
	Items []NodeDetails `json:"items"`
}

type NodeShare struct {
	ID     int64  `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	NodeID int64  `json:"node_id,string" swaggertype:"string" example:"7284105190000001024"`
	UserID int64  `json:"user_id,string" swaggertype:"string" example:"7284105190000001024"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Role   string `json:"role" enums:"viewer,editor"`
}

type ResponseNodeShares struct {
	NodeID int64       `json:"node_id,string" swaggertype:"string" example:"7284105190000001024"`
	Owner  NodeOwner   `json:"owner"`
	Shares []NodeShare `json:"shares"`
}

type RequestNodeShare struct {
	Email string `json:"email" example:"colleague@example.com"`
	Role  string `json:"role" enums:"viewer,editor" example:"viewer"`
}

type RequestShareLink struct {
	Mode       string `json:"mode" enums:"everyone,permitted" example:"permitted"`
	TTLSeconds int64  `json:"ttl_seconds" example:"86400"`
}

type ShareLink struct {
	ID        int64      `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	NodeID    int64      `json:"node_id,string" swaggertype:"string" example:"7284105190000001024"`
	Mode      string     `json:"mode" enums:"everyone,permitted"`
	Role      string     `json:"role" enums:"viewer"`
	Status    string     `json:"status" enums:"active,expired"`
	ExpiresAt *time.Time `json:"expires_at,omitempty" swaggertype:"string" format:"date-time"`
	CreatedAt time.Time  `json:"created_at" swaggertype:"string" format:"date-time"`
	URL       string     `json:"url,omitempty"`
}

type ResponseShareLinks struct {
	Items []ShareLink `json:"items"`
}

type PublicShareNode struct {
	ID         int64     `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Kind       string    `json:"kind" enums:"root,folder,file"`
	Name       string    `json:"name"`
	SizeBytes  int64     `json:"size_bytes"`
	MimeType   string    `json:"mime_type"`
	ModifiedAt time.Time `json:"modified_at" swaggertype:"string" format:"date-time"`
	Icon       *string   `json:"icon,omitempty"`
	Color      *string   `json:"color,omitempty"`
}

type PublicShare struct {
	ID        int64           `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Mode      string          `json:"mode" enums:"everyone,permitted"`
	ExpiresAt *time.Time      `json:"expires_at,omitempty" swaggertype:"string" format:"date-time"`
	OwnerName string          `json:"owner_name"`
	Root      PublicShareNode `json:"root"`
}

type ShareLinkDownloadResponse struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at" swaggertype:"string" format:"date-time"`
}

func folderFromNode(n nodes.Node) FolderItem {
	return FolderItem{
		ID:         n.ID,
		Name:       n.Name,
		HasACL:     n.HasAcl,
		Icon:       n.Icon,
		Color:      n.Color,
		ModifiedAt: n.ModifiedAt.Time,
	}
}

func folderFromFavorite(r nodes.ListFavoriteFoldersRow) FolderItem {
	return FolderItem{
		ID:         r.ID,
		Name:       r.Name,
		HasACL:     r.HasAcl,
		Icon:       r.Icon,
		Color:      r.Color,
		ModifiedAt: r.ModifiedAt.Time,
	}
}

func timestampPtr(v pgtype.Timestamptz) *time.Time {
	if !v.Valid {
		return nil
	}
	value := v.Time
	return &value
}

func recentFileFromRow(r nodes.ListRecentFilesRow) RecentFileItem {
	return RecentFileItem{
		ID:          r.ID,
		Name:        r.Name,
		SizeBytes:   valueOrZero(r.SizeBytes),
		MimeType:    valueOrEmpty(r.MimeType),
		IndexStatus: r.IndexStatus,
		ModifiedAt:  r.ModifiedAt.Time,
		IndexedAt:   timestampPtr(r.IndexedAt),
		HasACL:      r.HasAcl,
		OpenedAt:    r.OpenedAt.Time,
	}
}

func fileFromReadableNode(r nodes.GetReadableNodesByIDsRow) FileItem {
	return FileItem{
		ID:          r.ID,
		Name:        r.Name,
		SizeBytes:   valueOrZero(r.SizeBytes),
		MimeType:    valueOrEmpty(r.MimeType),
		IndexStatus: r.IndexStatus,
		ModifiedAt:  r.ModifiedAt.Time,
		IndexedAt:   timestampPtr(r.IndexedAt),
		HasACL:      r.HasAcl,
	}
}

func folderFromReadableNode(r nodes.GetReadableNodesByIDsRow) FolderItem {
	return FolderItem{
		ID:         r.ID,
		Name:       r.Name,
		HasACL:     r.HasAcl,
		Icon:       r.Icon,
		Color:      r.Color,
		ModifiedAt: r.ModifiedAt.Time,
	}
}

func fileFromStarredNode(r nodes.ListStarredNodesRow) FileItem {
	return FileItem{
		ID:          r.ID,
		Name:        r.Name,
		SizeBytes:   valueOrZero(r.SizeBytes),
		MimeType:    valueOrEmpty(r.MimeType),
		IndexStatus: r.IndexStatus,
		ModifiedAt:  r.ModifiedAt.Time,
		IndexedAt:   timestampPtr(r.IndexedAt),
		HasACL:      r.HasAcl,
	}
}

func folderFromStarredNode(r nodes.ListStarredNodesRow) FolderItem {
	return FolderItem{
		ID:         r.ID,
		Name:       r.Name,
		HasACL:     r.HasAcl,
		Icon:       r.Icon,
		Color:      r.Color,
		ModifiedAt: r.ModifiedAt.Time,
	}
}

func valueOrZero(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func valueOrEmpty(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func folderFromChild(r nodes.ListChildFoldersRow) FolderItem {
	return FolderItem{
		ID:         r.ID,
		Name:       r.Name,
		HasACL:     r.HasAcl,
		Icon:       r.Icon,
		Color:      r.Color,
		ModifiedAt: r.ModifiedAt.Time,
	}
}

func folderFromRoot(r nodes.ListRootFoldersRow) FolderItem {
	return FolderItem{
		ID:         r.ID,
		Name:       r.Name,
		HasACL:     r.HasAcl,
		Icon:       r.Icon,
		Color:      r.Color,
		ModifiedAt: r.ModifiedAt.Time,
	}
}

func fileFromChild(r nodes.ListChildFilesRow) FileItem {
	return FileItem{
		ID:          r.ID,
		Name:        r.Name,
		SizeBytes:   *r.SizeBytes,
		MimeType:    *r.MimeType,
		IndexStatus: r.IndexStatus,
		ModifiedAt:  r.ModifiedAt.Time,
		IndexedAt:   timestampPtr(r.IndexedAt),
		HasACL:      r.HasAcl,
	}
}

func fileFromRoot(r nodes.ListRootFilesRow) FileItem {
	return FileItem{
		ID:          r.ID,
		Name:        r.Name,
		SizeBytes:   *r.SizeBytes,
		MimeType:    *r.MimeType,
		IndexStatus: r.IndexStatus,
		ModifiedAt:  r.ModifiedAt.Time,
		IndexedAt:   timestampPtr(r.IndexedAt),
		HasACL:      r.HasAcl,
	}
}

type RequestDescriptionText struct {
	Text string `json:"text"`
}

type FileDescription struct {
	NodeID                   int64      `json:"node_id,string" swaggertype:"string"`
	UserDescription          string     `json:"user_description"`
	UserDescriptionUpdatedAt *time.Time `json:"user_description_updated_at,omitempty" swaggertype:"string" format:"date-time"`
	AIDescription            string     `json:"ai_description"`
	AIStatus                 string     `json:"ai_status" enums:"none,pending,processing,ready,failed,skipped"`
	AIError                  string     `json:"ai_error,omitempty"`
	AIModel                  string     `json:"ai_model,omitempty"`
	AIGeneratedAt            *time.Time `json:"ai_generated_at,omitempty" swaggertype:"string" format:"date-time"`
	AIEdited                 bool       `json:"ai_edited"`
	AIDismissed              bool       `json:"ai_dismissed"`
	CanEdit                  bool       `json:"can_edit"`
}

type IngestionPolicy struct {
	NodeID                        int64  `json:"node_id,string" swaggertype:"string"`
	Mode                          string `json:"mode" enums:"inherit,auto,manual,off"`
	GenerateDescriptions          *bool  `json:"generate_descriptions,omitempty"`
	ReingestOnUpdate              *bool  `json:"reingest_on_update,omitempty"`
	EffectiveMode                 string `json:"effective_mode" enums:"auto,manual,off"`
	EffectiveGenerateDescriptions *bool  `json:"effective_generate_descriptions,omitempty"`
	EffectiveReingestOnUpdate     *bool  `json:"effective_reingest_on_update,omitempty"`
	CanEdit                       bool   `json:"can_edit"`
}

type RequestUpdateIngestionPolicy struct {
	Mode                 string `json:"mode" enums:"inherit,auto,manual,off"`
	GenerateDescriptions *bool  `json:"generate_descriptions"`
	ReingestOnUpdate     *bool  `json:"reingest_on_update"`
	ApplyToExisting      bool   `json:"apply_to_existing"`
}
