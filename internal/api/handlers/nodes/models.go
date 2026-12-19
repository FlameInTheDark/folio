package nodes

import (
	"time"

	"github.com/FlameInTheDark/filo/internal/database/nodes"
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

type Breadcrumb struct {
	ID   int64  `json:"id,string" swaggertype:"string" example:"7284105132478210048"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type FileItem struct {
	ID         int64     `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Name       string    `json:"name"`
	SizeBytes  int64     `json:"size_bytes"`
	MimeType   string    `json:"mime_type"`
	ModifiedAt time.Time `json:"modified_at" swaggertype:"string" format:"date-time"`
	HasACL     bool      `json:"has_acl"`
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
		ID:         r.ID,
		Name:       r.Name,
		SizeBytes:  *r.SizeBytes,
		MimeType:   *r.MimeType,
		ModifiedAt: r.ModifiedAt.Time,
		HasACL:     r.HasAcl,
	}
}

func fileFromRoot(r nodes.ListRootFilesRow) FileItem {
	return FileItem{
		ID:         r.ID,
		Name:       r.Name,
		SizeBytes:  *r.SizeBytes,
		MimeType:   *r.MimeType,
		ModifiedAt: r.ModifiedAt.Time,
		HasACL:     r.HasAcl,
	}
}
