package files

import "errors"

const (
	ErrBadRequest                    = "bad request"
	ErrIncorrectName                 = "incorrect name"
	ErrInvalidSize                   = "invalid file size"
	ErrTooLarge                      = "file is too large"
	ErrUnableToCheckWritePermissions = "unable to check write permissions"
	ErrNotFound                      = "not found"
	ErrUnableToGetParentNode         = "unable to get parent node"
	ErrNotAFolder                    = "not a folder"
	ErrMimeNotAllowed                = "mime type is not allowed"
	ErrUnableToGetPolicy             = "unable to get policy"
	ErrUnableToGetChildByName        = "unable to get child by name"
	ErrNameAlreadyExist              = "name already exist"
	ErrUnableToCreatePresignedURL    = "unable to create presigned url"
	ErrQuotaExceeded                 = "quota exceeded"
	ErrUnableToCreateFileUpload      = "unable to create file upload"
	ErrInvalidID                     = "invalid id"
	ErrUnableToGetUploadSession      = "unable to get upload session"
	ErrUnableToGetCompleteNode       = "unable to get complete node"
	ErrUploadClosed                  = "upload is closed"
	ErrUploadIsExpired               = "upload is expired"
	ErrUnableToCheckObjectHead       = "unable to check object head"
	ErrUploadIncomplete              = "upload incomplete"
	ErrUnableToCloseUploadSession    = "unable to close upload session"
	ErrSizeMismatch                  = "size mismatch"
	ErrNameTaken                     = "name taken"
	ErrUnableToGetNodeBlob           = "unable to get node blob"
	ErrUnableToGetObjectPresignedURL = "unable to get object presigned url"
	ErrAccessDenied                  = "access denied"
	ErrUnableToIndexFile             = "unable to index file"
)

var errObjectNotFound = errors.New("object not found")
