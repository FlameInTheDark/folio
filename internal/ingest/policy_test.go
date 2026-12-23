package ingest

import (
	"testing"

	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
)

func TestAutoReingestEnabled(t *testing.T) {
	on := true
	off := false
	tests := []struct {
		name        string
		adminAI     bool
		adminPolicy bool
		mode        dbfiles.IngestMode
		override    *bool
		user        bool
		want        bool
	}{
		{name: "off by default", adminAI: true, adminPolicy: false, mode: dbfiles.IngestModeAuto, user: true, want: false},
		{name: "requires AI", adminAI: false, adminPolicy: true, mode: dbfiles.IngestModeAuto, user: true, want: false},
		{name: "uses user preference", adminAI: true, adminPolicy: true, mode: dbfiles.IngestModeAuto, user: true, want: true},
		{name: "folder on override", adminAI: true, adminPolicy: true, mode: dbfiles.IngestModeAuto, override: &on, user: false, want: true},
		{name: "folder off override", adminAI: true, adminPolicy: true, mode: dbfiles.IngestModeAuto, override: &off, user: true, want: false},
		{name: "folder off mode", adminAI: true, adminPolicy: true, mode: dbfiles.IngestModeOff, override: &on, user: true, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := AutoReingestEnabled(tc.adminAI, tc.adminPolicy, tc.mode, tc.override, tc.user); got != tc.want {
				t.Fatalf("AutoReingestEnabled() = %v, want %v", got, tc.want)
			}
		})
	}
}
