package ingest

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/llm"

	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
)

func (i *Ingester) generateDescription(ctx context.Context, data dbfiles.GetFileIngestDataRow, chunks []pendingChunk, cfg ProfileConfig, desc dbfiles.FileDescription, exists bool) (dbfiles.FileDescription, bool, error) {
	describer, model, vision, audio := i.descriptionConfig()
	if describer == nil {
		err := errors.New("AI description model is unavailable")
		_ = i.files.SetAIDescriptionStatus(ctx, dbfiles.SetAIDescriptionStatusParams{
			NodeID: data.ID, Status: "skipped", Error: err.Error(), Model: model,
		})
		desc.AiStatus = "skipped"
		desc.AiError = err.Error()
		desc.AiModel = model
		return desc, exists, err
	}
	input, skippedReason := buildDescriptionInput(ctx, data, chunks, cfg, vision, audio)
	if skippedReason != "" {
		_ = i.files.SetAIDescriptionStatus(ctx, dbfiles.SetAIDescriptionStatusParams{
			NodeID: data.ID, Status: "skipped", Error: skippedReason, Model: model,
		})
		desc.AiStatus = "skipped"
		desc.AiError = skippedReason
		desc.AiModel = model
		return desc, exists, errors.New(skippedReason)
	}
	_ = i.files.SetAIDescriptionStatus(ctx, dbfiles.SetAIDescriptionStatusParams{
		NodeID: data.ID, Status: "processing", Error: "", Model: model,
	})
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	text, err := describer.Describe(callCtx, input)
	if err != nil {
		message := err.Error()
		if len(message) > maxErrorLength {
			message = message[:maxErrorLength]
		}
		_ = i.files.SetAIDescriptionStatus(ctx, dbfiles.SetAIDescriptionStatusParams{
			NodeID: data.ID, Status: "failed", Error: message, Model: model,
		})
		desc.AiStatus = "failed"
		desc.AiError = message
		desc.AiModel = model
		return desc, exists, err
	}
	text = strings.TrimSpace(text)
	if len(text) > 4000 {
		text = string([]rune(text)[:4000])
	}
	if err := i.files.SetAIDescription(ctx, dbfiles.SetAIDescriptionParams{
		NodeID: data.ID, Text: text, Status: "ready", Error: "", Model: model, VersionID: data.VersionID,
	}); err != nil {
		return desc, exists, err
	}
	desc.AiDescription = text
	desc.AiStatus = "ready"
	desc.AiError = ""
	desc.AiModel = model
	desc.AiVersionID = &data.VersionID
	desc.AiEdited = false
	desc.AiDismissed = false
	return desc, true, nil
}

func buildDescriptionInput(ctx context.Context, data dbfiles.GetFileIngestDataRow, chunks []pendingChunk, cfg ProfileConfig, vision, audio bool) (llm.DescriptionInput, string) {
	mimeType := ""
	if data.MimeType != nil {
		mimeType = *data.MimeType
	}
	input := llm.DescriptionInput{FileName: data.Name, MimeType: mimeType}
	var text strings.Builder
	images := make([][]byte, 0, 4)
	totalImageBytes := 0
	var audioBytes []byte
	for _, chunk := range chunks {
		switch chunk.Input.MediaKind {
		case "image":
			if !vision || len(images) >= 4 || len(chunk.Input.Media) == 0 {
				continue
			}
			if totalImageBytes+len(chunk.Input.Media) > 12<<20 {
				continue
			}
			totalImageBytes += len(chunk.Input.Media)
			images = append(images, chunk.Input.Media)
		case "audio":
			if audio && len(audioBytes) == 0 && len(chunk.Input.Media) > 0 {
				audioBytes = chunk.Input.Media
			}
		default:
			if strings.TrimSpace(chunk.Content) != "" && text.Len() < 8000 {
				if text.Len() > 0 {
					text.WriteString("\n")
				}
				text.WriteString(chunk.Content)
			}
		}
	}
	input.Text = text.String()
	if len(input.Text) > 8000 {
		input.Text = input.Text[:8000]
	}
	input.Images = images
	if len(audioBytes) > 0 {
		wav, err := transcodeAudioForDescription(ctx, audioBytes, cfg.VideoAudioSeconds)
		if err == nil && len(wav) > 0 && len(wav) <= 12<<20 {
			input.Audio = wav
			input.AudioMime = "audio/wav"
		}
	}
	hasMedia := len(input.Images) > 0 || len(input.Audio) > 0
	if strings.TrimSpace(input.Text) == "" && !hasMedia {
		if len(chunks) > 0 && (!vision || !audio) {
			return input, "chat model does not support the required media capabilities for this file"
		}
		return input, "no describable content found in this file"
	}
	return input, ""
}
