package caldav

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"strconv"
	"strings"

	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
)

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

// JSON helpers keep the small XML protocol handler readable.
func marshalJSON(v any) ([]byte, error) { return json.Marshal(v) }

func unmarshalJSON(data []byte, v any) error { return json.Unmarshal(data, v) }
