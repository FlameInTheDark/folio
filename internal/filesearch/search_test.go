package filesearch

import "testing"

func TestRetrievalTermsAndLexicalBoost(t *testing.T) {
	terms := retrievalTerms("What does the README say about Quick Start?")
	want := map[string]bool{"readme": true, "quick": true, "start": true}
	if len(terms) != len(want) {
		t.Fatalf("retrievalTerms() = %v, want keys %v", terms, want)
	}
	for _, term := range terms {
		if !want[term] {
			t.Fatalf("unexpected term %q in %v", term, terms)
		}
	}
	if got := lexicalBoost(terms, "README.md", "## Quick Start\nRun the app."); got <= 0 {
		t.Fatalf("lexicalBoost() = %v, want > 0", got)
	}
	if got := lexicalBoost(terms, "other.txt", "unrelated content"); got != 0 {
		t.Fatalf("lexicalBoost(unrelated) = %v, want 0", got)
	}
}
