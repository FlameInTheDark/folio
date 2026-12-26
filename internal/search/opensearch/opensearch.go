package opensearch

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	osclient "github.com/opensearch-project/opensearch-go/v5"
	"github.com/opensearch-project/opensearch-go/v5/opensearchapi"
	"github.com/pkg/errors"

	"github.com/FlameInTheDark/folio/internal/search"
)

const indexMapping = `{
  "settings": {
    "number_of_shards": 1,
    "number_of_replicas": 0
  },
  "mappings": {
    "properties": {
      "file_id": {"type": "long"},
      "owner_id": {"type": "long"},
      "path": {"type": "keyword"},
      "name": {
        "type": "text",
        "fields": {
          "keyword": {"type": "keyword", "ignore_above": 512}
        }
      },
      "file_type": {"type": "keyword"},
      "extension": {"type": "keyword"},
      "mime_type": {"type": "keyword"},
      "size_bytes": {"type": "long"},
      "uploaded_at": {"type": "date"},
      "description": {"type": "text"},
      "content": {"type": "text"}
    }
  }
}`

type Config struct {
	URL                string
	Index              string
	Username           string
	Password           string
	InsecureSkipVerify bool
}

type Engine struct {
	client *opensearchapi.Client
	index  string
}

func New(ctx context.Context, cfg Config) (*Engine, error) {
	addresses := make([]string, 0, 1)
	for _, address := range strings.Split(cfg.URL, ",") {
		if address = strings.TrimSpace(address); address != "" {
			addresses = append(addresses, address)
		}
	}
	if len(addresses) == 0 {
		return nil, errors.New("opensearch URL is empty")
	}
	index := strings.TrimSpace(cfg.Index)
	if index == "" {
		index = "files"
	}

	client, err := opensearchapi.NewClient(opensearchapi.Config{
		Client: osclient.Config{
			Addresses:          addresses,
			Username:           cfg.Username,
			Password:           cfg.Password,
			InsecureSkipVerify: cfg.InsecureSkipVerify,
			RequestTimeout:     15 * time.Second,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to create opensearch client")
	}

	engine := &Engine{client: client, index: index}
	if err := engine.waitReady(ctx); err != nil {
		_ = client.Close()
		return nil, err
	}
	if err := engine.EnsureIndex(ctx); err != nil {
		_ = client.Close()
		return nil, err
	}
	return engine, nil
}

func (e *Engine) waitReady(ctx context.Context) error {
	deadline := time.Now().Add(120 * time.Second)
	var lastErr error
	for {
		if _, err := e.client.Info(ctx, &opensearchapi.InfoReq{}); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			return errors.Wrap(lastErr, "opensearch is unreachable")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (e *Engine) EnsureIndex(ctx context.Context) error {
	resp, err := e.client.Indices.Exists(ctx, &opensearchapi.IndicesExistsReq{Indices: []string{e.index}})
	if err == nil {
		// Existing indices get the description field added without recreating data.
		_, _ = e.client.Indices.PutMapping(ctx, &opensearchapi.IndicesPutMappingReq{
			Indices:    []string{e.index},
			BodyReader: strings.NewReader(`{"properties":{"description":{"type":"text"}}}`),
		})
		return nil
	}
	if resp == nil || resp.StatusCode != http.StatusNotFound {
		return errors.Wrap(err, "unable to check search index")
	}
	if _, err := e.client.Indices.Create(ctx, opensearchapi.IndicesCreateReq{
		Index:      e.index,
		BodyReader: strings.NewReader(indexMapping),
	}); err != nil {
		return errors.Wrap(err, "unable to create search index")
	}
	return nil
}

func (e *Engine) Index(ctx context.Context, doc search.Document) error {
	body, err := json.Marshal(doc)
	if err != nil {
		return errors.Wrap(err, "unable to encode search document")
	}
	if _, err := e.client.Doc.Index(ctx, opensearchapi.IndexReq{
		Index:  e.index,
		ID:     strconv.FormatInt(doc.FileID, 10),
		Body:   bytes.NewReader(body),
		Params: &opensearchapi.IndexParams{Refresh: opensearchapi.RefreshFalse},
	}); err != nil {
		return errors.Wrap(err, "unable to index file document")
	}
	return nil
}

func (e *Engine) Delete(ctx context.Context, fileID int64) error {
	resp, err := e.client.Doc.Delete(ctx, opensearchapi.DeleteReq{
		Index:  e.index,
		ID:     strconv.FormatInt(fileID, 10),
		Params: &opensearchapi.DeleteParams{Refresh: opensearchapi.RefreshFalse},
	})
	if err != nil {
		if resp != nil && resp.Inspect().Response != nil && resp.Inspect().Response.StatusCode == http.StatusNotFound {
			return nil
		}
		if strings.Contains(err.Error(), "not_found") || strings.Contains(err.Error(), "404") {
			return nil
		}
		return errors.Wrap(err, "unable to delete file document")
	}
	return nil
}

func (e *Engine) Search(ctx context.Context, query search.Query) (search.Result, error) {
	limit := query.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	offset := max(query.Offset, 0)
	text := strings.TrimSpace(query.Text)

	filters := make([]any, 0, 8)
	filters = append(filters, map[string]any{
		"term": map[string]any{"owner_id": query.Filter.OwnerID},
	})
	if query.Filter.PathPrefix != "" {
		filters = append(filters, map[string]any{
			"prefix": map[string]any{"path": query.Filter.PathPrefix},
		})
	}
	if query.Filter.FileType != "" {
		filters = append(filters, map[string]any{
			"term": map[string]any{"file_type": strings.ToLower(query.Filter.FileType)},
		})
	}
	if query.Filter.Extension != "" {
		filters = append(filters, map[string]any{
			"term": map[string]any{"extension": strings.ToLower(strings.TrimPrefix(query.Filter.Extension, "."))},
		})
	}
	if query.Filter.MimeType != "" {
		filters = append(filters, map[string]any{
			"term": map[string]any{"mime_type": strings.ToLower(query.Filter.MimeType)},
		})
	}
	sizeRange := map[string]any{}
	if query.Filter.MinSize != nil {
		sizeRange["gte"] = *query.Filter.MinSize
	}
	if query.Filter.MaxSize != nil {
		sizeRange["lte"] = *query.Filter.MaxSize
	}
	if len(sizeRange) > 0 {
		filters = append(filters, map[string]any{"range": map[string]any{"size_bytes": sizeRange}})
	}
	dateRange := map[string]any{}
	if query.Filter.UploadedAfter != nil {
		dateRange["gte"] = query.Filter.UploadedAfter.UTC().Format(time.RFC3339)
	}
	if query.Filter.UploadedBefore != nil {
		dateRange["lte"] = query.Filter.UploadedBefore.UTC().Format(time.RFC3339)
	}
	if len(dateRange) > 0 {
		filters = append(filters, map[string]any{"range": map[string]any{"uploaded_at": dateRange}})
	}

	boolQuery := map[string]any{"filter": filters}
	if text != "" {
		should := []any{
			map[string]any{
				"multi_match": map[string]any{
					"query":  text,
					"fields": []string{"name^3", "description^2", "content"},
					"type":   "best_fields",
				},
			},
			map[string]any{
				"multi_match": map[string]any{
					"query":  text,
					"fields": []string{"description", "content"},
					"type":   "phrase_prefix",
				},
			},
		}
		terms := strings.Fields(strings.ToLower(text))
		if len(terms) > 0 {
			nameClauses := make([]any, 0, len(terms))
			for _, term := range terms {
				nameClauses = append(nameClauses, map[string]any{
					"wildcard": map[string]any{
						"name.keyword": map[string]any{
							"value":            wildcardContains(term),
							"case_insensitive": true,
							"boost":            2.0,
						},
					},
				})
			}
			should = append(should, map[string]any{
				"bool": map[string]any{"must": nameClauses},
			})
		}
		boolQuery["must"] = []any{
			map[string]any{
				"bool": map[string]any{
					"should":               should,
					"minimum_should_match": 1,
				},
			},
		}
	}

	sortField := string(query.Sort)
	order := "desc"
	if query.Order == search.SortAsc {
		order = "asc"
	}
	if sortField == "" {
		if text != "" {
			sortField = string(search.SortRelevance)
		} else {
			sortField = string(search.SortUploadedAt)
		}
	}
	var sort []any
	switch sortField {
	case string(search.SortRelevance):
		sort = []any{
			map[string]any{"_score": map[string]any{"order": order}},
			map[string]any{"uploaded_at": "desc"},
		}
	case string(search.SortName):
		sort = []any{
			map[string]any{"name.keyword": map[string]any{"order": order}},
			map[string]any{"file_id": "asc"},
		}
	case string(search.SortSize):
		sort = []any{
			map[string]any{"size_bytes": map[string]any{"order": order}},
			map[string]any{"file_id": "asc"},
		}
	case string(search.SortUploadedAt):
		sort = []any{
			map[string]any{"uploaded_at": map[string]any{"order": order}},
			map[string]any{"file_id": "asc"},
		}
	case string(search.SortFileType):
		sort = []any{
			map[string]any{"file_type": map[string]any{"order": order}},
			map[string]any{"file_id": "asc"},
		}
	case string(search.SortExtension):
		sort = []any{
			map[string]any{"extension": map[string]any{"order": order}},
			map[string]any{"file_id": "asc"},
		}
	default:
		return search.Result{}, errors.Errorf("unsupported sort field %q", sortField)
	}

	requestBody := map[string]any{
		"query":            map[string]any{"bool": boolQuery},
		"from":             offset,
		"size":             limit,
		"track_total_hits": true,
		"sort":             sort,
		"_source": map[string]any{
			"excludes": []string{"content"},
		},
	}
	encoded, err := json.Marshal(requestBody)
	if err != nil {
		return search.Result{}, errors.Wrap(err, "unable to encode search query")
	}

	resp, err := e.client.Search(ctx, &opensearchapi.SearchReq{
		Indices:    []string{e.index},
		BodyReader: bytes.NewReader(encoded),
	})
	if err != nil {
		return search.Result{}, errors.Wrap(err, "unable to search files")
	}

	result := search.Result{
		Hits:   make([]search.Hit, 0, len(resp.Hits.Hits)),
		TookMS: resp.Took,
	}
	if resp.Hits.Total != nil {
		if total, err := resp.Hits.Total.TotalHits(); err == nil {
			result.Total = total.Value
		} else if total, err := resp.Hits.Total.Int64(); err == nil {
			result.Total = total
		}
	}
	for _, rawHit := range resp.Hits.Hits {
		if len(rawHit.Source) == 0 {
			continue
		}
		var doc search.Document
		if err := json.Unmarshal(rawHit.Source, &doc); err != nil {
			return search.Result{}, errors.Wrap(err, "unable to decode search hit")
		}
		score := 0.0
		if rawHit.Score != nil {
			score = *rawHit.Score
		}
		result.Hits = append(result.Hits, search.Hit{Document: doc, Score: score})
	}
	return result, nil
}

func (e *Engine) Close() error {
	return e.client.Close()
}

func wildcardContains(value string) string {
	var b strings.Builder
	b.WriteByte('*')
	for _, r := range value {
		if r == '*' || r == '?' || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('*')
	return b.String()
}
