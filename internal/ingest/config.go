package ingest

import (
	"encoding/json"
)

const EventFileIngest = "file_ingest"

type ProfileConfig struct {
	ChunkSize         int   `json:"chunk_size"`
	ChunkOverlap      int   `json:"chunk_overlap"`
	VideoFrames       int   `json:"video_frames"`
	VideoAudioSeconds int   `json:"video_audio_seconds"`
	PDFPages          int   `json:"pdf_pages"`
	MaxMediaBytes     int64 `json:"max_media_bytes"`
	MaxTextBytes      int64 `json:"max_text_bytes"`
}

var defaultProfileConfig = ProfileConfig{
	ChunkSize:         1500,
	ChunkOverlap:      200,
	VideoFrames:       4,
	VideoAudioSeconds: 120,
	PDFPages:          10,
	MaxMediaBytes:     50 << 20,
	MaxTextBytes:      2 << 20,
}

func parseProfileConfig(raw []byte) ProfileConfig {
	cfg := defaultProfileConfig
	if len(raw) == 0 {
		return cfg
	}
	var parsed ProfileConfig
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return cfg
	}
	if parsed.ChunkSize > 0 {
		cfg.ChunkSize = parsed.ChunkSize
	}
	if parsed.ChunkOverlap >= 0 {
		cfg.ChunkOverlap = parsed.ChunkOverlap
	}
	if cfg.ChunkOverlap >= cfg.ChunkSize {
		cfg.ChunkOverlap = cfg.ChunkSize / 4
	}
	if parsed.VideoFrames > 0 {
		cfg.VideoFrames = parsed.VideoFrames
	}
	if parsed.VideoAudioSeconds > 0 {
		cfg.VideoAudioSeconds = parsed.VideoAudioSeconds
	}
	if parsed.PDFPages > 0 {
		cfg.PDFPages = parsed.PDFPages
	}
	if parsed.MaxMediaBytes > 0 {
		cfg.MaxMediaBytes = parsed.MaxMediaBytes
	}
	if parsed.MaxTextBytes > 0 {
		cfg.MaxTextBytes = parsed.MaxTextBytes
	}
	return cfg
}

func DefaultProfileConfig() ProfileConfig {
	return defaultProfileConfig
}

func DefaultProfileConfigJSON() []byte {
	raw, _ := json.Marshal(defaultProfileConfig)
	return raw
}
