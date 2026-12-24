package chat

const (
	ErrBadRequest              = "bad request"
	ErrConversationNotFound    = "conversation not found"
	ErrConversationBusy        = "a response is already being generated"
	ErrChatUnavailable         = "AI chat is unavailable"
	ErrScopeNotAllowed         = "scope is not accessible"
	ErrUnableToSearch          = "unable to search files"
	ErrAISearchUnavailable     = "AI search is unavailable"
	ErrUnableToRename          = "unable to rename conversation"
	ErrUnableToDelete          = "unable to delete conversation"
	ErrUnableToList            = "unable to list conversations"
	ErrUnableToGetConversation = "unable to get conversation"
	ErrUnableToSave            = "unable to save conversation"
	ErrConfirmationNotFound    = "confirmation not found or expired"
	ErrReferenceTooLarge       = "reference file is too large"
	ErrReferenceUnsupported    = "this file type is not supported for reference search"
	ErrReferenceEmpty          = "this file has no content that can be searched"
	ErrReferenceInvalid        = "could not read the reference file"
	ErrReferenceEmbedding      = "could not generate an embedding for the reference file"
	ErrInternal                = "internal server error"
)
