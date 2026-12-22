package users

const (
	ErrIncorrectUserID             = "Incorrect user ID"
	ErrUserNotFound                = "User not found"
	ErrUnableToGetUser             = "Unable to get user"
	ErrUnableToUpdateUser          = "Unable to update user"
	ErrUnableToRemoveAvatar        = "Unable to remove avatar"
	ErrBadRequest                  = "Bad request"
	ErrAvatarIsRequired            = "Avatar is required"
	ErrAvatarIsTooLarge            = "Avatar file is too large"
	ErrIncorrectAvatarFormat       = "Avatar must be a WebP image"
	ErrAvatarDimensionsAreTooLarge = "Avatar dimensions are too large"
	ErrInvalidAvatarImage          = "Invalid avatar image"
	ErrUnableToSetAvatar           = "Unable to set avatar"
	ErrUnableToGetUserSettings     = "Unable to get user settings"
	ErrUnableToParseUserSettings   = "Unable to parse user settings"
	ErrUnableToUpdateUserSettings  = "Unable to update user settings"
)
