package caldav

import (
	"encoding/xml"
	"sync"
	"time"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
	webdavsvc "github.com/FlameInTheDark/folio/internal/webdav"
)

type Handler struct {
	svc     *calendarservice.Service
	admin   *adminservice.Service
	creds   *webdavsvc.CredentialStore
	limiter *authLimiter
}

func NewHandler(svc *calendarservice.Service, admin *adminservice.Service, creds *webdavsvc.CredentialStore) *Handler {
	return &Handler{svc: svc, admin: admin, creds: creds, limiter: newAuthLimiter()}
}

type authLimiter struct {
	mu      sync.Mutex
	entries map[string]limiterEntry
}

type limiterEntry struct {
	failures int
	reset    time.Time
}

type targetKind int

const (
	targetRoot targetKind = iota
	targetPrincipal
	targetHome
	targetCalendar
	targetObject
)

type davTarget struct {
	kind         targetKind
	userID       int64
	calendar     calendarservice.Calendar
	resourceName string
	href         string
	collection   string
}

type calContext struct {
	userID   int64
	userName string
	email    string
	readOnly bool
}

// --- XML tree helper for request bodies -----------------------------------

type xmlNode struct {
	Name     xml.Name
	Attrs    []xml.Attr
	Text     string
	Children []*xmlNode
}
