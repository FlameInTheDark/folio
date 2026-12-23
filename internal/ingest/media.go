package ingest

import (
	"context"
	"fmt"

	"github.com/FlameInTheDark/folio/internal/mediautil"
	"github.com/pkg/errors"
)

type mediaInput struct {
	Kind        string
	Text        string
	Data        []byte
	Source      string
	Page        *int32
	Content     string
	HashContent []byte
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
				inputs = append(inputs, mediaInput{
					Kind:        "audio",
					Text:        text,
					Data:        audio,
					Source:      "video_audio",
					Content:     text,
					HashContent: audio,
				})
			}
		}
	}

	if frames, frameErr := mediautil.ExtractVideoFrames(ctx, data, max(1, cfg.VideoFrames)); frameErr == nil {
		for index, frame := range frames {
			if len(frame) == 0 || int64(len(frame)) > cfg.MaxMediaBytes {
				continue
			}
			page := int32(index)
			text := fmt.Sprintf("title: %s | text: video frame at %ds", name, index)
			inputs = append(inputs, mediaInput{
				Kind:        "image",
				Text:        text,
				Data:        frame,
				Source:      "video_frame",
				Page:        &page,
				Content:     text,
				HashContent: frame,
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
		inputs = append(inputs, mediaInput{
			Kind:        "audio",
			Text:        text,
			Data:        audio,
			Source:      "audio",
			Content:     text,
			HashContent: audio,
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
