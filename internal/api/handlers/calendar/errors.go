package calendar

const (
	ErrBadRequest               = "invalid request"
	ErrCalendarDisabled         = "Calendar is disabled"
	ErrInvalidCalendarID        = "invalid calendar id"
	ErrInvalidEventID           = "invalid event id"
	ErrInvalidShareID           = "invalid share id"
	ErrNameRequired             = "name is required"
	ErrCalendarIDRequired       = "calendar_id is required"
	ErrCalendarAccessDenied     = "you do not have access to this calendar"
	ErrPreconditionFailed       = "calendar event was changed by another client; reload and try again"
	ErrCalendarRequestFailed    = "calendar request failed"
	ErrRangeRequired            = "start and end are required"
	ErrInvalidDateTime          = "invalid date/time"
	ErrInvalidRange             = "end must be after start"
	ErrRangeTooLarge            = "calendar range is too large"
	ErrCalendarFileTooLarge     = "calendar file is too large"
	ErrUnableToReadCalendarFile = "unable to read calendar file"
)
