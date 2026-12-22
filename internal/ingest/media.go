package ingest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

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
	dir, err := os.MkdirTemp("", "folio-video-*")
	if err != nil {
		return nil, errors.Wrap(err, "unable to create video temp directory")
	}
	defer os.RemoveAll(dir)

	inputPath := filepath.Join(dir, "input.video")
	if err := os.WriteFile(inputPath, data, 0o600); err != nil {
		return nil, errors.Wrap(err, "unable to write video temp file")
	}

	inputs := []mediaInput{}

	audioPath := filepath.Join(dir, "audio.wav")
	audioArgs := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", inputPath,
		"-vn", "-ac", "1", "-ar", "16000",
		"-t", strconv.Itoa(max(1, cfg.VideoAudioSeconds)),
		"-f", "wav", audioPath,
	}
	if err := runFFmpeg(ctx, audioArgs...); err == nil {
		if audio, readErr := os.ReadFile(audioPath); readErr == nil && len(audio) > 44 && int64(len(audio)) <= cfg.MaxMediaBytes {
			text := fmt.Sprintf("title: %s | text: audio", name)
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

	duration := probeDuration(ctx, inputPath)
	frameCount := max(1, cfg.VideoFrames)
	if duration <= 0 {
		frameCount = 1
	}
	for i := 0; i < frameCount; i++ {
		at := 0.0
		if duration > 0 && frameCount > 1 {
			at = duration * float64(i) / float64(frameCount-1)
			if at >= duration {
				at = max(0, duration-0.1)
			}
		}
		framePath := filepath.Join(dir, fmt.Sprintf("frame-%d.jpg", i))
		args := []string{"-hide_banner", "-loglevel", "error", "-y"}
		if at > 0 {
			args = append(args, "-ss", strconv.FormatFloat(at, 'f', 3, 64))
		}
		args = append(args,
			"-i", inputPath,
			"-frames:v", "1",
			"-vf", "scale='min(768,iw)':-2",
			"-q:v", "3",
			framePath,
		)
		if err := runFFmpeg(ctx, args...); err != nil {
			continue
		}
		frame, readErr := os.ReadFile(framePath)
		if readErr != nil || len(frame) == 0 || int64(len(frame)) > cfg.MaxMediaBytes {
			continue
		}
		page := int32(at)
		text := fmt.Sprintf("title: %s | text: video frame at %.1fs", name, at)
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

	if len(inputs) == 0 {
		return nil, errors.New("no audio or video frames could be extracted")
	}
	return inputs, nil
}

func runFFmpeg(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		message := strings.TrimSpace(string(output))
		if len(message) > 500 {
			message = message[:500]
		}
		return errors.Wrapf(err, "ffmpeg failed: %s", message)
	}
	return nil
}

func probeDuration(ctx context.Context, path string) float64 {
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || value < 0 {
		return 0
	}
	return value
}
