package chat

import (
	"errors"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/gofiber/fiber/v3"
)

func conversationIDParam(c fiber.Ctx) (int64, error) {
	id, err := api.PathID(c, "id")
	if err != nil {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

func parseOptionalID(raw string) (*int64, error) {
	return api.OptionalInt64(raw)
}

func parseRequestScope(scope *RequestScope) (*int64, *int64, error) {
	if scope == nil {
		return nil, nil, nil
	}
	folderID, err := parseOptionalID(scope.FolderID)
	if err != nil {
		return nil, nil, err
	}
	fileID, err := parseOptionalID(scope.FileID)
	if err != nil {
		return nil, nil, err
	}
	if folderID != nil && fileID != nil {
		return nil, nil, errors.New("scope can only contain folder_id or file_id")
	}
	return folderID, fileID, nil
}
