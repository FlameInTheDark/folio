package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	dbcalendar "github.com/FlameInTheDark/folio/internal/database/calendar"
	dbsettings "github.com/FlameInTheDark/folio/internal/database/settings"
	"github.com/FlameInTheDark/folio/internal/userprefs"
	"github.com/bwmarrin/snowflake"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	calendarListTTL       = 45 * time.Second
	defaultCalendarTTL    = 60 * time.Second
	calendarOccurrenceTTL = 30 * time.Second
)

type Service struct {
	pool     *pgxpool.Pool
	q        *dbcalendar.Queries
	settings *dbsettings.Queries
	prefs    *userprefs.Store
	cache    *cache.Cache
	id       *snowflake.Node
}

func New(pool *pgxpool.Pool, id *snowflake.Node) *Service {
	settings := dbsettings.New(pool)
	return &Service{
		pool:     pool,
		q:        dbcalendar.New(pool),
		settings: settings,
		prefs:    userprefs.NewStore(settings, nil),
		id:       id,
	}
}

func (s *Service) SetCache(c *cache.Cache) {
	if s == nil {
		return
	}
	s.cache = c
	if s.prefs != nil {
		s.prefs.SetCache(c)
	}
}

func (s *Service) userVersion(ctx context.Context, userID int64) int64 {
	if s.cache == nil {
		return 0
	}
	return s.cache.Version(ctx, fmt.Sprintf("calendar:gen:%d", userID))
}

