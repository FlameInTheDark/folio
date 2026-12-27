package files

import (
	"net/http"
	"path/filepath"
	"strings"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/drive"
	"github.com/FlameInTheDark/folio/internal/search"
	"github.com/gofiber/fiber/v3"
)

func cleanName(n string) (string, error) {
	return drive.CleanName(n)
}

func idParam(c fiber.Ctx) (int64, error) {
	return api.PathID(c, "id")
}

func writeDriveError(c fiber.Ctx, err error) error {
	status := drive.StatusOf(err)
	if status == http.StatusOK {
		status = http.StatusInternalServerError
	}
	message := err.Error()
	if message == "" {
		message = http.StatusText(status)
	}
	return api.Error(c, status, message)
}

func textFileMIME(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown":
		return "text/markdown"
	case ".json":
		return "application/json"
	case ".xml":
		return "application/xml"
	case ".yaml", ".yml":
		return "application/yaml"
	case ".html", ".htm":
		return "text/html"
	case ".css":
		return "text/css"
	case ".csv":
		return "text/csv"
	case ".tsv":
		return "text/tab-separated-values"
	default:
		return "text/plain"
	}
}

func isEditableTextFile(mimeType, name string) bool {
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	if index := strings.IndexByte(mimeType, ';'); index >= 0 {
		mimeType = strings.TrimSpace(mimeType[:index])
	}
	if strings.HasPrefix(mimeType, "text/") || mimeType == "application/json" ||
		mimeType == "application/xml" || mimeType == "application/yaml" || mimeType == "application/x-yaml" {
		return true
	}
	ext := search.Extension(name)
	switch ext {
	case "txt", "md", "markdown", "csv", "tsv", "json", "log", "yaml", "yml", "xml", "html", "htm",
		"css", "js", "ts", "tsx", "jsx", "go", "py", "rs", "java", "sql", "toml", "ini", "conf":
		return true
	}
	return false
}
