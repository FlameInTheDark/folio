package chatservice

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
)

type pathLinkTarget struct {
	ID   int64
	Path string
}

var (
	answerFolioIDPattern   = regexp.MustCompile(`folio://(?:file|breadcrumb|path)/(\d{1,20})`)
	answerFolioLinkPattern = regexp.MustCompile(`\[([^\]\n]+)\]\(folio://(?:file|folder|breadcrumb|path)/\d{1,20}\)`)
)

func (s *Service) normalizeAnswerLinks(ctx context.Context, userID int64, state *requestState, citations []FileSnapshot, scope *Scope, answer string) string {
	if strings.TrimSpace(answer) == "" || s == nil || s.nodes == nil {
		return answer
	}
	targets := s.answerLinkTargets(ctx, userID, state, citations, scope, answer)
	return rewriteAnswerPathLinks(answer, targets)
}

func (s *Service) answerLinkTargets(ctx context.Context, userID int64, state *requestState, citations []FileSnapshot, scope *Scope, answer string) []pathLinkTarget {
	seen := map[int64]bool{}
	ids := make([]int64, 0, 16)
	add := func(id int64) {
		if id == 0 || seen[id] || len(ids) >= 32 {
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if state != nil {
		for _, file := range state.citationsList() {
			add(file.ID)
		}
	}
	for _, file := range citations {
		add(file.ID)
	}
	if scope != nil {
		add(scope.NodeID)
	}
	for _, match := range answerFolioIDPattern.FindAllStringSubmatch(answer, -1) {
		if len(match) < 2 {
			continue
		}
		if id, err := strconv.ParseInt(match[1], 10, 64); err == nil {
			add(id)
		}
	}
	targets := make([]pathLinkTarget, 0, len(ids))
	for _, id := range ids {
		allowed, err := s.nodes.CanReadNode(ctx, nodes.CanReadNodeParams{NodeID: id, UserID: userID})
		if err != nil || !allowed {
			continue
		}
		info := s.pathInfoForNode(ctx, userID, id)
		if !isLinkablePath(info.Path) {
			continue
		}
		targets = append(targets, pathLinkTarget{ID: id, Path: info.Path})
	}
	return targets
}

func isLinkablePath(path string) bool {
	path = strings.TrimSpace(path)
	return path != "" && path != "file" && strings.Contains(path, " / ")
}

func rewriteAnswerPathLinks(answer string, targets []pathLinkTarget) string {
	if answer == "" || len(targets) == 0 {
		return answer
	}
	clean := make([]pathLinkTarget, 0, len(targets))
	byID := make(map[int64]pathLinkTarget, len(targets))
	byPath := make(map[string]pathLinkTarget, len(targets))
	for _, target := range targets {
		path := strings.TrimSpace(target.Path)
		if target.ID == 0 || !isLinkablePath(path) {
			continue
		}
		if _, exists := byID[target.ID]; exists {
			continue
		}
		item := pathLinkTarget{ID: target.ID, Path: path}
		byID[item.ID] = item
		key := strings.ToLower(normalizedPathLabel(item.Path))
		if _, exists := byPath[key]; !exists {
			byPath[key] = item
		}
		clean = append(clean, item)
	}
	if len(clean) == 0 {
		return answer
	}
	out := normalizeExistingPathLinks(answer, byPath)
	sort.SliceStable(clean, func(i, j int) bool {
		return len(clean[i].Path) > len(clean[j].Path)
	})
	return rewritePlainPathSegments(out, clean)
}

func normalizedPathLabel(value string) string {
	parts := strings.Split(value, "/")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return strings.Join(parts, " / ")
}

func normalizeExistingPathLinks(answer string, byPath map[string]pathLinkTarget) string {
	matches := answerFolioLinkPattern.FindAllStringSubmatchIndex(answer, -1)
	if len(matches) == 0 {
		return answer
	}
	var b strings.Builder
	last := 0
	for _, match := range matches {
		if match[0] > 0 && answer[match[0]-1] == '!' {
			continue
		}
		label := answer[match[2]:match[3]]
		target, ok := byPath[strings.ToLower(normalizedPathLabel(label))]
		if !ok {
			continue
		}
		b.WriteString(answer[last:match[0]])
		b.WriteString(fmt.Sprintf("[%s](folio://breadcrumb/%d)", target.Path, target.ID))
		last = match[1]
	}
	if last == 0 {
		return answer
	}
	b.WriteString(answer[last:])
	return b.String()
}

func rewritePlainPathSegments(text string, targets []pathLinkTarget) string {
	var b strings.Builder
	plainStart := 0
	flush := func(end int) {
		if end > plainStart {
			b.WriteString(rewritePlainPathText(text[plainStart:end], targets))
		}
	}
	for i := 0; i < len(text); {
		if strings.HasPrefix(text[i:], "```") || strings.HasPrefix(text[i:], "~~~") {
			flush(i)
			marker := text[i : i+3]
			closeAt := strings.Index(text[i+3:], marker)
			if closeAt < 0 {
				b.WriteString(text[i:])
				return b.String()
			}
			end := i + 3 + closeAt + 3
			b.WriteString(text[i:end])
			i = end
			plainStart = i
			continue
		}
		if text[i] == '`' {
			flush(i)
			closeAt := strings.IndexByte(text[i+1:], '`')
			var end int
			if closeAt < 0 {
				end = len(text)
			} else {
				end = i + 1 + closeAt + 1
			}
			b.WriteString(text[i:end])
			i = end
			plainStart = i
			continue
		}
		if text[i] == '[' || (text[i] == '!' && i+1 < len(text) && text[i+1] == '[') {
			if end, ok := markdownLinkEnd(text, i); ok {
				flush(i)
				b.WriteString(text[i:end])
				i = end
				plainStart = i
				continue
			}
		}
		i++
	}
	flush(len(text))
	return b.String()
}

func markdownLinkEnd(text string, start int) (int, bool) {
	pos := start
	if text[pos] == '!' {
		pos++
	}
	if pos >= len(text) || text[pos] != '[' {
		return 0, false
	}
	depth := 1
	labelEnd := -1
	for i := pos + 1; i < len(text); i++ {
		switch text[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				labelEnd = i
			}
		}
		if labelEnd >= 0 {
			break
		}
	}
	if labelEnd < 0 || labelEnd+1 >= len(text) || text[labelEnd+1] != '(' {
		return 0, false
	}
	depth = 1
	for i := labelEnd + 2; i < len(text); i++ {
		switch text[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1, true
			}
		}
	}
	return 0, false
}