func (s *Service) bumpUsers(ctx context.Context, userIDs ...int64) {
	if s.cache == nil {
		return
	}
	seen := make(map[int64]struct{}, len(userIDs))
	for _, userID := range userIDs {
		if userID <= 0 {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		s.cache.Bump(ctx, fmt.Sprintf("calendar:gen:%d", userID))
	}
}

func (s *Service) bumpCalendarUsers(ctx context.Context, calendarID int64, extra ...int64) {
	users := append([]int64(nil), extra...)
	if calendarID > 0 {
		if members, err := s.q.ListCalendarMemberIDs(ctx, calendarID); err == nil {
			users = append(users, members...)
		}
	}
	s.bumpUsers(ctx, users...)
}

func (s *Service) Pool() *pgxpool.Pool          { return s.pool }
func (s *Service) Queries() *dbcalendar.Queries { return s.q }

func pgTime(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

func timeFromPG(ts pgtype.Timestamptz) *time.Time {
	if !ts.Valid {
		return nil
	}
	t := ts.Time
	return &t
}

func roleString(value any) AccessRole {
	switch v := value.(type) {
	case string:
		return AccessRole(v)
	case []byte:
		return AccessRole(string(v))
	default:
		return RoleViewer
	}
}

func calendarFromListRow(row dbcalendar.ListCalendarsForUserRow) Calendar {
	return Calendar{
		ID:             row.ID,
		OwnerID:        row.OwnerID,
		URIName:        row.UriName,
		Name:           row.Name,
		Description:    row.Description,
		Color:          row.Color,
		EffectiveColor: row.EffectiveColor,
		Timezone:       row.Timezone,
		Transparent:    row.Transparent,
		IsDefault:      row.IsDefault,
		ChangeSeq:      row.ChangeSeq,
		CTag:           row.Ctag,
		DeadProps:      row.DeadProps,
		Role:           roleString(row.Role),
		IsOwner:        row.IsOwner,
		Hidden:         row.Hidden,
		Position:       row.Position,
		OwnerName:      row.OwnerName,
		OwnerEmail:     row.OwnerEmail,
		CreatedAt:      row.CreatedAt.Time,
		UpdatedAt:      row.UpdatedAt.Time,
	}
}

func calendarFromAccess(row dbcalendar.GetCalendarAccessRow) Calendar {
	return Calendar{
		ID:             row.ID,
		OwnerID:        row.OwnerID,
		URIName:        row.UriName,
		Name:           row.Name,
		Description:    row.Description,
		Color:          row.Color,
		EffectiveColor: row.EffectiveColor,
		Timezone:       row.Timezone,
		Transparent:    row.Transparent,
		IsDefault:      row.IsDefault,
		ChangeSeq:      row.ChangeSeq,
		CTag:           row.Ctag,
		DeadProps:      row.DeadProps,
		Role:           roleString(row.Role),
		IsOwner:        row.IsOwner,
		Hidden:         row.Hidden,
		Position:       row.Position,
		OwnerName:      row.OwnerName,
		OwnerEmail:     row.OwnerEmail,
		CreatedAt:      row.CreatedAt.Time,
		UpdatedAt:      row.UpdatedAt.Time,
	}
}

func eventObjectFromRow(row dbcalendar.CalendarObject) EventObject {
	return EventObject{
		ID:            row.ID,
		CalendarID:    row.CalendarID,
		ResourceName:  row.ResourceName,
		UID:           row.Uid,
		ComponentType: row.ComponentType,
		ICal:          row.Ical,
		ETag:          row.Etag,
		Summary:       row.Summary,
		DTStartUTC:    timeFromPG(row.DtstartUtc),
		DTEndUTC:      timeFromPG(row.DtendUtc),
		AllDay:        row.AllDay,
		Recurring:     row.Recurring,
		CreatedAt:     row.CreatedAt.Time,
		UpdatedAt:     row.UpdatedAt.Time,
	}
}

func (s *Service) EnsureDefaultCalendar(ctx context.Context, userID int64) (Calendar, error) {
	load := func(ctx context.Context) (Calendar, error) {
		if row, err := s.q.GetDefaultCalendarByOwner(ctx, userID); err == nil {
			return s.calendarAccess(ctx, userID, row.ID)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return Calendar{}, err
		}
		var calendarID int64
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := s.q.WithTx(tx)
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1::bigint)`, userID); err != nil {
				return err
			}
			row, err := q.GetDefaultCalendarByOwner(ctx, userID)
			if err == nil {
				calendarID = row.ID
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			uri := "personal"
			for attempt := 0; attempt < 100; attempt++ {
				candidate := uri
				if attempt > 0 {
					candidate = uri + "-" + strconv.Itoa(attempt+1)
				}
				if _, err := q.GetCalendarByOwnerURI(ctx, dbcalendar.GetCalendarByOwnerURIParams{OwnerID: userID, UriName: candidate}); errors.Is(err, pgx.ErrNoRows) {
					uri = candidate
					break
				} else if err != nil {
					return err
				}
			}
			created, err := q.CreateCalendar(ctx, dbcalendar.CreateCalendarParams{
				ID:          s.id.Generate().Int64(),
				OwnerID:     userID,
				UriName:     uri,
				Name:        "Personal",
				Description: "",
				Color:       DefaultPalette(0),
				Timezone:    "UTC",
				Transparent: false,
				IsDefault:   true,
				DeadProps:   json.RawMessage("{}"),
			})
			if err != nil {
				return err
			}
			calendarID = created.ID
			return nil
		})
		if err != nil {
			return Calendar{}, err
		}
		return s.calendarAccess(ctx, userID, calendarID)
	}
	if s.cache == nil {
		return load(ctx)
	}
	key := fmt.Sprintf("calendar:default:%d:%d", userID, s.userVersion(ctx, userID))
	return cache.GetOrLoad(ctx, s.cache, key, defaultCalendarTTL, load)
}

func (s *Service) calendarAccess(ctx context.Context, userID, calendarID int64) (Calendar, error) {
	row, err := s.q.GetCalendarAccess(ctx, dbcalendar.GetCalendarAccessParams{UserID: userID, CalendarID: calendarID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Calendar{}, ErrNotFound
		}
		return Calendar{}, err
	}
	return calendarFromAccess(row), nil
}

func (s *Service) ListCalendars(ctx context.Context, userID int64) ([]Calendar, error) {
	load := func(ctx context.Context) ([]Calendar, error) {
		if _, err := s.EnsureDefaultCalendar(ctx, userID); err != nil {
			return nil, err
		}
		rows, err := s.q.ListCalendarsForUser(ctx, userID)
		if err != nil {
			return nil, err
		}
		out := make([]Calendar, 0, len(rows))
		for _, row := range rows {
			out = append(out, calendarFromListRow(row))
		}
		return out, nil
	}
	if s.cache == nil {
		return load(ctx)
	}
	key := fmt.Sprintf("calendar:list:%d:%d", userID, s.userVersion(ctx, userID))
	return cache.GetOrLoad(ctx, s.cache, key, calendarListTTL, load)
}

func (s *Service) GetCalendar(ctx context.Context, userID, calendarID int64) (Calendar, error) {
	return s.calendarAccess(ctx, userID, calendarID)
}

func slugify(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	re := regexp.MustCompile(`[^a-z0-9]+`)
	value = strings.Trim(re.ReplaceAllString(value, "-"), "-")
	if value == "" {
		value = "calendar"
	}
	if len(value) > 48 {
		value = strings.TrimRight(value[:48], "-")
	}
	return value
}

func (s *Service) CreateCalendar(ctx context.Context, ownerID int64, name, description, color, timezone string, transparent bool) (Calendar, error) {
	base := slugify(name)
	if _, err := s.EnsureDefaultCalendar(ctx, ownerID); err != nil {
		return Calendar{}, err
	}
	uri := base
	for attempt := 2; attempt < 1000; attempt++ {
		_, err := s.q.GetCalendarByOwnerURI(ctx, dbcalendar.GetCalendarByOwnerURIParams{OwnerID: ownerID, UriName: uri})
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return Calendar{}, err
		}
		uri = base + "-" + strconv.Itoa(attempt)
	}
	return s.CreateCalendarWithURI(ctx, ownerID, uri, name, description, color, timezone, transparent)
}

func (s *Service) CreateCalendarWithURI(ctx context.Context, ownerID int64, uriName, name, description, color, timezone string, transparent bool) (Calendar, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 120 {
		return Calendar{}, fmt.Errorf("%w: calendar name must be between 1 and 120 characters", ErrInvalidInput)
	}
	uriName = slugify(uriName)
	if strings.TrimSpace(timezone) == "" {
		timezone = "UTC"
	}
	tz, _, err := validateTimezone(timezone)
	if err != nil {
		return Calendar{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	color = NormalizeColor(color)
	if color == "" {
		color = DefaultPalette(0)
	}
	if _, err := s.q.GetCalendarByOwnerURI(ctx, dbcalendar.GetCalendarByOwnerURIParams{OwnerID: ownerID, UriName: uriName}); err == nil {
		return Calendar{}, fmt.Errorf("%w: calendar already exists", ErrConflict)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Calendar{}, err
	}
	row, err := s.q.CreateCalendar(ctx, dbcalendar.CreateCalendarParams{
		ID:          s.id.Generate().Int64(),
		OwnerID:     ownerID,
		UriName:     uriName,
		Name:        name,
		Description: strings.TrimSpace(description),
		Color:       color,
		Timezone:    tz,
		Transparent: transparent,
		IsDefault:   false,
		DeadProps:   json.RawMessage("{}"),
	})
	if err != nil {
		return Calendar{}, err
	}
	s.bumpUsers(ctx, ownerID)
	return s.calendarAccess(ctx, ownerID, row.ID)
}

func (s *Service) UpdateCalendar(ctx context.Context, userID, calendarID int64, patch CalendarUpdate) (Calendar, error) {
	current, err := s.calendarAccess(ctx, userID, calendarID)
	if err != nil {
		return Calendar{}, err
	}
	if !current.Role.CanShare() {
		return Calendar{}, ErrForbidden
	}
	name, description, color, timezone, transparent := current.Name, current.Description, current.Color, current.Timezone, current.Transparent
	if patch.Name != nil {
		name = strings.TrimSpace(*patch.Name)
	}
	if patch.Description != nil {
		description = strings.TrimSpace(*patch.Description)
	}
	if patch.Color != nil {
		color = NormalizeColor(*patch.Color)
		if color == "" {
			return Calendar{}, fmt.Errorf("%w: invalid calendar color", ErrInvalidInput)
		}
	}
	if patch.Timezone != nil {
		tz, _, err := validateTimezone(*patch.Timezone)
		if err != nil {
			return Calendar{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		timezone = tz
	}
	if patch.Transparent != nil {
		transparent = *patch.Transparent
	}
	if name == "" || len([]rune(name)) > 120 {
		return Calendar{}, fmt.Errorf("%w: calendar name must be between 1 and 120 characters", ErrInvalidInput)
	}
	if len(current.DeadProps) == 0 {
		current.DeadProps = json.RawMessage("{}")
	}
	row, err := s.q.UpdateCalendar(ctx, dbcalendar.UpdateCalendarParams{
		Name: name, Description: description, Color: color, Timezone: timezone,
		Transparent: transparent, DeadProps: current.DeadProps, ID: calendarID, OwnerID: current.OwnerID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Calendar{}, ErrNotFound
		}
		return Calendar{}, err
	}
	s.bumpCalendarUsers(ctx, calendarID)
	return s.calendarAccess(ctx, userID, row.ID)
}

func (s *Service) UpdateCalendarDeadProps(ctx context.Context, userID, calendarID int64, props json.RawMessage) (Calendar, error) {
	current, err := s.calendarAccess(ctx, userID, calendarID)
	if err != nil {
		return Calendar{}, err
	}
	if !current.Role.CanShare() {
		return Calendar{}, ErrForbidden
	}
	if len(props) == 0 {
		props = json.RawMessage("{}")
	}
	row, err := s.q.UpdateCalendarDeadProps(ctx, dbcalendar.UpdateCalendarDeadPropsParams{
		DeadProps: props, ID: calendarID, OwnerID: current.OwnerID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Calendar{}, ErrNotFound
		}
		return Calendar{}, err
	}
	s.bumpCalendarUsers(ctx, calendarID)
	return s.calendarAccess(ctx, userID, row.ID)
}

func (s *Service) DeleteCalendar(ctx context.Context, userID, calendarID int64) error {
	current, err := s.calendarAccess(ctx, userID, calendarID)
	if err != nil {
		return err
	}
	if !current.Role.CanShare() {
		return ErrForbidden
	}
	members, _ := s.q.ListCalendarMemberIDs(ctx, calendarID)
	affected, err := s.q.DeleteCalendar(ctx, dbcalendar.DeleteCalendarParams{ID: calendarID, OwnerID: current.OwnerID})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	s.bumpUsers(ctx, append(members, userID)...)
	return nil
}

func (s *Service) UpdatePreference(ctx context.Context, userID, calendarID int64, patch CalendarPreferenceUpdate) (Calendar, error) {
	current, err := s.calendarAccess(ctx, userID, calendarID)
	if err != nil {
		return Calendar{}, err
	}
	hidden := current.Hidden
	position := current.Position
	colorOverride := ""
	// The effective color differs from the stored color only when an override is set.
	if current.EffectiveColor != current.Color {
		colorOverride = current.EffectiveColor
	}
	if patch.Hidden != nil {
		hidden = *patch.Hidden
	}
	if patch.Position != nil {
		position = *patch.Position
	}
	if patch.ColorOverride != nil {
		value := strings.TrimSpace(*patch.ColorOverride)
		if value == "" {
			colorOverride = ""
		} else {
			normalized := NormalizeColor(value)
			if normalized == "" {
				return Calendar{}, fmt.Errorf("%w: invalid calendar color", ErrInvalidInput)
			}
			colorOverride = normalized
		}
	}
	_, err = s.q.UpsertCalendarPreference(ctx, dbcalendar.UpsertCalendarPreferenceParams{
		UserID: userID, CalendarID: calendarID, Hidden: hidden, ColorOverride: colorOverride, Position: position,
	})
	if err != nil {
		return Calendar{}, err
	}
	if _, err := s.q.BumpCalendarChange(ctx, calendarID); err != nil {
		return Calendar{}, err
	}
	s.bumpUsers(ctx, userID)
	return s.calendarAccess(ctx, userID, calendarID)
}

func shareFromRow(row dbcalendar.ListCalendarSharesRow) ShareItem {
	avatar := ""
	if row.UserAvatar != nil {
		avatar = *row.UserAvatar
	}
	return ShareItem{
		ID: row.ID, CalendarID: row.CalendarID, UserID: row.GranteeUserID,
		UserName: row.UserName, UserEmail: row.UserEmail, UserAvatar: avatar,
		Role: row.Role, CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
	}
}

func (s *Service) NotificationRecipients(ctx context.Context, calendarID int64) ([]int64, error) {
	return s.q.ListCalendarMemberIDs(ctx, calendarID)
}

func (s *Service) ListShares(ctx context.Context, userID, calendarID int64) ([]ShareItem, error) {
	current, err := s.calendarAccess(ctx, userID, calendarID)
	if err != nil {
		return nil, err
	}
	if !current.Role.CanShare() {
		return nil, ErrForbidden
	}
	rows, err := s.q.ListCalendarShares(ctx, calendarID)
	if err != nil {
		return nil, err
	}
	out := make([]ShareItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, shareFromRow(row))
	}
	return out, nil
}

func validShareRole(role string) (string, bool) {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "viewer" || role == "editor" || role == "read" {
		if role == "read" {
			role = "viewer"
		}
		return role, true
	}
	if role == "write" {
		return "editor", true
	}
	return "", false
}

func (s *Service) ShareCalendar(ctx context.Context, ownerID, calendarID int64, email, role string) (ShareItem, error) {
	current, err := s.calendarAccess(ctx, ownerID, calendarID)
	if err != nil {
		return ShareItem{}, err
	}
	if !current.Role.CanShare() {
		return ShareItem{}, ErrForbidden
	}
	role, ok := validShareRole(role)
	if !ok {
		return ShareItem{}, fmt.Errorf("%w: role must be viewer or editor", ErrInvalidInput)
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return ShareItem{}, fmt.Errorf("%w: email is required", ErrInvalidInput)
	}
	user, err := s.q.FindUserByEmailForShare(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ShareItem{}, fmt.Errorf("%w: user not found", ErrNotFound)
		}
		return ShareItem{}, err
	}
	if user.ID == ownerID {
		return ShareItem{}, fmt.Errorf("%w: cannot share a calendar with yourself", ErrInvalidInput)
	}
	if _, err := s.q.GetCalendarShareByGrantee(ctx, dbcalendar.GetCalendarShareByGranteeParams{CalendarID: calendarID, GranteeUserID: user.ID}); err == nil {
		return ShareItem{}, fmt.Errorf("%w: calendar is already shared with this user", ErrConflict)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return ShareItem{}, err
	}
	row, err := s.q.CreateCalendarShare(ctx, dbcalendar.CreateCalendarShareParams{
		ID: s.id.Generate().Int64(), CalendarID: calendarID, GranteeUserID: user.ID, Role: role,
	})
	if err != nil {
		return ShareItem{}, err
	}
	s.bumpCalendarUsers(ctx, calendarID, ownerID, user.ID)
	_, _ = s.q.BumpCalendarChange(ctx, calendarID)
	avatar := ""
	if user.Avatar != nil {
		avatar = *user.Avatar
	}
	return ShareItem{
		ID: row.ID, CalendarID: row.CalendarID, UserID: row.GranteeUserID,
		UserName: user.Name, UserEmail: user.Email, UserAvatar: avatar, Role: row.Role,
		CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
	}, nil
}

func (s *Service) UpdateShare(ctx context.Context, ownerID, calendarID, shareID int64, role string) (ShareItem, error) {
	current, err := s.calendarAccess(ctx, ownerID, calendarID)
	if err != nil {
		return ShareItem{}, err
	}
	if !current.Role.CanShare() {
		return ShareItem{}, ErrForbidden
	}
	role, ok := validShareRole(role)
	if !ok {
		return ShareItem{}, fmt.Errorf("%w: role must be viewer or editor", ErrInvalidInput)
	}
	row, err := s.q.UpdateCalendarShareRole(ctx, dbcalendar.UpdateCalendarShareRoleParams{ID: shareID, CalendarID: calendarID, Role: role})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ShareItem{}, ErrNotFound
		}
		return ShareItem{}, err
	}
	s.bumpCalendarUsers(ctx, calendarID, ownerID)
	_, _ = s.q.BumpCalendarChange(ctx, calendarID)
	shares, err := s.ListShares(ctx, ownerID, calendarID)
	if err == nil {
		for _, item := range shares {
			if item.ID == shareID {
				return item, nil
			}
		}
	}
	return ShareItem{ID: row.ID, CalendarID: row.CalendarID, UserID: row.GranteeUserID, Role: row.Role, CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time}, nil
}

func (s *Service) RemoveShare(ctx context.Context, ownerID, calendarID, shareID int64) error {
	current, err := s.calendarAccess(ctx, ownerID, calendarID)
	if err != nil {
		return err
	}
	if !current.Role.CanShare() {
		return ErrForbidden
	}
	members, _ := s.q.ListCalendarMemberIDs(ctx, calendarID)
	affected, err := s.q.DeleteCalendarShare(ctx, dbcalendar.DeleteCalendarShareParams{ID: shareID, CalendarID: calendarID})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	_, _ = s.q.BumpCalendarChange(ctx, calendarID)
	s.bumpUsers(ctx, append(members, ownerID)...)
	return nil
}

func (s *Service) ShareCandidates(ctx context.Context, userID, calendarID int64, query string) ([]ShareCandidate, error) {
	current, err := s.calendarAccess(ctx, userID, calendarID)
	if err != nil {
		return nil, err
	}
	if !current.Role.CanShare() {
		return nil, ErrForbidden
	}
	rows, err := s.q.FindShareCandidates(ctx, dbcalendar.FindShareCandidatesParams{
		RequesterID: userID, CalendarID: calendarID, Query: strings.TrimSpace(query),
	})
	if err != nil {
		return nil, err
	}
	out := make([]ShareCandidate, 0, len(rows))
	for _, row := range rows {
		avatar := ""
		if row.Avatar != nil {
			avatar = *row.Avatar
		}
		out = append(out, ShareCandidate{ID: row.ID, Name: row.Name, Email: row.Email, Avatar: avatar})
	}
	return out, nil
}

func (s *Service) GetCalendarByOwnerURI(ctx context.Context, ownerID int64, uriName string) (Calendar, error) {
	row, err := s.q.GetCalendarByOwnerURI(ctx, dbcalendar.GetCalendarByOwnerURIParams{OwnerID: ownerID, UriName: uriName})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Calendar{}, ErrNotFound
		}
		return Calendar{}, err
	}
	return s.calendarAccess(ctx, ownerID, row.ID)
}

// ListSharedCalendarForUser resolves a recipient's shared calendar path
// (`shared-<id>`) to its calendar metadata.
func (s *Service) SharedCalendarForUser(ctx context.Context, userID, calendarID int64) (Calendar, error) {
	current, err := s.calendarAccess(ctx, userID, calendarID)
	if err != nil {
		return Calendar{}, err
	}
	if current.IsOwner {
		return Calendar{}, ErrNotFound
	}
	return current, nil
}

func (s *Service) GetObjectByResource(ctx context.Context, calendarID int64, resourceName string) (EventObject, error) {
	row, err := s.q.GetCalendarObjectByResource(ctx, dbcalendar.GetCalendarObjectByResourceParams{CalendarID: calendarID, ResourceName: resourceName})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EventObject{}, ErrNotFound
		}
		return EventObject{}, err
	}
	return eventObjectFromRow(row), nil
}

func (s *Service) GetObjectByID(ctx context.Context, id int64) (EventObject, error) {
	row, err := s.q.GetCalendarObjectByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EventObject{}, ErrNotFound
		}
		return EventObject{}, err
	}
	return eventObjectFromRow(row), nil
}

func (s *Service) ListObjects(ctx context.Context, calendarID int64) ([]EventObject, error) {
	rows, err := s.q.ListCalendarObjects(ctx, calendarID)
	if err != nil {
		return nil, err
	}
	out := make([]EventObject, 0, len(rows))
	for _, row := range rows {
		out = append(out, eventObjectFromRow(row))
	}
	return out, nil
}

func (s *Service) ListObjectsForRange(ctx context.Context, calendarIDs []int64, start, end time.Time) ([]EventObject, error) {
	if len(calendarIDs) == 0 {
		return []EventObject{}, nil
	}
	rows, err := s.q.ListCalendarObjectsForRange(ctx, dbcalendar.ListCalendarObjectsForRangeParams{
		CalendarIds: calendarIDs, RangeStart: pgTime(&start), RangeEnd: pgTime(&end),
	})
	if err != nil {
		return nil, err
	}
	out := make([]EventObject, 0, len(rows))
	for _, row := range rows {
		out = append(out, eventObjectFromRow(row))
	}
	return out, nil
}

func (s *Service) ChangesSince(ctx context.Context, calendarID, afterSeq int64) ([]ChangeItem, error) {
	rows, err := s.q.ListCalendarChangesSince(ctx, dbcalendar.ListCalendarChangesSinceParams{CalendarID: calendarID, AfterSeq: afterSeq})
	if err != nil {
		return nil, err
	}
	out := make([]ChangeItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, ChangeItem{Seq: row.Seq, ResourceName: row.ResourceName, Action: row.Action, ChangedAt: row.ChangedAt.Time})
	}
	return out, nil
}

func (s *Service) CalendarChangeSeq(ctx context.Context, calendarID int64) (int64, error) {
	var seq int64
	if err := s.pool.QueryRow(ctx, `SELECT change_seq FROM calendars WHERE id = $1`, calendarID).Scan(&seq); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	return seq, nil
}

func validateResourceName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || len(name) > 255 {
		return fmt.Errorf("%w: invalid resource name", ErrInvalidInput)
	}
	return nil
}

func (s *Service) PutObject(ctx context.Context, userID, calendarID int64, resourceName string, data []byte, ifMatch string, createOnly bool) (EventObject, bool, error) {
	if err := validateResourceName(resourceName); err != nil {
		return EventObject{}, false, err
	}
	current, err := s.calendarAccess(ctx, userID, calendarID)
	if err != nil {
		return EventObject{}, false, err
	}
	if !current.Role.CanWrite() {
		return EventObject{}, false, ErrForbidden
	}
	if int64(len(data)) > maxObjectBytes {
		return EventObject{}, false, fmt.Errorf("%w: calendar object is too large", ErrInvalidInput)
	}
	cal, err := parseCalendarData(data)
	if err != nil {
		return EventObject{}, false, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	meta, _, err := inspectCalendar(cal, current.Timezone, true)
	if err != nil {
		return EventObject{}, false, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	canonical, err := encodeCalendarData(cal)
	if err != nil {
		return EventObject{}, false, err
	}
	etag := etagForData(canonical)

	var existing EventObject
	hasExisting := false
	row, err := s.q.GetCalendarObjectByResource(ctx, dbcalendar.GetCalendarObjectByResourceParams{CalendarID: calendarID, ResourceName: resourceName})
	if err == nil {
		existing = eventObjectFromRow(row)
		hasExisting = true
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return EventObject{}, false, err
	}
	if hasExisting {
		if createOnly {
			return EventObject{}, false, ErrPreconditionFailed
		}
		if ifMatch != "" && ifMatch != "*" && !etagMatches(ifMatch, existing.ETag) {
			return EventObject{}, false, ErrPreconditionFailed
		}
	} else if ifMatch != "" && ifMatch != "*" {
		return EventObject{}, false, ErrPreconditionFailed
	}
	if uidRow, err := s.q.GetCalendarObjectByUID(ctx, dbcalendar.GetCalendarObjectByUIDParams{CalendarID: calendarID, Uid: meta.UID}); err == nil {
		if !hasExisting || uidRow.ID != existing.ID {
			return EventObject{}, false, ErrUIDConflict
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return EventObject{}, false, err
	}
	if hasExisting && existing.ETag == etag {
		return existing, false, nil
	}
	startPG := pgTime(meta.DTStartUTC)
	endPG := pgTime(meta.DTEndUTC)
	var saved EventObject
	action := "update"
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.LockCalendar(ctx, calendarID); err != nil {
			return err
		}
		bumped, err := q.BumpCalendarChange(ctx, calendarID)
		if err != nil {
			return err
		}
		if hasExisting {
			updated, err := q.UpdateCalendarObject(ctx, dbcalendar.UpdateCalendarObjectParams{
				ResourceName: resourceName, Uid: meta.UID, ComponentType: "VEVENT", Ical: string(canonical),
				Etag: etag, Summary: meta.Summary, DtstartUtc: startPG, DtendUtc: endPG,
				AllDay: meta.AllDay, Recurring: meta.Recurring, ID: existing.ID,
			})
			if err != nil {
				return err
			}
			saved = eventObjectFromRow(updated)
		} else {
			action = "add"
			created, err := q.InsertCalendarObject(ctx, dbcalendar.InsertCalendarObjectParams{
				ID: s.id.Generate().Int64(), CalendarID: calendarID, ResourceName: resourceName,
				Uid: meta.UID, ComponentType: "VEVENT", Ical: string(canonical), Etag: etag,
				Summary: meta.Summary, DtstartUtc: startPG, DtendUtc: endPG,
				AllDay: meta.AllDay, Recurring: meta.Recurring,
			})
			if err != nil {
				return err
			}
			saved = eventObjectFromRow(created)
		}
		return q.InsertCalendarChange(ctx, dbcalendar.InsertCalendarChangeParams{
			CalendarID: calendarID, Seq: bumped.ChangeSeq, ResourceName: resourceName, Action: action,
		})
	})
	if err != nil {
		if isUniqueViolation(err) {
			return EventObject{}, false, ErrUIDConflict
		}
		return EventObject{}, false, err
	}
	s.bumpCalendarUsers(ctx, calendarID, userID)
	return saved, !hasExisting, nil
}

const maxObjectBytes = 2 << 20

func (s *Service) DeleteObject(ctx context.Context, userID, calendarID int64, resourceName, ifMatch string) error {
	current, err := s.calendarAccess(ctx, userID, calendarID)
	if err != nil {
		return err
	}
	if !current.Role.CanWrite() {
		return ErrForbidden
	}
	object, err := s.GetObjectByResource(ctx, calendarID, resourceName)
	if err != nil {
		return err
	}
	if ifMatch != "" && ifMatch != "*" && !etagMatches(ifMatch, object.ETag) {
		return ErrPreconditionFailed
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.LockCalendar(ctx, calendarID); err != nil {
			return err
		}
		bumped, err := q.BumpCalendarChange(ctx, calendarID)
		if err != nil {
			return err
		}
		if _, err := q.DeleteCalendarObjectByID(ctx, object.ID); err != nil {
			return err
		}
		return q.InsertCalendarChange(ctx, dbcalendar.InsertCalendarChangeParams{
			CalendarID: calendarID, Seq: bumped.ChangeSeq, ResourceName: resourceName, Action: "delete",
		})
	})
	if err == nil {
		s.bumpCalendarUsers(ctx, calendarID, userID)
	}
	return err
}

func isUniqueViolation(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "duplicate key value violates unique constraint") ||
		strings.Contains(strings.ToLower(err.Error()), "unique constraint")
}
