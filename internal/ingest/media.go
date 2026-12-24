package ingest

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/FlameInTheDark/folio/internal/mediautil"
	"github.com/pkg/errors"
)

type mediaInput struct {
	Kind             string
	Text             string
	Data             []byte
	Source           string
	Page             *int32
	TimestampSeconds *float64
	Content          string
	HashContent      []byte
}

func extractVideoMedia(ctx context.Context, name string, data []byte, cfg ProfileConfig) ([]mediaInput, error) {
	inputs := []mediaInput{}

	if audioWav, err := mediautil.TranscodeAudioWAV(ctx, data, cfg.VideoAudioSeconds); err == nil && len(audioWav) > 44 {
		if segments, splitErr := mediautil.SplitWAV(audioWav, mediautil.AudioSegmentSeconds); splitErr == nil {
			for index, audio := range segments {
				if int64(len(audio)) > cfg.MaxMediaBytes {
					continue
				}
				text := fmt.Sprintf("title: %s | text: audio part %d", name, index+1)
				timestamp := float64(index * mediautil.AudioSegmentSeconds)
				inputs = append(inputs, mediaInput{
					Kind:             "audio",
					Text:             text,
					Data:             audio,
					Source:           "video_audio",
					TimestampSeconds: &timestamp,
					Content:          text,
					HashContent:      audio,
				})
			}
		}
	}

	if frames, frameErr := mediautil.ExtractVideoFramesWithTimestamps(ctx, data, max(1, cfg.VideoFrames)); frameErr == nil {
		for index, frame := range frames {
			if len(frame.Data) == 0 || int64(len(frame.Data)) > cfg.MaxMediaBytes {
				continue
			}
			page := int32(index)
			timestamp := frame.TimestampSeconds
			label := strconv.FormatFloat(timestamp, 'f', 1, 64)
			if strings.HasSuffix(label, ".0") {
				label = strings.TrimSuffix(label, ".0")
			}
			text := fmt.Sprintf("title: %s | text: video frame at %ss", name, label)
			inputs = append(inputs, mediaInput{
				Kind:             "image",
				Text:             text,
				Data:             frame.Data,
				Source:           "video_frame",
				Page:             &page,
				TimestampSeconds: &timestamp,
				Content:          text,
				HashContent:      frame.Data,
			})
		}
	}

	if len(inputs) == 0 {
		return nil, errors.New("no audio or video frames could be extracted")
	}
	return inputs, nil
}

const maxAudioSegments = 100

func extractAudioMedia(ctx context.Context, name string, data []byte, cfg ProfileConfig) ([]mediaInput, error) {
	wav, err := mediautil.TranscodeAudioWAV(ctx, data, maxAudioSegments*mediautil.AudioSegmentSeconds)
	if err != nil {
		return nil, err
	}
	segments, err := mediautil.SplitWAV(wav, mediautil.AudioSegmentSeconds)
	if err != nil {
		return nil, err
	}
	if len(segments) > maxAudioSegments {
		segments = segments[:maxAudioSegments]
	}
	inputs := make([]mediaInput, 0, len(segments))
	for index, audio := range segments {
		if int64(len(audio)) > cfg.MaxMediaBytes {
			continue
		}
		text := fmt.Sprintf("title: %s | text: audio part %d", name, index+1)
		timestamp := float64(index * mediautil.AudioSegmentSeconds)
		inputs = append(inputs, mediaInput{
			Kind:             "audio",
			Text:             text,
			Data:             audio,
			Source:           "audio",
			TimestampSeconds: &timestamp,
			Content:          text,
			HashContent:      audio,
		})
	}
	if len(inputs) == 0 {
		return nil, errors.New("no audio segments could be extracted")
	}
	return inputs, nil
}

func transcodeAudioForDescription(ctx context.Context, data []byte, maxSeconds int) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("audio is empty")
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE" {
		return data, nil
	}
	if maxSeconds <= 0 {
		maxSeconds = 120
	}
	wav, err := mediautil.TranscodeAudioWAV(ctx, data, maxSeconds)
	if err != nil {
		return nil, err
	}
	if len(wav) <= 44 {
		return nil, errors.New("converted audio is empty")
	}
	return wav, nil
}
