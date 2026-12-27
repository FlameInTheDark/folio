package caldav

import (
	"bytes"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
)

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
