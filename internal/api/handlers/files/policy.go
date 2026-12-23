package files

import (
	"context"
	"errors"
	"strings"

	"github.com/FlameInTheDark/folio/internal/database/files"
)

type Policy struct {
	Mode                 files.IngestMode
	ProfileID            int64
	RetentionDays        int32
	MaxFileSize          int64
	AllowedMimes         []string
	GenerateDescriptions *bool
	ReingestOnUpdate     *bool
}

func mergePolicy(rows []files.FolderPolicy) Policy {
	// ListPolicyChain returns deepest ancestors first; the first defined value wins.
	p := Policy{Mode: files.IngestModeInherit}
	modeSet := false
	for _, r := range rows {
		if !modeSet && r.Mode != files.IngestModeInherit {
			p.Mode = r.Mode
			modeSet = true
		}
		if p.ProfileID == 0 && r.IngestProfileID != nil {
			p.ProfileID = *r.IngestProfileID
		}
		if p.RetentionDays == 0 && r.RetentionDays != nil {
			p.RetentionDays = *r.RetentionDays
		}
		if p.MaxFileSize == 0 && r.MaxFileSize != nil {
			p.MaxFileSize = *r.MaxFileSize
		}
		if p.AllowedMimes == nil && r.AllowedMimes != nil {
			p.AllowedMimes = r.AllowedMimes
		}
		if p.GenerateDescriptions == nil && r.GenerateDescriptions != nil {
			value := *r.GenerateDescriptions
			p.GenerateDescriptions = &value
		}
		if p.ReingestOnUpdate == nil && r.ReingestOnUpdate != nil {
			value := *r.ReingestOnUpdate
			p.ReingestOnUpdate = &value
		}
	}
	if p.Mode == files.IngestModeInherit {
		p.Mode = files.IngestModeOff
	}
	return p
}

func (e *Entity) policyFor(ctx context.Context, f *files.Queries, folderID int64) (Policy, error) {
	rows, err := f.ListPolicyChain(ctx, folderID)
	if err != nil {
		return Policy{}, err
	}
	return mergePolicy(rows), nil
}

func (p Policy) Allow(size int64, mimeType string) error {
	if p.MaxFileSize > 0 && size > p.MaxFileSize {
		return errors.New(ErrTooLarge)
	}
	if len(p.AllowedMimes) > 0 && !mimeAllowed(p.AllowedMimes, mimeType) {
		return errors.New(ErrMimeNotAllowed)
	}
	return nil
}

func mimeAllowed(patterns []string, m string) bool {
	for _, p := range patterns {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == m || p == "*/*" {
			return true
		}
		if strings.HasSuffix(p, "/*") && strings.HasPrefix(m, strings.TrimSuffix(p, "*")) {
			return true
		}
	}
	return false
}
