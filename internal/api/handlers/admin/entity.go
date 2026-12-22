package admin

import (
	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/gofiber/fiber/v3"
)

type Entity struct {
	svc         *adminservice.Service
	kratosAdmin *auth.KratosAdmin
}

func New(svc *adminservice.Service, kratosAdmin *auth.KratosAdmin) *Entity {
	return &Entity{svc: svc, kratosAdmin: kratosAdmin}
}

func (e *Entity) Name() string { return "admin" }

func (e *Entity) Register(r fiber.Router) {
	r.Use(auth.RequireSystemAdmin())

	r.Get("/settings", e.GetSettings)
	r.Patch("/settings", e.UpdateSettings)

	r.Get("/members", e.ListMembers)
	r.Patch("/members/:id<int>", e.UpdateMember)
	r.Post("/members/:id<int>/revoke-sessions", e.RevokeMemberSessions)

	r.Get("/invitations", e.ListInvitations)
	r.Post("/invitations", e.CreateInvitation)
	r.Post("/invitations/:id<int>/resend", e.ResendInvitation)
	r.Delete("/invitations/:id<int>", e.RevokeInvitation)

	r.Get("/audit", e.ListAudit)

	r.Get("/ai/status", e.AIStatus)
	r.Post("/ai/reindex", e.Reindex)
	r.Get("/ai/providers", e.ListProviders)
	r.Post("/ai/providers", e.CreateProvider)
	r.Patch("/ai/providers/:id<int>", e.UpdateProvider)
	r.Delete("/ai/providers/:id<int>", e.DeleteProvider)
	r.Post("/ai/providers/:id<int>/test", e.TestProvider)
	r.Get("/ai/models", e.ListModels)
}

type PublicEntity struct {
	svc *adminservice.Service
}

func NewPublic(svc *adminservice.Service) *PublicEntity {
	return &PublicEntity{svc: svc}
}

func (e *PublicEntity) Name() string { return "" }

func (e *PublicEntity) Register(r fiber.Router) {
	r.Get("/instance", e.Instance)
	r.Get("/auth/invitations/:token", e.ValidateInvitation)
}
