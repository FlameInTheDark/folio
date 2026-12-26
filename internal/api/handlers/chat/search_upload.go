package chat

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"

	chatservice "github.com/FlameInTheDark/folio/internal/chat"
	"github.com/gofiber/fiber/v3"
)

const maxReferenceFileBytes = 50 << 20

var (
	errReferenceTooLarge = errors.New("reference file is too large")
	errBadReference      = errors.New("invalid reference file")
)

func parseSearchInput(c fiber.Ctx) (chatservice.SearchInput, error) {
	contentType := strings.ToLower(c.Get(fiber.HeaderContentType))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		form, err := c.MultipartForm()
		if err != nil {
			return chatservice.SearchInput{}, err
		}
		defer func() { _ = form.RemoveAll() }()
		value := func(key string) string {
			if values := form.Value[key]; len(values) > 0 {
				return values[0]
			}
			return ""
		}
		conversationID, err := parseOptionalID(value("conversation_id"))
		if err != nil {
			return chatservice.SearchInput{}, err
		}
		folderID, fileID, err := parseRequestScope(&RequestScope{
			FolderID: value("folder_id"),
			FileID:   value("file_id"),
		})
		if err != nil {
			return chatservice.SearchInput{}, err
		}
		input := chatservice.SearchInput{
			ConversationID: conversationID,
			Question:       value("question"),
			FolderID:       folderID,
			FileID:         fileID,
		}
		files := form.File["reference"]
		if len(files) == 0 {
			files = form.File["file"]
		}
		if len(files) > 0 {
			reference, err := readReferenceFile(files[0])
			if err != nil {
				return chatservice.SearchInput{}, err
			}
			input.Reference = reference
		}
		return input, nil
	}

	legacy := new(struct {
		ConversationID string        `json:"conversation_id,omitempty"`
		Question       string        `json:"question,omitempty"`
		FolderID       string        `json:"folder_id,omitempty"`
		FileID         string        `json:"file_id,omitempty"`
		Scope          *RequestScope `json:"scope,omitempty"`
	})
	if err := c.Bind().Body(legacy); err != nil {
		return chatservice.SearchInput{}, err
	}
	conversationID, err := parseOptionalID(legacy.ConversationID)
	if err != nil {
		return chatservice.SearchInput{}, err
	}
	scope := legacy.Scope
	if scope == nil && (strings.TrimSpace(legacy.FolderID) != "" || strings.TrimSpace(legacy.FileID) != "") {
		scope = &RequestScope{FolderID: legacy.FolderID, FileID: legacy.FileID}
	}
	folderID, fileID, err := parseRequestScope(scope)
	if err != nil {
		return chatservice.SearchInput{}, err
	}
	return chatservice.SearchInput{
		ConversationID: conversationID,
		Question:       legacy.Question,
		FolderID:       folderID,
		FileID:         fileID,
	}, nil
}

func readReferenceFile(header *multipart.FileHeader) (*chatservice.ReferenceFile, error) {
	if header == nil || strings.TrimSpace(header.Filename) == "" {
		return nil, errBadReference
	}
	if header.Size > maxReferenceFileBytes {
		return nil, errReferenceTooLarge
	}
	file, err := header.Open()
	if err != nil {
		return nil, errBadReference
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxReferenceFileBytes+1))
	if err != nil || len(data) == 0 {
		return nil, errBadReference
	}
	if int64(len(data)) > maxReferenceFileBytes {
		return nil, errReferenceTooLarge
	}
	name := filepath.Base(strings.ReplaceAll(strings.TrimSpace(header.Filename), "\\", "/"))
	mimeType := strings.TrimSpace(header.Header.Get("Content-Type"))
	if mimeType == "" || strings.EqualFold(mimeType, "application/octet-stream") {
		if byExtension := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); byExtension != "" {
			mimeType = byExtension
		} else {
			mimeType = http.DetectContentType(data)
		}
	}
	return &chatservice.ReferenceFile{
		Name:     name,
		MimeType: mimeType,
		Data:     data,
	}, nil
}
