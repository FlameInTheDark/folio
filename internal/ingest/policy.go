package ingest

import dbfiles "github.com/FlameInTheDark/folio/internal/database/files"

// FolderReingestPolicy contains the effective folder-level update reingest settings.
type FolderReingestPolicy struct {
	Mode             dbfiles.IngestMode
	ReingestOnUpdate *bool
}

// ResolveFolderReingestPolicy merges deepest folder overrides first.
func ResolveFolderReingestPolicy(rows []dbfiles.FolderPolicy) FolderReingestPolicy {
	policy := FolderReingestPolicy{Mode: dbfiles.IngestModeOff}
	modeSet := false
	for _, row := range rows {
		if !modeSet && row.Mode != dbfiles.IngestModeInherit {
			policy.Mode = row.Mode
			modeSet = true
		}
		if policy.ReingestOnUpdate == nil && row.ReingestOnUpdate != nil {
			value := *row.ReingestOnUpdate
			policy.ReingestOnUpdate = &value
		}
	}
	return policy
}

// AutoReingestEnabled resolves whether an updated file should be automatically
// reingested. The administrator toggle is a workspace-level gate; a folder
// override wins over the member preference.
func AutoReingestEnabled(adminAIEnabled, adminReingestOnUpdate bool, mode dbfiles.IngestMode, folderOverride *bool, userEnabled bool) bool {
	if !adminAIEnabled || !adminReingestOnUpdate || mode == dbfiles.IngestModeOff {
		return false
	}
	if folderOverride != nil {
		return *folderOverride
	}
	return userEnabled
}
