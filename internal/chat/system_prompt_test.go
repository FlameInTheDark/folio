package chatservice

import (
	"strings"
	"testing"
)

func TestSystemPromptTemplate(t *testing.T) {
	svc := &Service{}
	scoped := svc.systemPrompt(&PreparedChat{scope: &Scope{NodeID: 42, Kind: "file", Name: "notes.txt"}}, "Selected file: notes (id 42)")
	for _, needle := range []string{
		"Folio AI",
		"folio://breadcrumb/ID",
		"folio://folder/ID",
		"folio://file/ID",
		"folio://event/ID",
		"event_link",
		"list_starred (no query = all)",
		"list_recent_files (no query = all)",
		"<scope_data>",
		"notes.txt",
		"Selected file: notes (id 42)",
	} {
		if !strings.Contains(scoped, needle) {
			t.Fatalf("system prompt missing %q:\n%s", needle, scoped)
		}
	}
	if strings.Contains(scoped, "{{") || strings.Contains(scoped, "}}") {
		t.Fatalf("system prompt still contains template markers:\n%s", scoped)
	}
	unscoped := svc.systemPrompt(&PreparedChat{}, "")
	if !strings.Contains(unscoped, "Scope: all files the user can access.") {
		t.Fatalf("unscoped prompt missing fallback scope rule:\n%s", unscoped)
	}
}
