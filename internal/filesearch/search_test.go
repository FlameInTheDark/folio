package filesearch

import (
	"context"
	"errors"
	"testing"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/cache/cachetest"
	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/FlameInTheDark/folio/internal/vector"
)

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
	if got := lexicalBoost(nil, "README.md", "content"); got != 0 {
		t.Fatalf("lexicalBoost(no terms) = %v, want 0", got)
	}
}

func TestRetrievalTermsDeduplicatesAndDropsShortWords(t *testing.T) {
	terms := retrievalTerms("Go go a B c C -- go lang")
	want := []string{"go", "lang"}
	if len(terms) != len(want) {
		t.Fatalf("retrievalTerms() = %v, want %v", terms, want)
	}
	for i := range want {
		if terms[i] != want[i] {
			t.Fatalf("retrievalTerms() = %v, want %v", terms, want)
		}
	}
}

func TestRequestCacheHashSensitivity(t *testing.T) {
	folderID := int64(3)
	fileID := int64(9)
	base := Request{
		Query:    "report",
		Limit:    10,
		FolderID: &folderID,
		FileID:   &fileID,
		Reference: &ReferenceFile{
			Name:     "notes.txt",
			MimeType: "text/plain",
			Data:     []byte("payload"),
		},
	}
	baseHash := requestCacheHash(base)
	if baseHash == "" || baseHash != requestCacheHash(base) {
		t.Fatal("requestCacheHash should be deterministic")
	}
	otherFolder, otherFile := int64(4), int64(10)
	mutations := map[string]Request{
		"query":  {Query: "different", Limit: 10, FolderID: &folderID, FileID: &fileID, Reference: base.Reference},
		"limit":  {Query: "report", Limit: 11, FolderID: &folderID, FileID: &fileID, Reference: base.Reference},
		"folder": {Query: "report", Limit: 10, FolderID: &otherFolder, FileID: &fileID, Reference: base.Reference},
		"file":   {Query: "report", Limit: 10, FolderID: &folderID, FileID: &otherFile, Reference: base.Reference},
		"reference name": {Query: "report", Limit: 10, FolderID: &folderID, FileID: &fileID, Reference: &ReferenceFile{
			Name: "other.txt", MimeType: "text/plain", Data: []byte("payload"),
		}},
		"reference mime": {Query: "report", Limit: 10, FolderID: &folderID, FileID: &fileID, Reference: &ReferenceFile{
			Name: "notes.txt", MimeType: "text/markdown", Data: []byte("payload"),
		}},
		"reference data": {Query: "report", Limit: 10, FolderID: &folderID, FileID: &fileID, Reference: &ReferenceFile{
			Name: "notes.txt", MimeType: "text/plain", Data: []byte("different"),
		}},
		"no reference": {Query: "report", Limit: 10, FolderID: &folderID, FileID: &fileID},
		"no folder":    {Query: "report", Limit: 10, FileID: &fileID, Reference: base.Reference},
	}
	for name, req := range mutations {
		if got := requestCacheHash(req); got == baseHash {
			t.Errorf("%s change did not affect hash", name)
		}
	}
}

func TestContainsInt64(t *testing.T) {
	values := []int64{1, 2, 3}
	if !containsInt64(values, 2) {
		t.Fatal("expected 2 to be found")
	}
	if containsInt64(values, 4) {
		t.Fatal("expected 4 not to be found")
	}
	if containsInt64(nil, 1) {
		t.Fatal("nil slice should not contain values")
	}
}

type countingEmbedder struct {
	calls int
	err   error
}

func (e *countingEmbedder) Embed(_ context.Context, inputs []llm.EmbedInput) ([][]float32, error) {
	e.calls++
	if e.err != nil {
		return nil, e.err
	}
	out := make([][]float32, len(inputs))
	for i := range out {
		out[i] = []float32{1, 2, 3}
	}
	return out, nil
}

type fakeVectors struct {
	queryCalls int
	err        error
	results    []vector.QueryResult
}

