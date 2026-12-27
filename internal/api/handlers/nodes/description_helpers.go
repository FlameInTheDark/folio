package nodes

import (
	"strings"
	"unicode/utf8"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/helpers/pgconv"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/gofiber/fiber/v3"
)

const maxDescriptionRunes = 8000

func descriptionView(node nodes.Node, desc files.FileDescription, canEdit bool, exists bool) FileDescription {
	view := FileDescription{
		NodeID:      node.ID,
		CanEdit:     canEdit,
		AIStatus:    "none",
		AIEdited:    desc.AiEdited,
		AIDismissed: desc.AiDismissed,
	}
	if !exists {
		return view
	}
	view.UserDescription = desc.UserDescription
	view.UserDescriptionUpdatedAt = pgconv.TimePtr(desc.UserDescriptionUpdatedAt)
	if desc.AiVersionID != nil && node.CurrentVersionID != nil && *desc.AiVersionID == *node.CurrentVersionID {
		view.AIDescription = desc.AiDescription
		view.AIStatus = desc.AiStatus
		if view.AIStatus == "" {
			view.AIStatus = "none"
		}
		view.AIError = desc.AiError
		view.AIModel = desc.AiModel
		view.AIGeneratedAt = pgconv.TimePtr(desc.AiGeneratedAt)
	}
	return view
}

func parseDescriptionText(c fiber.Ctx, required bool) (string, string, bool) {
	param := new(RequestDescriptionText)
	if err := c.Bind().Body(param); err != nil {
		return "", ErrBadRequest, false
	}
	text := strings.TrimSpace(param.Text)
	if required && text == "" {
		return "", ErrDescriptionRequired, false
	}
	if utf8.RuneCountInString(text) > maxDescriptionRunes {
		return "", ErrDescriptionTooLong, false
	}
	return text, "", true
}
