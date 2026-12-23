package webdav

const (
	ErrBadRequest               = "invalid request"
	ErrDisabled                 = "WebDAV and calendar access are disabled"
	ErrInvalidID                = "invalid id"
	ErrUnableToLoadUser         = "unable to load user"
	ErrUnableToListCredentials  = "unable to list WebDAV passwords"
	ErrInvalidLabel             = "enter a label between 1 and 80 characters"
	ErrUnableToCreateCredential = "unable to create WebDAV password"
	ErrUnableToRevokeCredential = "unable to revoke WebDAV password"
	ErrCredentialNotFound       = "WebDAV password not found"
)
