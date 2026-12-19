package nodes

const (
	ErrBadRequest                    = "bad request"
	ErrInvalidName                   = "invalid name"
	ErrNotAFolder                    = "not a folder"
	ErrNameAlreadyExists             = "name already exists"
	ErrNotFound                      = "not found"
	ErrWriteNotAllowed               = "write not allowed"
	ErrUnableToCheckWritePermissions = "unable to check write permissions"
	ErrUnableToGetParentNode         = "unable to get parent node"
	ErrUnableToGetChildByName        = "unable to get child by name"
	ErrUnableToCreateFolder          = "unable to create folder"
	ErrUnableToGetRootNode           = "unable to get root node"
	ErrUnableToGetRootNodeFolders    = "unable to get root node folders"
	ErrUnableToGetRootNodeFiles      = "unable to get root node files"
	ErrUnableToGetNodeFolders        = "unable to get node folders"
	ErrUnableToGetNodeFiles          = "unable to get node files"
	ErrUnableToGetNode               = "unable to get node"
	ErrUnableToListAncestors         = "unable to list ancestors"
	ErrUnableToGetShareRoot          = "unable to get share root"

	ErrInvalidCursor  = "invalid cursor"
	ErrInvalidNodeID  = "invalid node ID"
	ErrReadNotAllowed = "read not allowed"
)
