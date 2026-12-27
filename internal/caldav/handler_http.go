package caldav

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
)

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
