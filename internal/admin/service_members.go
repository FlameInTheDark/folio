package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	admindb "github.com/FlameInTheDark/folio/internal/database/admin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func memberView(id int64, name, email string, systemAdmin bool, disabledAt pgtype.Timestamptz, createdAt pgtype.Timestamptz, used, reserved int64, quota *int64) MemberView {
	return MemberView{
		ID: id, Name: name, Email: email, SystemAdmin: systemAdmin, Disabled: disabledAt.Valid,
		DisabledAt: timePtr(disabledAt), CreatedAt: createdAt.Time, UsedBytes: used,
		ReservedBytes: reserved, QuotaBytes: quota,
	}
}

func (s *Service) ListMembers(ctx context.Context) ([]MemberView, error) {
	rows, err := s.q.ListMembers(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]MemberView, 0, len(rows))
	for _, row := range rows {
		items = append(items, memberView(row.ID, row.Name, row.Email, row.SystemAdmin, row.DisabledAt, row.CreatedAt, row.UsedBytes, row.ReservedBytes, row.QuotaBytes))
	}
	return items, nil
}

func (s *Service) GetMember(ctx context.Context, id int64) (MemberView, error) {
	row, err := s.q.GetMember(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MemberView{}, ErrNotFound
		}
		return MemberView{}, err
	}
	return memberView(row.ID, row.Name, row.Email, row.SystemAdmin, row.DisabledAt, row.CreatedAt, row.UsedBytes, row.ReservedBytes, row.QuotaBytes), nil
}

func uuidString(u pgtype.UUID) string {
	if !u.Valid {
		return ""
	}
	return fmt.Sprintf("%x-%x-%x-%x-%x", u.Bytes[0:4], u.Bytes[4:6], u.Bytes[6:8], u.Bytes[8:10], u.Bytes[10:16])
}

func (s *Service) UpdateMember(ctx context.Context, actorID, targetID int64, systemAdmin, disabled *bool) (MemberUpdateResult, error) {
	var result MemberUpdateResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := admindb.New(tx)
		if err := q.LockAdminMembers(ctx); err != nil {
			return err
		}
		target, err := q.GetMember(ctx, targetID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		nextAdmin := target.SystemAdmin
		if systemAdmin != nil {
			nextAdmin = *systemAdmin
		}
		nextDisabled := target.DisabledAt.Valid
		if disabled != nil {
			nextDisabled = *disabled
		}
		wasActiveAdmin := target.SystemAdmin && !target.DisabledAt.Valid
		willActiveAdmin := nextAdmin && !nextDisabled
		if wasActiveAdmin && !willActiveAdmin {
			count, err := q.CountActiveSystemAdmins(ctx)
			if err != nil {
				return err
			}
			if count <= 1 {
				return ErrLastAdmin
			}
		}
		var updated admindb.User
		if systemAdmin != nil && nextAdmin != target.SystemAdmin {
			updated, err = q.SetUserSystemAdmin(ctx, admindb.SetUserSystemAdminParams{SystemAdmin: nextAdmin, ID: targetID})
			if err != nil {
				return err
			}
		} else {
			updated, err = q.SetUserSystemAdmin(ctx, admindb.SetUserSystemAdminParams{SystemAdmin: target.SystemAdmin, ID: targetID})
			if err != nil {
				return err
			}
		}
		if disabled != nil && nextDisabled != target.DisabledAt.Valid {
			updated, err = q.SetUserDisabledAt(ctx, admindb.SetUserDisabledAtParams{Disabled: nextDisabled, ID: targetID})
			if err != nil {
				return err
			}
		}
		member, err := q.GetMember(ctx, targetID)
		if err != nil {
			return err
		}
		result.Member = memberView(member.ID, member.Name, member.Email, member.SystemAdmin, member.DisabledAt, member.CreatedAt, member.UsedBytes, member.ReservedBytes, member.QuotaBytes)
		result.KratosID = uuidString(updated.KratosID)
		result.NowDisabled = nextDisabled && !target.DisabledAt.Valid
		result.NowActive = !nextDisabled && target.DisabledAt.Valid
		metadata := map[string]any{}
		if systemAdmin != nil && nextAdmin != target.SystemAdmin {
			metadata["system_admin"] = nextAdmin
		}
		if disabled != nil && nextDisabled != target.DisabledAt.Valid {
			metadata["disabled"] = nextDisabled
		}
		return s.auditWith(ctx, q, actorID, "member.updated", "member", fmt.Sprintf("%d", targetID), metadata)
	})
	if err == nil {
		s.InvalidateAuthCache(ctx)
	}
	return result, err
}

func (s *Service) GetMemberKratosID(ctx context.Context, id int64) (string, error) {
	row, err := s.q.GetMember(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	kratosID, err := s.q.GetUserByEmail(ctx, row.Email)
	if err != nil {
		return "", err
	}
	return uuidString(kratosID.KratosID), nil
}

func (s *Service) ListAudit(ctx context.Context, limit, offset int) (AuditPage, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	total, err := s.q.CountAuditLog(ctx)
	if err != nil {
		return AuditPage{}, err
	}
	rows, err := s.q.ListAuditLog(ctx, admindb.ListAuditLogParams{PageSize: int32(limit), PageOffset: int32(offset)})
	if err != nil {
		return AuditPage{}, err
	}
	items := make([]AuditEntry, 0, len(rows))
	for _, row := range rows {
		metadata := row.Metadata
		if len(metadata) == 0 {
			metadata = json.RawMessage(`{}`)
		}
		items = append(items, AuditEntry{
			ID: row.ID, ActorID: row.ActorID, ActorName: row.ActorName, ActorEmail: row.ActorEmail,
			Action: row.Action, TargetType: row.TargetType, TargetID: row.TargetID,
			Metadata: metadata, CreatedAt: row.CreatedAt.Time,
		})
	}
	return AuditPage{Items: items, Total: total}, nil
}

func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}
