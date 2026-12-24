package mediautil

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	ffmpeg "github.com/u2takey/ffmpeg-go"
)

const AudioSegmentSeconds = 60

func init() {
	ffmpeg.LogCompiledCommand = false
}

func ffmpegError(stderr bytes.Buffer, err error) error {
	message := strings.TrimSpace(stderr.String())
	if len(message) > 500 {
		message = message[:500]
	}
	if message != "" {
		return fmt.Errorf("ffmpeg failed: %s: %w", message, err)
	}
	return err
}

// TranscodeAudioWAV converts arbitrary audio/video bytes to 16 kHz mono PCM WAV
// entirely through stdin/stdout pipes, optionally capping the duration.
func TranscodeAudioWAV(ctx context.Context, data []byte, maxSeconds int) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("audio input is empty")
	}
	input := ffmpeg.Input("pipe:")
	input.Context = ctx
	kwargs := ffmpeg.KwArgs{
		"vn":     "",
		"ac":     "1",
		"ar":     "16000",
		"c:a":    "pcm_s16le",
		"format": "wav",
	}
	if maxSeconds > 0 {
		kwargs["t"] = strconv.Itoa(maxSeconds)
	}
	var stdout, stderr bytes.Buffer
	output := input.
		Output("pipe:", kwargs).
		WithInput(bytes.NewReader(data)).
		WithOutput(&stdout, &stderr).
		OverWriteOutput()
	if err := output.Run(); err != nil {
		return nil, ffmpegError(stderr, err)
	}
	wav := stdout.Bytes()
	if len(wav) <= 44 {
		return nil, errors.New("ffmpeg produced empty audio")
	}
	return wav, nil
}

type VideoFrame struct {
	Data             []byte
	TimestampSeconds float64
}

var showinfoTimePattern = regexp.MustCompile(`pts_time:([0-9]+(?:\.[0-9]+)?)`)

// ExtractVideoFrames samples up to maxFrames JPEG frames using a pipe-only
// ffmpeg pipeline and returns only the frame bytes.
func ExtractVideoFrames(ctx context.Context, data []byte, maxFrames int) ([][]byte, error) {
	frames, err := ExtractVideoFramesWithTimestamps(ctx, data, maxFrames)
	if err != nil {
		return nil, err
	}
	out := make([][]byte, len(frames))
	for i := range frames {
		out[i] = frames[i].Data
	}
	return out, nil
}

// ExtractVideoFramesWithTimestamps samples up to maxFrames JPEG frames across
// the video and returns each frame's actual timestamp in seconds.
func ExtractVideoFramesWithTimestamps(ctx context.Context, data []byte, maxFrames int) ([]VideoFrame, error) {
	if len(data) == 0 {
		return nil, errors.New("video input is empty")
	}
	if maxFrames <= 0 {
		maxFrames = 1
	}
	duration := 0.0
	if probed, err := probeVideoDuration(ctx, data); err == nil && probed > 0 {
		duration = probed
	}
	fps := 1.0
	if duration > float64(maxFrames) {
		fps = float64(maxFrames) / duration
	}
	fpsValue := strconv.FormatFloat(fps, 'f', 6, 64)
	input := ffmpeg.Input("pipe:")
	input.Context = ctx
	kwargs := ffmpeg.KwArgs{
		"format":   "image2pipe",
		"vcodec":   "mjpeg",
		"q:v":      "3",
		"frames:v": strconv.Itoa(maxFrames),
		"vf":       fmt.Sprintf("fps=%s,scale='min(768,iw)':-2,showinfo", fpsValue),
	}
	var stdout, stderr bytes.Buffer
	output := input.
		Output("pipe:", kwargs).
		WithInput(bytes.NewReader(data)).
		WithOutput(&stdout, &stderr).
		OverWriteOutput()
	if err := output.Run(); err != nil {
		return nil, ffmpegError(stderr, err)
	}
	jpegs := splitJPEGFrames(stdout.Bytes())
	if len(jpegs) == 0 {
		return nil, errors.New("ffmpeg produced no video frames")
	}
	if len(jpegs) > maxFrames {
		jpegs = jpegs[:maxFrames]
	}
	timestamps := parseShowinfoTimestamps(stderr.String())
	frames := make([]VideoFrame, 0, len(jpegs))
	for index, jpeg := range jpegs {
		timestamp := float64(index) / fps
		if index < len(timestamps) {
			timestamp = timestamps[index]
		}
		if timestamp < 0 {
			timestamp = 0
		}
		frames = append(frames, VideoFrame{Data: jpeg, TimestampSeconds: timestamp})
	}
	return frames, nil
}

