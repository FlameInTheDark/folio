package files

import (
	"context"
	"fmt"
	"log/slog"

	storageusage "github.com/FlameInTheDark/folio/internal/database/storageeusage"
	"github.com/FlameInTheDark/folio/internal/notifications"
)

func (e *Entity) checkStorageAlert(ctx context.Context, ownerID int64) {
	if e.notifier == nil || ownerID == 0 {
		return
	}
	usage, err := storageusage.New(e.pool).GetUserStorageUsage(ctx, ownerID)
	if err != nil {
		return
	}
	quota := int64(0)
	if usage.QuotaBytes != nil && *usage.QuotaBytes > 0 {
		quota = *usage.QuotaBytes
	} else if e.admin != nil {
		if settings, err := e.admin.GetSettings(ctx); err == nil {
			quota = settings.Storage.DefaultQuotaBytes
		}
	}
	if quota <= 0 || usage.UsedBytes+usage.ReservedBytes <= quota*9/10 {
		return
	}
	_, _, err = e.notifier.Create(ctx, notifications.Input{
		UserID:   ownerID,
		Type:     "storage_almost_full",
		Category: "storage",
		Title:    "Storage almost full",
		Body:     "You have used over 90% of your storage.",
		Dedupe:   fmt.Sprintf("storage_alert:%d", ownerID),
		Data:     notifications.TargetData("storage", ownerID, nil),
	})
	if err != nil {
		slog.Warn("unable to create storage notification", slog.Int64("user_id", ownerID), slog.String("error", err.Error()))
	}
}
