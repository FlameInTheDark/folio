package caldav

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
	"time"

	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
)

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
