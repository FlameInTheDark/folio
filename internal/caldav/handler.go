package caldav

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
	webdavsvc "github.com/FlameInTheDark/folio/internal/webdav"
)

const (
	nsDAV    = "DAV:"
	nsCalDAV = "urn:ietf:params:xml:ns:caldav"
	nsApple  = "http://apple.com/ns/ical/"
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

func newAuthLimiter() *authLimiter {
	return &authLimiter{entries: map[string]limiterEntry{}}
}

func (l *authLimiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.entries[key]
	if !ok {
		return false
	}
	if time.Now().After(entry.reset) {
		delete(l.entries, key)
		return false
	}
	return entry.failures >= 10
}

func (l *authLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := l.entries[key]
	if entry.reset.IsZero() || time.Now().After(entry.reset) {
		entry = limiterEntry{reset: time.Now().Add(5 * time.Minute)}
	}
	entry.failures++
	l.entries[key] = entry
}

func (l *authLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.entries, key)
	l.mu.Unlock()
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

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="Folio CalDAV", charset="UTF-8"`)
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

func safeSegment(value string) bool {
	return value != "" && value != "." && value != ".." && !strings.ContainsAny(value, `/\`)
}

func escapeSegment(value string) string {
	return url.PathEscape(value)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/.well-known/caldav" || r.URL.Path == "/.well-known/caldav/" {
		http.Redirect(w, r, "/caldav/", http.StatusMovedPermanently)
		return
	}
	if r.URL.Path != "/caldav" && !strings.HasPrefix(r.URL.Path, "/caldav/") {
		http.NotFound(w, r)
		return
	}
	if h.admin == nil {
		http.Error(w, "Calendar is disabled", http.StatusNotFound)
		return
	}
	settings, err := h.admin.GetSettings(r.Context())
	if err != nil || !settings.Calendar.Enabled {
		http.Error(w, "Calendar is disabled", http.StatusNotFound)
		return
	}
	email, password, ok := r.BasicAuth()
	if !ok {
		unauthorized(w)
		return
	}
	limitKey := r.RemoteAddr + "|" + strings.ToLower(strings.TrimSpace(email))
	if h.limiter.blocked(limitKey) {
		w.Header().Set("Retry-After", "300")
		http.Error(w, "too many attempts", http.StatusTooManyRequests)
		return
	}
	principal, err := h.creds.Authenticate(r.Context(), email, password)
	if err != nil {
		h.limiter.fail(limitKey)
		unauthorized(w)
		return
	}
	h.limiter.reset(limitKey)
	if principal.ReadOnly && !isSafeMethod(r.Method) {
		http.Error(w, "read-only DAV credential", http.StatusForbidden)
		return
	}
	w.Header().Set("MS-Author-Via", "DAV")
	if r.Method == http.MethodOptions {
		h.handleOptions(w, r)
		return
	}
	// Ensure a default calendar exists for every authenticated calendar user.
	_, _ = h.svc.EnsureDefaultCalendar(r.Context(), principal.UserID)
	state := &calContext{userID: principal.UserID, userName: principal.Name, email: principal.Email, readOnly: principal.ReadOnly}
	h.dispatch(w, r, state)
}

func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, "PROPFIND", "REPORT":
		return true
	default:
		return false
	}
}

type calContext struct {
	userID   int64
	userName string
	email    string
	readOnly bool
}

func (h *Handler) handleOptions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("DAV", "1, 2, 3, calendar-access, sync-collection")
	w.Header().Set("Allow", "OPTIONS, PROPFIND, PROPPATCH, MKCOL, MKCALENDAR, GET, HEAD, PUT, DELETE, REPORT")
	w.Header().Set("Accept-Ranges", "bytes")
	w.WriteHeader(http.StatusNoContent)
}

func trimSlashes(value string) []string {
	trimmed := strings.Trim(value, "/")
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return []string{"__invalid__"}
		}
	}
	return parts
}

func (h *Handler) resolveTarget(r *http.Request, state *calContext) (*davTarget, error) {
	parts := trimSlashes(r.URL.Path)
	if len(parts) == 0 || parts[0] != "caldav" {
		return &davTarget{kind: targetRoot, href: "/caldav/"}, nil
	}
	if len(parts) == 1 {
		return &davTarget{kind: targetRoot, href: "/caldav/"}, nil
	}
	if parts[1] == "__invalid__" {
		return nil, calendarservice.ErrInvalidInput
	}
	if parts[1] == "principals" {
		if len(parts) < 3 {
			return nil, calendarservice.ErrNotFound
		}
		id, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil || id != state.userID {
			return nil, calendarservice.ErrForbidden
		}
		href := "/caldav/principals/" + strconv.FormatInt(id, 10) + "/"
		return &davTarget{kind: targetPrincipal, userID: id, href: href}, nil
	}
	userID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || userID != state.userID {
		return nil, calendarservice.ErrForbidden
	}
	if len(parts) == 2 {
		return &davTarget{kind: targetHome, userID: userID, href: "/caldav/" + strconv.FormatInt(userID, 10) + "/"}, nil
	}
	collection := parts[2]
	if !safeSegment(collection) || collection == "__invalid__" {
		return nil, calendarservice.ErrInvalidInput
	}
	var cal calendarservice.Calendar
	if strings.HasPrefix(collection, "shared-") {
		id, err := strconv.ParseInt(strings.TrimPrefix(collection, "shared-"), 10, 64)
		if err != nil {
			return nil, calendarservice.ErrNotFound
		}
		cal, err = h.svc.SharedCalendarForUser(r.Context(), state.userID, id)
		if err != nil {
			return nil, err
		}
	} else {
		// A collection can be an owned calendar or a shared calendar mounted in
		// this home. Prefer owned calendars, then fall back to a shared id.
		cal, err = h.svc.GetCalendarByOwnerURI(r.Context(), state.userID, collection)
		if errors.Is(err, calendarservice.ErrNotFound) {
			return nil, calendarservice.ErrNotFound
		}
		if err != nil {
			return nil, err
		}
	}
	href := "/caldav/" + strconv.FormatInt(userID, 10) + "/" + escapeSegment(collection) + "/"
	if len(parts) == 3 {
		return &davTarget{kind: targetCalendar, userID: userID, calendar: cal, collection: collection, href: href}, nil
	}
	if len(parts) == 4 {
		resourceName, err := url.PathUnescape(parts[3])
		if err != nil || !safeSegment(resourceName) {
			return nil, calendarservice.ErrInvalidInput
		}
		return &davTarget{kind: targetObject, userID: userID, calendar: cal, collection: collection, resourceName: resourceName, href: href + escapeSegment(resourceName)}, nil
	}
	return nil, calendarservice.ErrNotFound
}

func (h *Handler) calendarPathForHome(cal calendarservice.Calendar, homeUserID int64) string {
	collection := cal.URIName
	if !cal.IsOwner {
		collection = "shared-" + strconv.FormatInt(cal.ID, 10)
	}
	return "/caldav/" + strconv.FormatInt(homeUserID, 10) + "/" + escapeSegment(collection) + "/"
}

func (h *Handler) dispatch(w http.ResponseWriter, r *http.Request, state *calContext) {
	// MKCALENDAR/MKCOL needs to resolve the parent home even when the target
	// calendar does not exist yet.
	if r.Method == "MKCALENDAR" || r.Method == "MKCOL" {
		h.handleMkCalendar(w, r, state)
		return
	}
	target, err := h.resolveTarget(r, state)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	switch target.kind {
	case targetRoot:
		if r.Method != "PROPFIND" {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.handlePropfindRoot(w, r, state)
	case targetPrincipal:
		if r.Method != "PROPFIND" {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.handlePropfindPrincipal(w, r, state, target)
	case targetHome:
		switch r.Method {
		case "PROPFIND":
			h.handlePropfindHome(w, r, state, target)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	case targetCalendar:
		h.dispatchCalendar(w, r, state, target)
	case targetObject:
		h.dispatchObject(w, r, state, target)
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, calendarservice.ErrForbidden):
		http.Error(w, "forbidden", http.StatusForbidden)
	case errors.Is(err, calendarservice.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
	case errors.Is(err, calendarservice.ErrInvalidInput):
		http.Error(w, "bad request", http.StatusBadRequest)
	case errors.Is(err, calendarservice.ErrPreconditionFailed):
		http.Error(w, "precondition failed", http.StatusPreconditionFailed)
	case errors.Is(err, calendarservice.ErrConflict), errors.Is(err, calendarservice.ErrUIDConflict):
		http.Error(w, "conflict", http.StatusConflict)
	default:
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func (h *Handler) dispatchCalendar(w http.ResponseWriter, r *http.Request, state *calContext, target *davTarget) {
	switch r.Method {
	case "PROPFIND":
		h.handlePropfindCalendar(w, r, state, target)
	case "PROPPATCH":
		h.handleProppatchCalendar(w, r, state, target)
	case "REPORT":
		h.handleReport(w, r, state, target)
	case "GET", "HEAD":
		file, err := h.svc.ExportCalendar(r.Context(), state.userID, target.calendar.ID)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(file.Data)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(file.Data)
		}
	case "DELETE":
		if !target.calendar.Role.CanShare() {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if err := h.svc.DeleteCalendar(r.Context(), state.userID, target.calendar.ID); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *Handler) dispatchObject(w http.ResponseWriter, r *http.Request, state *calContext, target *davTarget) {
	switch r.Method {
	case "GET", "HEAD":
		obj, err := h.svc.GetObjectByResource(r.Context(), target.calendar.ID, target.resourceName)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		if inm := r.Header.Get("If-None-Match"); inm != "" && etagMatches(inm, obj.ETag) {
			w.Header().Set("ETag", obj.ETag)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.Header().Set("ETag", obj.ETag)
		w.Header().Set("Last-Modified", obj.UpdatedAt.UTC().Format(http.TimeFormat))
		w.Header().Set("Content-Length", strconv.Itoa(len(obj.ICal)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte(obj.ICal))
		}
	case "PUT":
		if !target.calendar.Role.CanWrite() {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, 2<<20+1))
		if err != nil {
			http.Error(w, "unable to read body", http.StatusBadRequest)
			return
		}
		if len(data) > 2<<20 {
			http.Error(w, "calendar object is too large", http.StatusRequestEntityTooLarge)
			return
		}
		ifMatch := r.Header.Get("If-Match")
		createOnly := strings.TrimSpace(r.Header.Get("If-None-Match")) == "*"
		obj, created, err := h.svc.PutObject(r.Context(), state.userID, target.calendar.ID, target.resourceName, data, ifMatch, createOnly)
		if err != nil {
			if errors.Is(err, calendarservice.ErrUIDConflict) {
				w.Header().Set("Content-Type", "application/xml; charset=utf-8")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:no-uid-conflict/></D:error>`))
				return
			}
			writeServiceError(w, err)
			return
		}
		w.Header().Set("ETag", obj.ETag)
		if created {
			w.WriteHeader(http.StatusCreated)
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
	case "DELETE":
		if !target.calendar.Role.CanWrite() {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if err := h.svc.DeleteObject(r.Context(), state.userID, target.calendar.ID, target.resourceName, r.Header.Get("If-Match")); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case "PROPFIND":
		obj, err := h.svc.GetObjectByResource(r.Context(), target.calendar.ID, target.resourceName)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		var buf bytes.Buffer
		writeMultistatusStart(&buf)
		writeResponseStart(&buf, target.href)
		writePropstat(&buf, objectProps(obj, true))
		writeResponseEnd(&buf)
		writeMultistatusEnd(&buf, "")
		writeXML(w, http.StatusMultiStatus, buf.Bytes())
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func etagMatches(header, etag string) bool {
	header = strings.TrimSpace(header)
	if header == "" || header == "*" {
		return true
	}
	normalize := func(v string) string {
		v = strings.TrimSpace(v)
		v = strings.TrimPrefix(v, "W/")
		return strings.Trim(v, `"`)
	}
	want := normalize(etag)
	for _, part := range strings.Split(header, ",") {
		if normalize(part) == want {
			return true
		}
	}
	return false
}

func writeXML(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func xmlText(value string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(value))
	return buf.String()
}

func writeMultistatusStart(buf *bytes.Buffer) {
	buf.WriteString(`<?xml version="1.0" encoding="utf-8"?>`)
	buf.WriteString(`<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:CS="http://apple.com/ns/ical/">`)
}

func writeMultistatusEnd(buf *bytes.Buffer, syncToken string) {
	if syncToken != "" {
		buf.WriteString(`<D:sync-token>` + xmlText(syncToken) + `</D:sync-token>`)
	}
	buf.WriteString(`</D:multistatus>`)
}

func writeResponseStart(buf *bytes.Buffer, href string) {
	buf.WriteString(`<D:response><D:href>` + xmlText(href) + `</D:href>`)
}

func writeResponseEnd(buf *bytes.Buffer) {
	buf.WriteString(`</D:response>`)
}

func writePropstat(buf *bytes.Buffer, props string) {
	buf.WriteString(`<D:propstat><D:prop>` + props + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
}

func writeStatusResponse(buf *bytes.Buffer, href string, status int) {
	buf.WriteString(`<D:response><D:href>` + xmlText(href) + `</D:href><D:status>HTTP/1.1 ` + strconv.Itoa(status) + ` ` + http.StatusText(status) + `</D:status></D:response>`)
}

func commonHomeProps(homeURL string) string {
	return `<D:current-user-principal><D:href>` + xmlText(homeURL) + `</D:href></D:current-user-principal>` +
		`<D:resourcetype><D:collection/></D:resourcetype>`
}

func (h *Handler) handlePropfindRoot(w http.ResponseWriter, r *http.Request, state *calContext) {
	var buf bytes.Buffer
	writeMultistatusStart(&buf)
	writeResponseStart(&buf, "/caldav/")
	principal := "/caldav/principals/" + strconv.FormatInt(state.userID, 10) + "/"
	writePropstat(&buf, `<D:current-user-principal><D:href>`+principal+`</D:href></D:current-user-principal><D:principal-URL><D:href>`+principal+`</D:href></D:principal-URL><D:resourcetype><D:collection/></D:resourcetype>`)
	writeResponseEnd(&buf)
	writeMultistatusEnd(&buf, "")
	writeXML(w, http.StatusMultiStatus, buf.Bytes())
}

func (h *Handler) handlePropfindPrincipal(w http.ResponseWriter, r *http.Request, state *calContext, target *davTarget) {
	var buf bytes.Buffer
	writeMultistatusStart(&buf)
	writeResponseStart(&buf, target.href)
	home := "/caldav/" + strconv.FormatInt(state.userID, 10) + "/"
	props := `<D:resourcetype><D:collection/><D:principal/></D:resourcetype>` +
		`<D:displayname>` + xmlText(state.userName) + `</D:displayname>` +
		`<D:current-user-principal><D:href>` + target.href + `</D:href></D:current-user-principal>` +
		`<D:principal-URL><D:href>` + target.href + `</D:href></D:principal-URL>` +
		`<C:calendar-home-set><D:href>` + home + `</D:href></C:calendar-home-set>` +
		`<C:calendar-user-address-set><D:href>mailto:` + xmlText(state.email) + `</D:href></C:calendar-user-address-set>`
	writePropstat(&buf, props)
	writeResponseEnd(&buf)
	writeMultistatusEnd(&buf, "")
	writeXML(w, http.StatusMultiStatus, buf.Bytes())
}

func (h *Handler) handlePropfindHome(w http.ResponseWriter, r *http.Request, state *calContext, target *davTarget) {
	calendars, err := h.svc.ListCalendars(r.Context(), state.userID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	depth := strings.TrimSpace(r.Header.Get("Depth"))
	var buf bytes.Buffer
	writeMultistatusStart(&buf)
	writeResponseStart(&buf, target.href)
	writePropstat(&buf, commonHomeProps("/caldav/principals/"+strconv.FormatInt(state.userID, 10)+"/")+
		`<D:displayname>Calendars</D:displayname><D:getctag>`+strconv.FormatInt(time.Now().Unix(), 10)+`</D:getctag>`)
	writeResponseEnd(&buf)
	if depth == "" || depth == "1" || depth == "infinity" {
		for _, cal := range calendars {
			href := h.calendarPathForHome(cal, state.userID)
			writeResponseStart(&buf, href)
			writePropstat(&buf, calendarCollectionProps(cal))
			writeResponseEnd(&buf)
		}
	}
	writeMultistatusEnd(&buf, "")
	writeXML(w, http.StatusMultiStatus, buf.Bytes())
}

func calendarCollectionProps(cal calendarservice.Calendar) string {
	role := cal.Role
	privileges := `<D:privilege><D:read/></D:privilege>`
	if role.CanShare() {
		privileges = `<D:privilege><D:all/></D:privilege><D:privilege><D:read/></D:privilege><D:privilege><D:write/></D:privilege>`
	} else if role.CanWrite() {
		privileges = `<D:privilege><D:read/></D:privilege><D:privilege><D:write/></D:privilege><D:privilege><D:write-content/></D:privilege><D:privilege><D:bind/></D:privilege><D:privilege><D:unbind/></D:privilege>`
	}
	color := cal.EffectiveColor
	if len(color) == 7 {
		color += "ff"
	}
	var b strings.Builder
	b.WriteString(`<D:resourcetype><D:collection/><C:calendar/></D:resourcetype>`)
	b.WriteString(`<D:displayname>` + xmlText(cal.Name) + `</D:displayname>`)
	if cal.Description != "" {
		b.WriteString(`<C:calendar-description>` + xmlText(cal.Description) + `</C:calendar-description>`)
	}
	b.WriteString(`<C:supported-calendar-component-set><C:comp name="VEVENT"/></C:supported-calendar-component-set>`)
	b.WriteString(`<C:supported-calendar-data><C:calendar-data content-type="text/calendar" version="2.0"/></C:supported-calendar-data>`)
	b.WriteString(`<D:supported-report-set><D:supported-report><D:report><C:calendar-query/></D:report></D:supported-report><D:supported-report><D:report><C:calendar-multiget/></D:report></D:supported-report><D:supported-report><D:report><C:free-busy-query/></D:report></D:supported-report><D:supported-report><D:report><D:sync-collection/></D:report></D:supported-report></D:supported-report-set>`)
	b.WriteString(`<D:current-user-privilege-set>` + privileges + `</D:current-user-privilege-set>`)
	b.WriteString(`<CS:calendar-color>` + xmlText(color) + `</CS:calendar-color>`)
	b.WriteString(`<CS:calendar-order>` + strconv.Itoa(int(cal.Position)) + `</CS:calendar-order>`)
	b.WriteString(`<D:getctag>` + xmlText(cal.CTag) + `</D:getctag>`)
	b.WriteString(`<D:getetag>"` + xmlText(cal.CTag) + `"</D:getetag>`)
	b.WriteString(`<D:sync-token>urn:folio:caldav:sync:` + strconv.FormatInt(cal.ID, 10) + `:` + strconv.FormatInt(cal.ChangeSeq, 10) + `</D:sync-token>`)
	b.WriteString(`<C:max-resource-size>2097152</C:max-resource-size>`)
	b.WriteString(`<D:getlastmodified>` + cal.UpdatedAt.UTC().Format(http.TimeFormat) + `</D:getlastmodified>`)
	return b.String()
}

func objectProps(obj calendarservice.EventObject, includeCalendarData bool) string {
	props := `<D:resourcetype/><D:getetag>` + xmlText(obj.ETag) + `</D:getetag>` +
		`<D:getcontenttype>text/calendar; charset=utf-8</D:getcontenttype>` +
		`<D:getcontentlength>` + strconv.Itoa(len(obj.ICal)) + `</D:getcontentlength>` +
		`<D:getlastmodified>` + obj.UpdatedAt.UTC().Format(http.TimeFormat) + `</D:getlastmodified>`
	if includeCalendarData {
		props += `<C:calendar-data>` + xmlText(obj.ICal) + `</C:calendar-data>`
	}
	return props
}

func (h *Handler) handlePropfindCalendar(w http.ResponseWriter, r *http.Request, state *calContext, target *davTarget) {
	objects, err := h.svc.ListObjects(r.Context(), target.calendar.ID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	depth := strings.TrimSpace(r.Header.Get("Depth"))
	var buf bytes.Buffer
	writeMultistatusStart(&buf)
	writeResponseStart(&buf, target.href)
	writePropstat(&buf, calendarCollectionProps(target.calendar))
	writeResponseEnd(&buf)
	if depth == "" || depth == "1" || depth == "infinity" {
		for _, obj := range objects {
			href := target.href + escapeSegment(obj.ResourceName)
			writeResponseStart(&buf, href)
			writePropstat(&buf, objectProps(obj, false))
			writeResponseEnd(&buf)
		}
	}
	writeMultistatusEnd(&buf, "")
	writeXML(w, http.StatusMultiStatus, buf.Bytes())
}

// --- XML tree helper for request bodies -----------------------------------

type xmlNode struct {
	Name     xml.Name
	Attrs    []xml.Attr
	Text     string
	Children []*xmlNode
}

func parseXMLTree(r io.Reader) (*xmlNode, error) {
	dec := xml.NewDecoder(io.LimitReader(r, 2<<20))
	var root *xmlNode
	var stack []*xmlNode
	for {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			node := &xmlNode{Name: t.Name, Attrs: append([]xml.Attr(nil), t.Attr...)}
			if len(stack) == 0 {
				root = node
			} else {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, node)
			}
			stack = append(stack, node)
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].Text += string(t)
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return root, nil
}

func childByLocal(node *xmlNode, local string) *xmlNode {
	if node == nil {
		return nil
	}
	for _, child := range node.Children {
		if child.Name.Local == local {
			return child
		}
	}
	return nil
}

func findDescendants(node *xmlNode, local string) []*xmlNode {
	if node == nil {
		return nil
	}
	var out []*xmlNode
	for _, child := range node.Children {
		if child.Name.Local == local {
			out = append(out, child)
		}
		out = append(out, findDescendants(child, local)...)
	}
	return out
}

func attrValue(node *xmlNode, local string) string {
	if node == nil {
		return ""
	}
	for _, attr := range node.Attrs {
		if attr.Name.Local == local {
			return attr.Value
		}
	}
	return ""
}

func requestedProps(root *xmlNode) map[string]bool {
	props := map[string]bool{}
	for _, propNode := range findDescendants(root, "prop") {
		for _, child := range propNode.Children {
			props[child.Name.Local] = true
		}
	}
	return props
}

func (h *Handler) handleProppatchCalendar(w http.ResponseWriter, r *http.Request, state *calContext, target *davTarget) {
	if !target.calendar.Role.CanShare() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	root, err := parseXMLTree(r.Body)
	if err != nil {
		http.Error(w, "invalid XML", http.StatusBadRequest)
		return
	}
	cal := target.calendar
	var name, description, color, timezone *string
	deadProps := map[string]any{}
	if len(cal.DeadProps) > 0 {
		_ = unmarshalJSON(cal.DeadProps, &deadProps)
	}
	for _, propNode := range findDescendants(root, "prop") {
		for _, prop := range propNode.Children {
			value := strings.TrimSpace(prop.Text)
			switch prop.Name.Local {
			case "displayname":
				v := value
				name = &v
			case "calendar-description":
				v := value
				description = &v
			case "calendar-color":
				v := value
				color = &v
			case "calendar-timezone":
				// Timezone definitions are accepted; normalize common TZID text if present.
				if strings.Contains(value, "TZID:") {
					if idx := strings.Index(value, "TZID:"); idx >= 0 {
						rest := value[idx+5:]
						if end := strings.IndexAny(rest, "\r\n"); end >= 0 {
							rest = rest[:end]
						}
						if strings.TrimSpace(rest) != "" {
							v := strings.TrimSpace(rest)
							timezone = &v
						}
					}
				}
			case "calendar-order":
				deadProps["calendar-order"] = value
			default:
				deadProps["{"+prop.Name.Space+"}"+prop.Name.Local] = value
			}
		}
	}
	if timezone != nil {
		_, _, err := validateTZ(*timezone)
		if err != nil {
			timezone = nil
		}
	}
	updated, err := h.svc.UpdateCalendar(r.Context(), state.userID, cal.ID, calendarservice.CalendarUpdate{
		Name: name, Description: description, Color: color, Timezone: timezone,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if len(deadProps) > 0 {
		raw, _ := marshalJSON(deadProps)
		if updated2, err := h.svc.UpdateCalendarDeadProps(r.Context(), state.userID, cal.ID, raw); err == nil {
			updated = updated2
		}
	}
	var buf bytes.Buffer
	writeMultistatusStart(&buf)
	writeResponseStart(&buf, target.href)
	writePropstat(&buf, `<D:displayname>`+xmlText(updated.Name)+`</D:displayname><CS:calendar-color>`+xmlText(updated.EffectiveColor+`ff`)+`</CS:calendar-color>`)
	writeResponseEnd(&buf)
	writeMultistatusEnd(&buf, "")
	writeXML(w, http.StatusMultiStatus, buf.Bytes())
}

func validateTZ(tz string) (string, *time.Location, error) {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = "UTC"
	}
	loc, err := time.LoadLocation(tz)
	return tz, loc, err
}

func (h *Handler) handleMkCalendar(w http.ResponseWriter, r *http.Request, state *calContext) {
	parts := trimSlashes(r.URL.Path)
	if len(parts) != 3 || parts[0] != "caldav" || parts[1] == "__invalid__" {
		http.Error(w, "invalid calendar path", http.StatusBadRequest)
		return
	}
	userID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || userID != state.userID {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	uriName := parts[2]
	if !safeSegment(uriName) {
		http.Error(w, "invalid calendar name", http.StatusBadRequest)
		return
	}
	name := uriName
	color := ""
	description := ""
	timezone := "UTC"
	if r.Body != nil && r.ContentLength != 0 && r.Method == "MKCALENDAR" {
		if root, err := parseXMLTree(r.Body); err == nil {
			if dn := findDescendants(root, "displayname"); len(dn) > 0 && strings.TrimSpace(dn[0].Text) != "" {
				name = strings.TrimSpace(dn[0].Text)
			}
			if cc := findDescendants(root, "calendar-color"); len(cc) > 0 {
				color = strings.TrimSpace(cc[0].Text)
			}
			if cd := findDescendants(root, "calendar-description"); len(cd) > 0 {
				description = strings.TrimSpace(cd[0].Text)
			}
		}
	}
	if r.Method == "MKCOL" && r.ContentLength > 0 {
		if root, err := parseXMLTree(r.Body); err == nil {
			// Extended MKCOL with calendar resourcetype.
			hasCalendar := false
			for _, rt := range findDescendants(root, "resourcetype") {
				if childByLocal(rt, "calendar") != nil {
					hasCalendar = true
				}
			}
			if !hasCalendar {
				http.Error(w, "expected calendar resourcetype", http.StatusBadRequest)
				return
			}
			if dn := findDescendants(root, "displayname"); len(dn) > 0 && strings.TrimSpace(dn[0].Text) != "" {
				name = strings.TrimSpace(dn[0].Text)
			}
		}
	}
	cal, err := h.svc.CreateCalendarWithURI(r.Context(), state.userID, uriName, name, description, color, timezone, false)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	location := h.calendarPathForHome(cal, state.userID)
	w.Header().Set("Location", location)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
}

func (h *Handler) handleReport(w http.ResponseWriter, r *http.Request, state *calContext, target *davTarget) {
	root, err := parseXMLTree(r.Body)
	if err != nil {
		http.Error(w, "invalid XML", http.StatusBadRequest)
		return
	}
	if root == nil {
		http.Error(w, "empty REPORT", http.StatusBadRequest)
		return
	}
	switch root.Name.Local {
	case "calendar-query":
		h.reportCalendarQuery(w, r, state, target, root)
	case "calendar-multiget":
		h.reportCalendarMultiget(w, r, state, target, root)
	case "sync-collection":
		h.reportSyncCollection(w, r, state, target, root)
	case "free-busy-query":
		h.reportFreeBusy(w, r, state, target, root)
	default:
		http.Error(w, "unsupported REPORT", http.StatusBadRequest)
	}
}

func parseCalDAVTime(value string) time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}
	}
	for _, layout := range []string{"20060102T150405Z", time.RFC3339, "20060102"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t
		}
	}
	return time.Time{}
}

func timeRangeFromQuery(root *xmlNode) (time.Time, time.Time) {
	ranges := findDescendants(root, "time-range")
	if len(ranges) == 0 {
		return time.Time{}, time.Time{}
	}
	return parseCalDAVTime(attrValue(ranges[0], "start")), parseCalDAVTime(attrValue(ranges[0], "end"))
}

func (h *Handler) reportCalendarQuery(w http.ResponseWriter, r *http.Request, state *calContext, target *davTarget, root *xmlNode) {
	props := requestedProps(root)
	includeData := props["calendar-data"] || len(props) == 0
	objects, err := h.svc.ListObjects(r.Context(), target.calendar.ID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	start, end := timeRangeFromQuery(root)
	objects = h.svc.FilterObjectsByRange(target.calendar, objects, start, end)
	var buf bytes.Buffer
	writeMultistatusStart(&buf)
	for _, obj := range objects {
		href := target.href + escapeSegment(obj.ResourceName)
		writeResponseStart(&buf, href)
		writePropstat(&buf, objectProps(obj, includeData))
		writeResponseEnd(&buf)
	}
	writeMultistatusEnd(&buf, "")
	writeXML(w, http.StatusMultiStatus, buf.Bytes())
}

func (h *Handler) reportCalendarMultiget(w http.ResponseWriter, r *http.Request, state *calContext, target *davTarget, root *xmlNode) {
	props := requestedProps(root)
	includeData := props["calendar-data"] || len(props) == 0
	hrefNodes := findDescendants(root, "href")
	var buf bytes.Buffer
	writeMultistatusStart(&buf)
	for _, hrefNode := range hrefNodes {
		href := strings.TrimSpace(hrefNode.Text)
		if href == "" {
			continue
		}
		parsed, err := url.Parse(href)
		if err != nil {
			writeStatusResponse(&buf, href, http.StatusNotFound)
			continue
		}
		resourceName, err := url.PathUnescape(pathBase(parsed.Path))
		if err != nil || resourceName == "" {
			writeStatusResponse(&buf, href, http.StatusNotFound)
			continue
		}
		// Make sure the requested href actually belongs to the target calendar.
		resolved, err := h.resolveHrefPath(parsed.Path, state)
		if err != nil || resolved.kind != targetObject || resolved.calendar.ID != target.calendar.ID {
			writeStatusResponse(&buf, href, http.StatusNotFound)
			continue
		}
		obj, err := h.svc.GetObjectByResource(r.Context(), target.calendar.ID, resourceName)
		if err != nil {
			writeStatusResponse(&buf, href, http.StatusNotFound)
			continue
		}
		writeResponseStart(&buf, href)
		writePropstat(&buf, objectProps(obj, includeData))
		writeResponseEnd(&buf)
	}
	writeMultistatusEnd(&buf, "")
	writeXML(w, http.StatusMultiStatus, buf.Bytes())
}

func pathBase(value string) string {
	value = strings.TrimRight(value, "/")
	if idx := strings.LastIndexByte(value, '/'); idx >= 0 {
		return value[idx+1:]
	}
	return value
}

func (h *Handler) resolveHrefPath(path string, state *calContext) (*davTarget, error) {
	req := &http.Request{URL: &url.URL{Path: path}}
	return h.resolveTarget(req, state)
}

func encodeSyncToken(calID, seq int64) string {
	return "urn:folio:caldav:sync:" + strconv.FormatInt(calID, 10) + ":" + strconv.FormatInt(seq, 10)
}

func parseSyncToken(token string, calID int64) (int64, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return 0, true
	}
	prefix := "urn:folio:caldav:sync:"
	if !strings.HasPrefix(token, prefix) {
		return 0, false
	}
	parts := strings.Split(strings.TrimPrefix(token, prefix), ":")
	if len(parts) != 2 {
		return 0, false
	}
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || id != calID {
		return 0, false
	}
	seq, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || seq < 0 {
		return 0, false
	}
	return seq, true
}

func (h *Handler) reportSyncCollection(w http.ResponseWriter, r *http.Request, state *calContext, target *davTarget, root *xmlNode) {
	props := requestedProps(root)
	includeData := props["calendar-data"] || len(props) == 0
	tokenNode := childByLocal(root, "sync-token")
	tokenText := ""
	if tokenNode != nil {
		tokenText = strings.TrimSpace(tokenNode.Text)
	}
	afterSeq, ok := parseSyncToken(tokenText, target.calendar.ID)
	currentSeq, err := h.svc.CalendarChangeSeq(r.Context(), target.calendar.ID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if !ok || afterSeq > currentSeq {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><D:error xmlns:D="DAV:"><D:valid-sync-token/></D:error>`))
		return
	}
	var changes []calendarservice.ChangeItem
	if afterSeq > 0 {
		changes, err = h.svc.ChangesSince(r.Context(), target.calendar.ID, afterSeq)
		if err != nil {
			writeServiceError(w, err)
			return
		}
	}
	latest := map[string]calendarservice.ChangeItem{}
	order := make([]string, 0, len(changes))
	if afterSeq == 0 {
		objects, err := h.svc.ListObjects(r.Context(), target.calendar.ID)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		var buf bytes.Buffer
		writeMultistatusStart(&buf)
		for _, obj := range objects {
			href := target.href + escapeSegment(obj.ResourceName)
			writeResponseStart(&buf, href)
			writePropstat(&buf, objectProps(obj, includeData))
			writeResponseEnd(&buf)
		}
		writeMultistatusEnd(&buf, encodeSyncToken(target.calendar.ID, currentSeq))
		writeXML(w, http.StatusMultiStatus, buf.Bytes())
		return
	}
	for _, change := range changes {
		if _, exists := latest[change.ResourceName]; !exists {
			order = append(order, change.ResourceName)
		}
		latest[change.ResourceName] = change
	}
	var buf bytes.Buffer
	writeMultistatusStart(&buf)
	for _, resource := range order {
		change := latest[resource]
		href := target.href + escapeSegment(resource)
		if change.Action == "delete" {
			writeStatusResponse(&buf, href, http.StatusNotFound)
			continue
		}
		obj, err := h.svc.GetObjectByResource(r.Context(), target.calendar.ID, resource)
		if err != nil {
			writeStatusResponse(&buf, href, http.StatusNotFound)
			continue
		}
		writeResponseStart(&buf, href)
		writePropstat(&buf, objectProps(obj, includeData))
		writeResponseEnd(&buf)
	}
	writeMultistatusEnd(&buf, encodeSyncToken(target.calendar.ID, currentSeq))
	writeXML(w, http.StatusMultiStatus, buf.Bytes())
}

func (h *Handler) reportFreeBusy(w http.ResponseWriter, r *http.Request, state *calContext, target *davTarget, root *xmlNode) {
	start, end := timeRangeFromQuery(root)
	if start.IsZero() || end.IsZero() || !end.After(start) {
		http.Error(w, "time-range is required", http.StatusBadRequest)
		return
	}
	var occurrences []calendarservice.Occurrence
	if !target.calendar.Transparent {
		var err error
		occurrences, err = h.svc.ListOccurrences(r.Context(), state.userID, []int64{target.calendar.ID}, start, end)
		if err != nil {
			writeServiceError(w, err)
			return
		}
	}
	var periods []string
	for _, occ := range occurrences {
		if occ.Transparency == "TRANSPARENT" {
			continue
		}
		occStart, err1 := parseOccurrenceTime(occ.Start, false, occurrenceTZ(occ))
		occEnd, err2 := parseOccurrenceTime(occ.End, occ.AllDay, occurrenceTZ(occ))
		if err1 != nil || err2 != nil {
			continue
		}
		if occEnd.Before(start) || occStart.After(end) {
			continue
		}
		periods = append(periods, occStart.UTC().Format("20060102T150405Z")+"/"+occEnd.UTC().Format("20060102T150405Z"))
	}
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:" + "-//Folio//CalDAV//EN" + "\r\nMETHOD:REPLY\r\nBEGIN:VFREEBUSY\r\n")
	b.WriteString("DTSTAMP:" + time.Now().UTC().Format("20060102T150405Z") + "\r\n")
	b.WriteString("DTSTART:" + start.UTC().Format("20060102T150405Z") + "\r\n")
	b.WriteString("DTEND:" + end.UTC().Format("20060102T150405Z") + "\r\n")
	if len(periods) > 0 {
		b.WriteString("FREEBUSY;FBTYPE=BUSY:" + strings.Join(periods, ",") + "\r\n")
	}
	b.WriteString("END:VFREEBUSY\r\nEND:VCALENDAR\r\n")
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

func occurrenceTZ(occ calendarservice.Occurrence) *time.Location {
	if occ.Timezone != "" {
		if loc, err := time.LoadLocation(occ.Timezone); err == nil {
			return loc
		}
	}
	return time.UTC
}

func parseOccurrenceTime(value string, allDay bool, loc *time.Location) (time.Time, error) {
	if allDay {
		return time.ParseInLocation("2006-01-02", value, loc)
	}
	return time.Parse(time.RFC3339, value)
}

// JSON helpers keep the small XML protocol handler readable.
func marshalJSON(v any) ([]byte, error) { return json.Marshal(v) }

func unmarshalJSON(data []byte, v any) error { return json.Unmarshal(data, v) }