func probeVideoDuration(ctx context.Context, data []byte) (float64, error) {
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-show_entries", "format=duration:stream=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		"pipe:0",
	)
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		return 0, err
	}
	longest := 0.0
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.EqualFold(line, "N/A") {
			continue
		}
		value, parseErr := strconv.ParseFloat(line, 64)
		if parseErr == nil && value > longest {
			longest = value
		}
	}
	if longest <= 0 {
		return 0, errors.New("video duration unavailable")
	}
	return longest, nil
}

func parseShowinfoTimestamps(stderr string) []float64 {
	matches := showinfoTimePattern.FindAllStringSubmatch(stderr, -1)
	out := make([]float64, 0, len(matches))
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		value, err := strconv.ParseFloat(match[1], 64)
		if err == nil {
			out = append(out, value)
		}
	}
	return out
}

func splitJPEGFrames(data []byte) [][]byte {
	frames := make([][]byte, 0, 4)
	for offset := 0; offset+4 <= len(data); {
		start := bytes.Index(data[offset:], []byte{0xFF, 0xD8})
		if start < 0 {
			break
		}
		start += offset
		endRel := bytes.Index(data[start+2:], []byte{0xFF, 0xD9})
		if endRel < 0 {
			break
		}
		end := start + 2 + endRel + 2
		frames = append(frames, append([]byte(nil), data[start:end]...))
		offset = end
	}
	return frames
}

type wavFormat struct {
	channels      uint16
	sampleRate    uint32
	bitsPerSample uint16
	blockAlign    uint16
	byteRate      uint32
}

func parseWAV(wav []byte) (wavFormat, []byte, error) {
	if len(wav) < 12 || string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return wavFormat{}, nil, errors.New("invalid wav data")
	}
	var format wavFormat
	var data []byte
	offset := 12
	for offset+8 <= len(wav) {
		id := string(wav[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(wav[offset+4 : offset+8]))
		bodyStart := offset + 8
		if id == "data" && (size <= 0 || size >= 0x7FFFFFFF || bodyStart+size > len(wav)) {
			data = wav[bodyStart:]
			break
		}
		if size < 0 || bodyStart+size > len(wav) {
			break
		}
		body := wav[bodyStart : bodyStart+size]
		switch id {
		case "fmt ":
			if len(body) >= 16 {
				format.channels = binary.LittleEndian.Uint16(body[2:4])
				format.sampleRate = binary.LittleEndian.Uint32(body[4:8])
				format.byteRate = binary.LittleEndian.Uint32(body[8:12])
				format.blockAlign = binary.LittleEndian.Uint16(body[12:14])
				format.bitsPerSample = binary.LittleEndian.Uint16(body[14:16])
			}
		case "data":
			data = body
		}
		offset = bodyStart + size
		if size%2 == 1 {
			offset++
		}
	}
	if format.channels == 0 || format.sampleRate == 0 || format.bitsPerSample == 0 || len(data) == 0 {
		return wavFormat{}, nil, errors.New("wav data is missing format or audio samples")
	}
	if format.blockAlign == 0 {
		format.blockAlign = format.channels * format.bitsPerSample / 8
	}
	if format.byteRate == 0 {
		format.byteRate = format.sampleRate * uint32(format.blockAlign)
	}
	return format, data, nil
}

func buildWAV(format wavFormat, pcm []byte) []byte {
	out := make([]byte, 44+len(pcm))
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(36+len(pcm)))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1)
	binary.LittleEndian.PutUint16(out[22:24], format.channels)
	binary.LittleEndian.PutUint32(out[24:28], format.sampleRate)
	binary.LittleEndian.PutUint32(out[28:32], format.byteRate)
	binary.LittleEndian.PutUint16(out[32:34], format.blockAlign)
	binary.LittleEndian.PutUint16(out[34:36], format.bitsPerSample)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], uint32(len(pcm)))
	copy(out[44:], pcm)
	return out
}

// SplitWAV splits PCM WAV data into in-memory WAV segments.
func SplitWAV(wav []byte, maxSeconds int) ([][]byte, error) {
	if maxSeconds <= 0 {
		maxSeconds = AudioSegmentSeconds
	}
	format, pcm, err := parseWAV(wav)
	if err != nil {
		return nil, err
	}
	segmentBytes := int(format.byteRate) * maxSeconds
	if format.blockAlign > 0 {
		segmentBytes -= segmentBytes % int(format.blockAlign)
	}
	if segmentBytes <= 0 {
		return nil, errors.New("invalid wav segment size")
	}
	if len(pcm) <= segmentBytes {
		return [][]byte{buildWAV(format, pcm)}, nil
	}
	segments := make([][]byte, 0, (len(pcm)+segmentBytes-1)/segmentBytes)
	for start := 0; start < len(pcm); start += segmentBytes {
		end := start + segmentBytes
		if end > len(pcm) {
			end = len(pcm)
		}
		segments = append(segments, buildWAV(format, pcm[start:end]))
	}
	return segments, nil
}
