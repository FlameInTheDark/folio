package files

import (
	"context"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/ingest"
)

func (e *Entity) autoReingestOnUpdateWithPolicy(ctx context.Context, f *files.Queries, ownerID int64, pol Policy) bool {
	if e.admin == nil || pol.Mode == files.IngestModeOff {
		return false
	}
	settings, err := e.admin.GetSettings(ctx)
	if err != nil || !settings.AI.Enabled || !settings.AI.ReingestOnUpdate {
		return false
	}
	userEnabled := false
	if pol.ReingestOnUpdate == nil {
		if enabled, err := f.GetUserReingestOnUpdate(ctx, ownerID); err == nil {
			userEnabled = enabled
		}
	}
	return ingest.AutoReingestEnabled(settings.AI.Enabled, settings.AI.ReingestOnUpdate, pol.Mode, pol.ReingestOnUpdate, userEnabled)
}

func (e *Entity) autoReingestOnUpdate(ctx context.Context, f *files.Queries, ownerID, parentID int64) bool {
	pol, err := e.policyFor(ctx, f, parentID)
	if err != nil {
		return false
	}
	return e.autoReingestOnUpdateWithPolicy(ctx, f, ownerID, pol)
}
