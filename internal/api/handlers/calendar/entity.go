package calendar

import (
	"strings"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
	"github.com/FlameInTheDark/folio/internal/notifications"
	"github.com/gofiber/fiber/v3"
)

type Entity struct {
	svc           *calendarservice.Service
	admin         *adminservice.Service
	notifications *notifications.Service
	baseURL       string
}

func New(svc *calendarservice.Service, admin *adminservice.Service, notifier *notifications.Service) *Entity {
	baseURL := ""
	if admin != nil {
		baseURL = strings.TrimRight(admin.PublicURL(), "/")
	}
	return &Entity{
		svc:           svc,
		admin:         admin,
		notifications: notifier,
		baseURL:       baseURL,
	}
}

func (e *Entity) Name() string {
	return ""
}

func (e *Entity) Register(r fiber.Router) {
	r.Get("/calendars", e.ListCalendars)
	r.Post("/calendars", e.CreateCalendar)
	r.Get("/calendars/share-candidates", e.ShareCandidates)
	r.Get("/calendars/:id<int>", e.GetCalendar)
	r.Patch("/calendars/:id<int>", e.UpdateCalendar)
	r.Delete("/calendars/:id<int>", e.DeleteCalendar)
	r.Get("/calendars/:id<int>/shares", e.ListShares)
	r.Post("/calendars/:id<int>/shares", e.CreateShare)
	r.Patch("/calendars/:id<int>/shares/:shareId<int>", e.UpdateShare)
	r.Delete("/calendars/:id<int>/shares/:shareId<int>", e.DeleteShare)
	r.Patch("/calendars/:id<int>/preferences", e.UpdatePreference)
	r.Get("/calendars/:id<int>/export", e.ExportCalendar)

	r.Get("/calendar/status", e.Status)
	r.Get("/calendar/events", e.ListEvents)
	r.Post("/calendar/events", e.CreateEvent)
	r.Get("/calendar/events/:id<int>", e.GetEvent)
	r.Patch("/calendar/events/:id<int>", e.UpdateEvent)
	r.Delete("/calendar/events/:id<int>", e.DeleteEvent)
	r.Post("/calendar/events/:id<int>/duplicate", e.DuplicateEvent)
	r.Get("/calendar/events/:id<int>/ics", e.ExportEvent)
	r.Post("/calendar/import", e.ImportICS)
}