func (f *fakeVectors) Upsert(context.Context, []vector.Points) error { return nil }
func (f *fakeVectors) Delete(context.Context, int64, int64) error    { return nil }
func (f *fakeVectors) Query(context.Context, vector.Query) ([]vector.QueryResult, error) {
	f.queryCalls++
	return f.results, f.err
}

func TestEmbedInputsCachesByModelAndInput(t *testing.T) {
	ctx := context.Background()
	service := &Service{embeddingModel: "model-a", embeddingDims: 3}
	embedder := &countingEmbedder{}
	input := []llm.EmbedInput{{Text: "hello"}}

	vectors, err := service.embedInputs(ctx, embedder, input)
	if err != nil || len(vectors) != 1 || embedder.calls != 1 {
		t.Fatalf("uncached embedInputs = %v, %v calls = %d", vectors, err, embedder.calls)
	}
	if _, err := service.embedInputs(ctx, embedder, input); err != nil || embedder.calls != 2 {
		t.Fatalf("nil cache calls = %d, want 2", embedder.calls)
	}

	service.SetCache(cache.NewWithClient(cachetest.NewMemory()))
	if _, err := service.embedInputs(ctx, embedder, input); err != nil || embedder.calls != 3 {
		t.Fatalf("first cached embedInputs calls = %d, want 3", embedder.calls)
	}
	if _, err := service.embedInputs(ctx, embedder, input); err != nil || embedder.calls != 3 {
		t.Fatalf("second cached embedInputs calls = %d, want 3", embedder.calls)
	}
	if _, err := service.embedInputs(ctx, embedder, []llm.EmbedInput{{Text: "other"}}); err != nil || embedder.calls != 4 {
		t.Fatalf("different input calls = %d, want 4", embedder.calls)
	}
	service.SetEmbeddingConfig("model-b", 3)
	if _, err := service.embedInputs(ctx, embedder, input); err != nil || embedder.calls != 5 {
		t.Fatalf("different model calls = %d, want 5", embedder.calls)
	}
	service.SetEmbeddingConfig("model-b", 4)
	if _, err := service.embedInputs(ctx, embedder, input); err != nil || embedder.calls != 6 {
		t.Fatalf("different dimensions calls = %d, want 6", embedder.calls)
	}

	// Embedder errors must not be cached.
	failing := &countingEmbedder{err: errors.New("embed failed")}
	service2 := &Service{cache: cache.NewWithClient(cachetest.NewMemory())}
	if _, err := service2.embedInputs(ctx, failing, input); err == nil {
		t.Fatal("expected embed error")
	}
	if _, err := service2.embedInputs(ctx, failing, input); err == nil || failing.calls != 2 {
		t.Fatalf("failing embedder calls = %d, want 2", failing.calls)
	}
}

func TestServiceConfigurationAndAvailability(t *testing.T) {
	if (*Service)(nil).Available() {
		t.Fatal("nil service should not be available")
	}
	embedder := &countingEmbedder{}
	vectors := &fakeVectors{}
	service := New(nil, embedder, vectors, -1, 2)
	if service.minScore != 0 || service.scoreRatio != 0.94 {
		t.Fatalf("threshold defaults not applied: min=%v ratio=%v", service.minScore, service.scoreRatio)
	}
	if !service.Available() {
		t.Fatal("configured service should be available")
	}
	service.SetThresholds(-2, 0)
	if service.minScore != 0 || service.scoreRatio != 0.94 {
		t.Fatalf("SetThresholds did not clamp: min=%v ratio=%v", service.minScore, service.scoreRatio)
	}
	service.SetThresholds(0.5, 0.8)
	service.SetEnabled(false)
	if service.Available() {
		t.Fatal("disabled service should not be available")
	}
	service.SetEnabled(true)
	service.SetEmbedding(nil)
	if service.Available() {
		t.Fatal("service without embedder should not be available")
	}
	service.SetEmbedding(embedder)
	service.SetProcessMedia(false)
	if _, _, _, _, enabled, processMedia := service.runtimeConfig(); !enabled || processMedia {
		t.Fatalf("runtimeConfig = enabled %v processMedia %v", enabled, processMedia)
	}
	service.SetCache(nil)
	if _, err := service.Search(context.Background(), Request{UserID: 1, Query: "hello"}); err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if _, err := (*Service)(nil).Search(context.Background(), Request{}); !errors.Is(err, ErrAIUnavailable) {
		t.Fatalf("nil Search error = %v, want ErrAIUnavailable", err)
	}
	if _, err := (*Service)(nil).Retrieve(context.Background(), Request{}); !errors.Is(err, ErrAIUnavailable) {
		t.Fatalf("nil Retrieve error = %v, want ErrAIUnavailable", err)
	}
}

