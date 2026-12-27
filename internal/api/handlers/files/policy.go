package files

import (
	"context"
	"errors"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/drive"
)

type Policy = drive.Policy

func (e *Entity) policyFor(ctx context.Context, f *files.Queries, folderID int64) (Policy, error) {
	return drive.PolicyFor(ctx, f, folderID)
}

func allowPolicy(p Policy, size int64, mimeType string) error {
	if err := p.CheckSize(size); err != nil {
		return errors.New(ErrTooLarge)
	}
	if err := p.CheckMime(mimeType); err != nil {
		return errors.New(ErrMimeNotAllowed)
	}
	return nil
}
