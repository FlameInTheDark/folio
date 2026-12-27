package admin

import (
	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/gofiber/fiber/v3"
)

// ListAudit returns the admin audit log
// @ID listAdminAudit
// @Summary      List admin activity
// @Description  Returns administrative audit events, newest first.
// @Tags         admin
// @Produce      json
// @Param        limit  query int false "Page size" minimum(1) maximum(200) default(100)
// @Param        offset query int false "Offset" minimum(0) default(0)
// @Success      200  {object}  AdminResponseAudit
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/audit [get]
func (e *Entity) ListAudit(c fiber.Ctx) error {
	page, err := e.svc.ListAudit(c.Context(), queryInt(c, "limit", 100), queryInt(c, "offset", 0))
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to list activity")
	}
	items := make([]AdminAuditEntry, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, AdminAuditEntry{
			ID: item.ID, ActorID: item.ActorID, ActorName: item.ActorName, ActorEmail: item.ActorEmail,
			Action: item.Action, TargetType: item.TargetType, TargetID: item.TargetID,
			Metadata: item.Metadata, CreatedAt: item.CreatedAt,
		})
	}
	return c.JSON(AdminResponseAudit{Items: items, Total: page.Total})
}