func TestSearchAndRetrieveCachingUseIndexVersion(t *testing.T) {
	ctx := context.Background()
	cacheStore := cache.NewWithClient(cachetest.NewMemory())
	embedder := &countingEmbedder{}
	vectors := &fakeVectors{}
	service := New(nil, embedder, vectors, 0, 0)
	service.SetCache(cacheStore)
	req := Request{UserID: 7, Query: "hello", Limit: 5}

	if _, err := service.Search(ctx, req); err != nil {
		t.Fatalf("first Search() error = %v", err)
	}
	if vectors.queryCalls != 1 {
		t.Fatalf("vector queries = %d, want 1", vectors.queryCalls)
	}
	if _, err := service.Search(ctx, req); err != nil {
		t.Fatalf("second Search() error = %v", err)
	}
	if vectors.queryCalls != 1 {
		t.Fatalf("cached Search() queried vectors again: calls = %d", vectors.queryCalls)
	}
	cacheStore.Bump(ctx, cache.SearchIndexVersionKey)
	if _, err := service.Search(ctx, req); err != nil {
		t.Fatalf("Search() after version bump error = %v", err)
	}
	if vectors.queryCalls != 2 {
		t.Fatalf("Search() after version bump queries = %d, want 2", vectors.queryCalls)
	}

	if _, err := service.Retrieve(ctx, req); err != nil {
		t.Fatalf("first Retrieve() error = %v", err)
	}
	if vectors.queryCalls != 3 {
		t.Fatalf("Retrieve() queries = %d, want 3", vectors.queryCalls)
	}
	if _, err := service.Retrieve(ctx, req); err != nil {
		t.Fatalf("second Retrieve() error = %v", err)
	}
	if vectors.queryCalls != 3 {
		t.Fatalf("cached Retrieve() queried vectors again: calls = %d", vectors.queryCalls)
	}
	cacheStore.Bump(ctx, cache.SearchIndexVersionKey)
	if _, err := service.Retrieve(ctx, req); err != nil {
		t.Fatalf("Retrieve() after version bump error = %v", err)
	}
	if vectors.queryCalls != 4 {
		t.Fatalf("Retrieve() after version bump queries = %d, want 4", vectors.queryCalls)
	}
}

func TestSearchReturnsErrors(t *testing.T) {
	ctx := context.Background()
	embedder := &countingEmbedder{}
	vectors := &fakeVectors{}
	service := New(nil, embedder, vectors, 0, 0)
	if _, err := service.Search(ctx, Request{UserID: 1, Query: "   "}); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("empty query error = %v, want ErrBadRequest", err)
	}
	service.SetEnabled(false)
	if _, err := service.Search(ctx, Request{UserID: 1, Query: "hello"}); !errors.Is(err, ErrAIUnavailable) {
		t.Fatalf("disabled Search error = %v, want ErrAIUnavailable", err)
	}
	service.SetEnabled(true)
	vectors.err = errors.New("vector failed")
	if _, err := service.Search(ctx, Request{UserID: 1, Query: "hello"}); !errors.Is(err, ErrUnableToSearch) {
		t.Fatalf("vector Search error = %v, want ErrUnableToSearch", err)
	}
	if _, err := service.Retrieve(ctx, Request{UserID: 1, Query: ""}); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("empty Retrieve error = %v, want ErrBadRequest", err)
	}
}