func rewritePlainPathText(segment string, targets []pathLinkTarget) string {
	if segment == "" {
		return segment
	}
	links := make([]string, 0, 4)
	sequence := 0
	out := segment
	for _, target := range targets {
		pattern := pathLinkPattern(target.Path)
		if pattern == nil {
			continue
		}
		out = replacePathMatches(out, pattern, target, &links, &sequence)
	}
	if len(links) == 0 {
		return out
	}
	var b strings.Builder
	for i := 0; i < len(out); {
		if out[i] == 0 {
			closeAt := strings.IndexByte(out[i+1:], 0)
			if closeAt >= 0 {
				index, err := strconv.Atoi(out[i+1 : i+1+closeAt])
				if err == nil && index >= 0 && index < len(links) {
					b.WriteString(links[index])
					i = i + 1 + closeAt + 1
					continue
				}
			}
		}
		b.WriteByte(out[i])
		i++
	}
	return b.String()
}

func pathLinkPattern(path string) *regexp.Regexp {
	parts := strings.Split(path, " / ")
	if len(parts) < 2 {
		return nil
	}
	escaped := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil
		}
		escaped = append(escaped, regexp.QuoteMeta(part))
	}
	return regexp.MustCompile(`(?i)` + strings.Join(escaped, `[ \t]*/[ \t]*`))
}

func replacePathMatches(segment string, pattern *regexp.Regexp, target pathLinkTarget, links *[]string, sequence *int) string {
	matches := pattern.FindAllStringIndex(segment, -1)
	if len(matches) == 0 {
		return segment
	}
	var b strings.Builder
	last := 0
	replaced := false
	for _, match := range matches {
		if match[0] < last || !pathBoundaryOK(segment, match[0], match[1]) {
			continue
		}
		token := fmt.Sprintf("\x00%d\x00", *sequence)
		*sequence++
		*links = append(*links, fmt.Sprintf("[%s](folio://breadcrumb/%d)", target.Path, target.ID))
		b.WriteString(segment[last:match[0]])
		b.WriteString(token)
		last = match[1]
		replaced = true
	}
	if !replaced {
		return segment
	}
	b.WriteString(segment[last:])
	return b.String()
}

func pathBoundaryOK(text string, start, end int) bool {
	if start > 0 {
		r, _ := utf8.DecodeLastRuneInString(text[:start])
		if isPathWordRune(r) {
			return false
		}
	}
	rest := text[end:]
	if strings.HasPrefix(strings.TrimLeft(rest, " \t"), "/") {
		return false
	}
	if rest != "" {
		r, size := utf8.DecodeRuneInString(rest)
		if isPathWordRune(r) {
			return false
		}
		if r == '.' || r == '-' {
			r2, _ := utf8.DecodeRuneInString(rest[size:])
			if isPathWordRune(r2) {
				return false
			}
		}
	}
	return true
}

func isPathWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}
