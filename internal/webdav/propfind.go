package webdav

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/drive"
	"github.com/jackc/pgx/v5"
)

type bufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newBufferedResponse() *bufferedResponse {
	return &bufferedResponse{header: make(http.Header), status: http.StatusOK}
}

func (b *bufferedResponse) Header() http.Header { return b.header }

func (b *bufferedResponse) WriteHeader(status int) {
	if b.status == http.StatusOK || b.status == 0 {
		b.status = status
	}
}

func (b *bufferedResponse) Write(p []byte) (int, error) {
	return b.body.Write(p)
}

type quotaInfo struct {
	used      int64
	available int64
}

func (h *Handler) quotaFor(ctx context.Context, userID int64) *quotaInfo {
	if h.pool == nil {
		return nil
	}
	var used, reserved int64
	var quota *int64
	err := h.pool.QueryRow(ctx, `SELECT used_bytes, reserved_bytes, quota_bytes
		FROM storage_usage WHERE owner_id = $1::bigint`, userID).Scan(&used, &reserved, &quota)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if quota == nil && h.admin != nil {
		if settings, settingsErr := h.admin.GetSettings(ctx); settingsErr == nil && settings.Storage.DefaultQuotaBytes > 0 {
			q := settings.Storage.DefaultQuotaBytes
			quota = &q
		}
	}
	if quota == nil {
		return nil
	}
	totalUsed := used + reserved
	available := *quota - totalUsed
	if available < 0 {
		available = 0
	}
	return &quotaInfo{used: totalUsed, available: available}
}

var (
	responseBlockRE = regexp.MustCompile(`(?s)<response\b[^>]*>.*?</response>`)
	propOpenRE      = regexp.MustCompile(`<prop(?:\s[^>]*)?>`)
	resourceTypeRE  = regexp.MustCompile(`(?s)<resourcetype\b[^>]*(?:/>|>.*?</resourcetype>)`)
)

func xmlText(value string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(value))
	return b.String()
}

// enhancePropfind adds folder metadata and RFC 4331 quota properties that
// Windows Explorer needs to display collections and the drive's real capacity.
// The upstream protocol library only emits size/modified/etag for files.
func (h *Handler) enhancePropfind(ctx context.Context, userID int64, body []byte) []byte {
	quota := h.quotaFor(ctx, userID)
	fs := &fileSystem{drive: h.drive, pool: h.pool}
	return responseBlockRE.ReplaceAllFunc(body, func(block []byte) []byte {
		hrefMatch := regexp.MustCompile(`<href[^>]*>([^<]+)</href>`).FindSubmatch(block)
		if len(hrefMatch) < 2 {
			return block
		}
		href, err := url.PathUnescape(string(hrefMatch[1]))
		if err != nil {
			return block
		}
		if !strings.HasPrefix(href, "/dav") {
			return block
		}
		isCollection := strings.HasSuffix(href, "/")
		if !isCollection {
			return block
		}
		node, _, _, err := fs.statNode(ctx, userID, href, true)
		if err != nil {
			return block
		}
		var additions strings.Builder
		if !bytes.Contains(block, []byte("<getlastmodified")) {
			mod := node.ModifiedAt.Time.UTC()
			if mod.IsZero() {
				mod = time.Now().UTC()
			}
			additions.WriteString(`<getlastmodified xmlns="DAV:">`)
			additions.WriteString(xmlText(mod.Format(http.TimeFormat)))
			additions.WriteString("</getlastmodified>")
		}
		if !bytes.Contains(block, []byte("<getcontentlength")) {
			additions.WriteString(`<getcontentlength xmlns="DAV:">0</getcontentlength>`)
		}
		if !bytes.Contains(block, []byte("<getcontenttype")) {
			additions.WriteString(`<getcontenttype xmlns="DAV:">httpd/unix-directory</getcontenttype>`)
		}
		if !bytes.Contains(block, []byte("<getetag")) {
			additions.WriteString(`<getetag xmlns="DAV:">`)
			additions.WriteString(xmlText(`"` + drive.ETag(node) + `"`))
			additions.WriteString("</getetag>")
		}
		if quota != nil {
			if !bytes.Contains(block, []byte("<quota-used-bytes")) {
				additions.WriteString(`<quota-used-bytes xmlns="DAV:">`)
				additions.WriteString(strconv.FormatInt(quota.used, 10))
				additions.WriteString("</quota-used-bytes>")
			}
			if !bytes.Contains(block, []byte("<quota-available-bytes")) {
				additions.WriteString(`<quota-available-bytes xmlns="DAV:">`)
				additions.WriteString(strconv.FormatInt(quota.available, 10))
				additions.WriteString("</quota-available-bytes>")
			}
		}
		if additions.Len() == 0 {
			return block
		}
		return injectIntoOKPropstat(block, additions.String())
	})
}

func injectIntoOKPropstat(block []byte, additions string) []byte {
	start := 0
	for {
		idx := bytes.Index(block[start:], []byte("<propstat"))
		if idx < 0 {
			return block
		}
		idx += start
		endRel := bytes.Index(block[idx:], []byte("</propstat>"))
		if endRel < 0 {
			return block
		}
		end := idx + endRel + len("</propstat>")
		segment := block[idx:end]
		if bytes.Contains(segment, []byte(" 200 ")) {
			loc := propOpenRE.FindIndex(segment)
			if loc == nil {
				return block
			}
			openEnd := loc[1]
			closeRel := bytes.Index(segment[openEnd:], []byte("</prop>"))
			if closeRel < 0 {
				return block
			}
			closePos := openEnd + closeRel
			inner := append([]byte(nil), segment[openEnd:closePos]...)
			if loc := resourceTypeRE.FindIndex(inner); loc != nil {
				resourceType := append([]byte(nil), inner[loc[0]:loc[1]]...)
				inner = append(inner[:loc[0]], inner[loc[1]:]...)
				inner = append(inner, resourceType...)
			}
			var out bytes.Buffer
			out.Grow(len(block) + len(additions))
			out.Write(block[:idx+openEnd])
			out.Write(inner)
			out.WriteString(additions)
			out.Write(block[idx+closePos:])
			return out.Bytes()
		}
		start = end
	}
}
