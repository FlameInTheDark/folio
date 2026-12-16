package tree

import (
	"strconv"
	"strings"
)

func Child(parent string, id int64) string { return parent + "." + strconv.FormatInt(id, 10) }

func Parent(path string) string {
	i := strings.LastIndexByte(path, '.')
	if i < 0 {
		return ""
	}
	return path[:i]
}

// IsSelfOrDescendant reports whether path is ancestor itself or lies under it.
func IsSelfOrDescendant(path, ancestor string) bool {
	return path == ancestor || strings.HasPrefix(path, ancestor+".")
}

// IDs returns the ancestor ids in order, ending with the node's own id.
func IDs(path string) ([]int64, error) {
	parts := strings.Split(path, ".")
	ids := make([]int64, len(parts))
	for i, p := range parts {
		v, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return nil, err
		}
		ids[i] = v
	}
	return ids, nil
}
