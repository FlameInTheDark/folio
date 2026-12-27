package nodes

import (
	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/gofiber/fiber/v3"
)

// GetFileDescription returns user and AI descriptions for a file
// @ID getFileDescription
// @Summary      Get file description
// @Description  Returns the user-authored description and AI description metadata for a file the caller can read.
// @Tags         nodes
// @Produce      json
// @Param        id path string true "File id"
// @Success      200 {object} FileDescription
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/description [get]
func (e *Entity) GetFileDescription(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	result, err := e.drive.GetFileDescription(c.Context(), uid, id)
	if err != nil {
		return writeDriveError(c, err)
	}
	return c.JSON(descriptionView(result.Node, result.Description, result.Node.OwnerID == uid, result.Exists))
}

// UpdateUserDescription updates the owner-authored description
// @ID updateUserDescription
// @Summary      Update user description
// @Description  Sets or clears the owner's custom description for a file.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        id      path string                 true "File id"
// @Param        request body RequestDescriptionText true "Description text"
// @Success      200 {object} FileDescription
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/description/user [put]
func (e *Entity) UpdateUserDescription(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	text, message, ok := parseDescriptionText(c, false)
	if !ok {
		return api.Error(c, fiber.StatusBadRequest, message)
	}
	result, err := e.drive.UpdateUserDescription(c.Context(), uid, id, text)
	if err != nil {
		return writeDriveError(c, err)
	}
	return c.JSON(descriptionView(result.Node, result.Description, result.Node.OwnerID == uid, result.Exists))
}

// EditAIDescription edits the generated description manually
// @ID editAIDescription
// @Summary      Edit AI description
// @Description  Manually edits the AI-generated description for a file and keeps it marked as edited.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        id      path string                 true "File id"
// @Param        request body RequestDescriptionText true "Description text"
// @Success      200 {object} FileDescription
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      409 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/description/ai [put]
func (e *Entity) EditAIDescription(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	text, message, ok := parseDescriptionText(c, true)
	if !ok {
		return api.Error(c, fiber.StatusBadRequest, message)
	}
	result, err := e.drive.EditAIDescription(c.Context(), uid, id, text)
	if err != nil {
		return writeDriveError(c, err)
	}
	return c.JSON(descriptionView(result.Node, result.Description, result.Node.OwnerID == uid, result.Exists))
}

// DeleteAIDescription deletes the generated description
// @ID deleteAIDescription
// @Summary      Delete AI description
// @Description  Deletes the AI-generated description and prevents automatic regeneration until explicitly regenerated.
// @Tags         nodes
// @Produce      json
// @Param        id path string true "File id"
// @Success      200 {object} FileDescription
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/description/ai [delete]
func (e *Entity) DeleteAIDescription(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	result, err := e.drive.DeleteAIDescription(c.Context(), uid, id)
	if err != nil {
		return writeDriveError(c, err)
	}
	return c.JSON(descriptionView(result.Node, result.Description, result.Node.OwnerID == uid, result.Exists))
}

// RegenerateAIDescription queues manual generation
// @ID regenerateAIDescription
// @Summary      Generate AI description
// @Description  Queues the AI description generation for the current file version.
// @Tags         nodes
// @Produce      json
// @Param        id path string true "File id"
// @Success      202 {object} FileDescription
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      409 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/description/ai/regenerate [post]
func (e *Entity) RegenerateAIDescription(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	result, err := e.drive.RegenerateAIDescription(c.Context(), uid, id)
	if err != nil {
		return writeDriveError(c, err)
	}
	return c.Status(fiber.StatusAccepted).JSON(descriptionView(result.Node, result.Description, result.Node.OwnerID == uid, result.Exists))
}
