package webdav

import "context"

func (e *Entity) featureStatus(ctx context.Context) (webdavEnabled, calendarEnabled bool) {
	if e.admin == nil {
		return false, false
	}
	settings, err := e.admin.GetSettings(ctx)
	if err != nil {
		return false, false
	}
	return settings.WebDAV.Enabled, settings.Calendar.Enabled
}

func (e *Entity) enabled(ctx context.Context) bool {
	webdavEnabled, calendarEnabled := e.featureStatus(ctx)
	return webdavEnabled || calendarEnabled
}
