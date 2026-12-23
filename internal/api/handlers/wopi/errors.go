package wopi

import "errors"

const (
	ErrInvalidFileID            = "invalid file id"
	ErrEditorDisabled           = "office editor is disabled"
	ErrInvalidAccessToken       = "invalid access token"
	ErrFileNotFound             = "file not found"
	ErrUnableToLoadFile         = "unable to load file"
	ErrUnableToLoadUser         = "unable to load user"
	ErrUserDisabled             = "user is disabled"
	ErrUnableToCheckPermissions = "unable to check permissions"
	ErrReadNotAllowed           = "read not allowed"
	ErrReadOnlyToken            = "read-only access token"
	ErrWriteNotAllowed          = "write not allowed"
	ErrUnableToLoadFileContents = "unable to load file contents"
	ErrUnsupportedOperation     = "unsupported WOPI operation"
	ErrUnableToCheckLock        = "unable to check lock"
	ErrLockMismatch             = "lock mismatch"
	ErrFileMustBeLocked         = "file must be locked before saving"
	ErrFileTooLarge             = "file is too large"
	ErrUnableToStoreFile        = "unable to store file"
	ErrStorageQuotaExceeded     = "storage quota exceeded"
	ErrUnableToSaveFile         = "unable to save file"
	ErrLockIDRequired           = "lock id is required"
	ErrUnsupportedLockOperation = "unsupported lock operation"
)

var (
	errTimestampConflict = errors.New("file was modified outside the editor")
	errQuotaExceeded     = errors.New(ErrStorageQuotaExceeded)
)

type lockConflictError struct {
	current string
}

func (e lockConflictError) Error() string {
	return "lock conflict"
}
