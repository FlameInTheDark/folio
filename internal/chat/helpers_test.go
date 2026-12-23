package chatservice

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	chatdb "github.com/FlameInTheDark/folio/internal/database/chat"
	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/firebase/genkit/go/ai"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestEventSSE(t *testing.T) {
	payload, err := (Event{Name: "token", Data: TokenEvent{Text: "hello"}}).SSE()
	if err != nil {
		t.Fatalf("SSE() error = %v", err)
	}
	if payload != "event: token\ndata: {\"text\":\"hello\"}\n\n" {
		t.Fatalf("unexpected SSE payload: %q", payload)
	}
}

func TestMakeTitleAndNormalizeHistory(t *testing.T) {
	if got := makeTitle("  First\n question  "); got != "First question" {
		t.Fatalf("makeTitle() = %q", got)
	}
	if got := makeTitle("   "); got != "New chat" {
		t.Fatalf("makeTitle(blank) = %q", got)
	}
	if got := truncateRunes("abcdef", 3); got != "abc" {
		t.Fatalf("truncateRunes() = %q", got)
	}

	history := normalizeHistory([]HistoryTurn{
		{Mode: "unknown", Question: "  first  ", Answer: strings.Repeat("a", 5000)},
		{Mode: "files", Question: "second"},
		{Mode: "chat", Question: "third"},
	}, 2)
	if len(history) != 2 {
		t.Fatalf("normalizeHistory length = %d, want 2", len(history))
	}
	if history[0].Mode != "files" || history[0].Question != "second" {
		t.Fatalf("unexpected first history turn: %+v", history[0])
	}
	if history[1].Mode != "chat" || history[1].Question != "third" {
		t.Fatalf("unexpected second history turn: %+v", history[1])
	}
}

func TestMatchesCategoryQuery(t *testing.T) {
	if !matchesCategoryQuery("", "README.md", "1.2.3") {
		t.Fatal("empty query should match all items")
	}
	if !matchesCategoryQuery("readme", "README.md", "1.2.3") {
		t.Fatal("name search should be case-insensitive")
	}
	if !matchesCategoryQuery("Test report", "report.pdf", "My files / Test / report.pdf") {
		t.Fatal("query should match across name and path terms")
	}
	if matchesCategoryQuery("budget", "README.md", "My files / README.md") {
		t.Fatal("unrelated query should not match")
	}
	if terms := queryTerms("Отчёт 2026"); len(terms) != 2 {
		t.Fatalf("queryTerms() should preserve unicode terms, got %v", terms)
	}
}

func TestSummarizeCategoryTools(t *testing.T) {
	recent := &ai.MultipartToolResponse{Output: map[string]any{
		"files": []map[string]any{{"id": "1"}, {"id": "2"}},
	}}
	if got := summarizeToolResponse("list_recent_files", recent); got != "Found 2 recent file(s)" {
		t.Fatalf("recent summary = %q", got)
	}
	starred := &ai.MultipartToolResponse{Output: map[string]any{
		"files":   []map[string]any{{"id": "1"}},
		"folders": []map[string]any{{"id": "2"}},
	}}
	if got := summarizeToolResponse("list_starred", starred); got != "Found 1 starred file(s) and 1 starred folder(s)" {
		t.Fatalf("starred summary = %q", got)
	}
	if got := summarizeToolResponse("list_starred", &ai.MultipartToolResponse{Output: map[string]any{"files": []any{}, "folders": []any{}}}); got != "No starred items found" {
		t.Fatalf("empty starred summary = %q", got)
	}
}

func TestInScope(t *testing.T) {
	if !inScope(nil, "1.2.3", 5) {
		t.Fatal("nil scope should allow any node")
	}
	fileScope := &scopeContext{NodeID: 10, Kind: "file", Path: "1.10"}
	if !inScope(fileScope, "1.10", 10) || inScope(fileScope, "1.10.11", 11) {
		t.Fatal("file scope should only match the scoped node")
	}
	folderScope := &scopeContext{NodeID: 1, Kind: "folder", Path: "1.2"}
	if !inScope(folderScope, "1.2", 2) {
		t.Fatal("folder scope should include itself")
	}
	if !inScope(folderScope, "1.2.3", 3) {
		t.Fatal("folder scope should include descendants")
	}
	if inScope(folderScope, "1.22", 4) {
		t.Fatal("folder scope should not match sibling prefix without separator")
	}
}

func TestExcerptsFromRowsRanksQueryMatches(t *testing.T) {
	svc := &Service{}
	page := int32(2)
	rows := []dbfiles.GetFileChunksRow{
		{Ordinal: 0, Content: "unrelated first chunk"},
		{Ordinal: 1, Page: &page, Content: "the budget plan mentions Q3 costs"},
		{Ordinal: 2, Content: "another unrelated chunk"},
	}
	out := svc.excerptsFromRows(rows, "budget Q3", 1)
	if len(out) != 1 {
		t.Fatalf("excerpts length = %d, want 1", len(out))
	}
	text, _ := out[0]["text"].(string)
	if !strings.Contains(text, "budget") {
		t.Fatalf("expected query-matching chunk, got %q", text)
	}
	if out[0]["page"] != 2 {
		t.Fatalf("expected page 2, got %v", out[0]["page"])
	}
}

func TestTurnFromRow(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	scope, _ := json.Marshal(Scope{NodeID: 42, Kind: "file", Name: "notes.txt"})
	citations, _ := json.Marshal([]FileSnapshot{{ID: 42, Name: "notes.txt"}})
	row := chatdb.AiTurn{
		ID:             7,
		ConversationID: 3,
		Ordinal:        1,
		Mode:           "chat",
		Question:       "summarize",
		Scope:          scope,
		Status:         "completed",
		Answer:         "done",
		Results:        []byte("[]"),
		Citations:      citations,
		ToolCalls:      []byte("[]"),
		Usage:          []byte(`{"prompt_tokens":10}`),
		CreatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
	}
	turn := turnFromRow(row)
	if turn.Scope == nil || turn.Scope.NodeID != 42 || turn.Scope.Kind != "file" {
		t.Fatalf("unexpected scope: %+v", turn.Scope)
	}
	if len(turn.Citations) != 1 || turn.Citations[0].ID != 42 {
		t.Fatalf("unexpected citations: %+v", turn.Citations)
	}
	if turn.Usage.PromptTokens != 10 {
		t.Fatalf("unexpected usage: %+v", turn.Usage)
	}
}
