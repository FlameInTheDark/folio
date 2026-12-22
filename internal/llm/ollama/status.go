package ollama

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/ollama/ollama/api"
	"github.com/pkg/errors"
)

// CheckChatModel reports whether a model is available on the Ollama server and
// returns its advertised capabilities. It does not require the embedding model
// to be available.
func CheckChatModel(ctx context.Context, host, modelName string) (bool, []string, error) {
	ou, err := url.Parse(host)
	if err != nil {
		return false, nil, errors.Wrap(err, "unable to parse ollama url")
	}
	client := api.NewClient(ou, &http.Client{Timeout: 10 * time.Second})
	listCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	resp, err := client.List(listCtx)
	if err != nil {
		return false, nil, errors.Wrap(err, "unable to connect to ollama")
	}
	for _, m := range resp.Models {
		if m.Model != modelName && m.Name != modelName {
			continue
		}
		caps := make([]string, 0, len(m.Capabilities))
		for _, capability := range m.Capabilities {
			caps = append(caps, capability.String())
		}
		return true, caps, nil
	}
	return false, nil, nil
}
