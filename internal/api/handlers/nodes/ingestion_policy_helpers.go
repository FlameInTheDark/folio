package nodes

import (
	"errors"
	"strings"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

func parseIngestMode(raw string) (files.IngestMode, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "inherit":
		return files.IngestModeInherit, true
	case "auto":
		return files.IngestModeAuto, true
	case "manual":
		return files.IngestModeManual, true
	case "off":
		return files.IngestModeOff, true
	default:
		return "", false
	}
}

func effectiveIngestMode(rows []files.FolderPolicy) files.IngestMode {
	for _, row := range rows {
		if row.Mode != files.IngestModeInherit {
			return row.Mode
		}
	}
	return files.IngestModeOff
}

func effectiveGenerateOverride(rows []files.FolderPolicy) *bool {
	for _, row := range rows {
		if row.GenerateDescriptions != nil {
			value := *row.GenerateDescriptions
			return &value
		}
	}
	return nil
}

func effectiveReingestOverride(rows []files.FolderPolicy) *bool {
	for _, row := range rows {
		if row.ReingestOnUpdate != nil {
			value := *row.ReingestOnUpdate
			return &value
		}
	}
	return nil
}

func (e *Entity) policyResponse(c fiber.Ctx, uid int64, node nodes.Node) (IngestionPolicy, error) {
	rows, err := e.files.ListPolicyChain(c.Context(), node.ID)
	if err != nil {
		return IngestionPolicy{}, err
	}
	own, err := e.files.GetFolderPolicyRow(c.Context(), node.ID)
	mode := files.IngestModeInherit
	ownGenerate := (*bool)(nil)
	ownReingest := (*bool)(nil)
	if err == nil {
		mode = own.Mode
		if own.GenerateDescriptions != nil {
			value := *own.GenerateDescriptions
			ownGenerate = &value
		}
		if own.ReingestOnUpdate != nil {
			value := *own.ReingestOnUpdate
			ownReingest = &value
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return IngestionPolicy{}, err
	}
	effectiveGenerate := effectiveGenerateOverride(rows)
	effectiveReingest := effectiveReingestOverride(rows)
	return IngestionPolicy{
		NodeID:                        node.ID,
		Mode:                          string(mode),
		GenerateDescriptions:          ownGenerate,
		ReingestOnUpdate:              ownReingest,
		EffectiveMode:                 string(effectiveIngestMode(rows)),
		EffectiveGenerateDescriptions: effectiveGenerate,
		EffectiveReingestOnUpdate:     effectiveReingest,
		CanEdit:                       node.OwnerID == uid,
	}, nil
}

func (e *Entity) readablePolicyNode(c fiber.Ctx, uid, id int64) (nodes.Node, int, string) {
	node, status, message := e.readableNode(c.Context(), uid, id)
	if status != 0 {
		return nodes.Node{}, status, message
	}
	if node.Kind != nodes.NodeKindFolder && node.Kind != nodes.NodeKindRoot {
		return nodes.Node{}, fiber.StatusBadRequest, ErrNotAFolder
	}
	return node, 0, ""
}
