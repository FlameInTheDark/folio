package storage

type ObjectItem struct {
	Key  string
	Size int64
}

type ObjectMeta struct {
	Key      string
	Size     int64
	MimeType string
	SHA256   string
}
