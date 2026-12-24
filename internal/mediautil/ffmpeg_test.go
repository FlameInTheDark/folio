package mediautil

import (
	"bytes"
	"context"
	"encoding/binary"
	"os/exec"
	"testing"
)

func makeTestWAV(seconds int) []byte {
	dataLen := 16000 * 2 * seconds
	buf := make([]byte, 44+dataLen)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataLen))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], 16000)
	binary.LittleEndian.PutUint32(buf[28:32], 32000)
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataLen))
	return buf
}

func TestSplitWAV(t *testing.T) {
	wav := makeTestWAV(150)
	segments, err := SplitWAV(wav, 60)
	if err != nil {
		t.Fatalf("split wav: %v", err)
	}
	if len(segments) != 3 {
		t.Fatalf("segments = %d, want 3", len(segments))
	}
	for i, segment := range segments {
		format, pcm, err := parseWAV(segment)
		if err != nil {
			t.Fatalf("segment %d parse: %v", i, err)
		}
		if format.sampleRate != 16000 || format.channels != 1 || len(pcm) == 0 {
			t.Fatalf("segment %d invalid: format=%+v pcm=%d", i, format, len(pcm))
		}
	}
}

func requireFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
}

func TestExtractVideoFramesWithTimestampsSpreadAcrossVideo(t *testing.T) {
	requireFFmpeg(t)
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	ctx := context.Background()
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=160x120:rate=10:duration=10",
		"-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1")
	mp4, err := cmd.Output()
	if err != nil || len(mp4) == 0 {
		t.Fatalf("generate mp4: %v", err)
	}
	frames, err := ExtractVideoFramesWithTimestamps(ctx, mp4, 3)
	if err != nil {
		t.Fatalf("extract frames with timestamps: %v", err)
	}
	if len(frames) < 2 {
		t.Fatalf("frames = %d, want at least 2", len(frames))
	}
	for i, frame := range frames {
		if len(frame.Data) < 4 || frame.Data[0] != 0xFF || frame.Data[1] != 0xD8 {
			t.Fatalf("frame %d is not a jpeg", i)
		}
		if frame.TimestampSeconds < 0 {
			t.Fatalf("frame %d timestamp = %v", i, frame.TimestampSeconds)
		}
		if i > 0 && frame.TimestampSeconds <= frames[i-1].TimestampSeconds {
			t.Fatalf("timestamps not increasing: %+v", frames)
		}
	}
	if frames[len(frames)-1].TimestampSeconds < 3 {
		t.Fatalf("last frame timestamp = %v, want frames spread across a 10s video", frames[len(frames)-1].TimestampSeconds)
	}
}

func TestTranscodeAudioAndFramesPipes(t *testing.T) {
	requireFFmpeg(t)
	ctx := context.Background()

	wav := makeTestWAV(2)
	converted, err := TranscodeAudioWAV(ctx, wav, 2)
	if err != nil {
		t.Fatalf("transcode wav: %v", err)
	}
	if len(converted) <= 44 {
		t.Fatal("expected non-empty wav output")
	}

	// Generate a small mp4 with audio+video and extract both via pipes.
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=160x120:rate=10:duration=3",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=3",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest",
		"-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1")
	mp4, err := cmd.Output()
	if err != nil || len(mp4) == 0 {
		t.Fatalf("generate mp4: %v", err)
	}
	audio, err := TranscodeAudioWAV(ctx, mp4, 10)
	if err != nil {
		t.Fatalf("video audio transcode: %v", err)
	}
	segments, err := SplitWAV(audio, 1)
	if err != nil || len(segments) < 2 {
		t.Fatalf("video audio split: segments=%d err=%v", len(segments), err)
	}
	frames, err := ExtractVideoFrames(ctx, mp4, 2)
	if err != nil {
		t.Fatalf("extract frames: %v", err)
	}
	if len(frames) == 0 || len(frames[0]) < 4 || frames[0][0] != 0xFF || frames[0][1] != 0xD8 {
		t.Fatalf("invalid jpeg frames: count=%d", len(frames))
	}
	if !bytes.HasPrefix(frames[0], []byte{0xFF, 0xD8}) {
		t.Fatal("missing jpeg marker")
	}
}
