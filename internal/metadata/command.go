package metadata

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

var (
	errToolUnavailable = errors.New("metadata tool unavailable")
	errToolTimeout     = errors.New("metadata tool timed out")
	errOutputTooLarge  = errors.New("metadata tool output limit exceeded")
	errToolFailed      = errors.New("metadata tool failed")
)

type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int64
	exceeded bool
	cancel   context.CancelFunc
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.limit <= 0 {
		b.buf.Write(p)
		return len(p), nil
	}
	remaining := b.limit - int64(b.buf.Len())
	if remaining <= 0 {
		b.exceeded = true
		if b.cancel != nil {
			b.cancel()
		}
		return len(p), nil
	}
	if int64(len(p)) > remaining {
		b.buf.Write(p[:remaining])
		b.exceeded = true
		if b.cancel != nil {
			b.cancel()
		}
		return len(p), nil
	}
	b.buf.Write(p)
	return len(p), nil
}

func runLimitedCommand(parent context.Context, timeout time.Duration, maxOutput int64, env []string, name string, args ...string) ([]byte, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	stdout := &limitedBuffer{limit: maxOutput, cancel: cancel}
	stderr := &limitedBuffer{limit: 16 << 10}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = 2 * time.Second
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	err := cmd.Run()
	if stdout.exceeded {
		return nil, errOutputTooLarge
	}
	if parent.Err() != nil {
		return nil, parent.Err()
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, errToolTimeout
	}
	if err != nil {
		var execErr *exec.Error
		if errors.As(err, &execErr) && errors.Is(execErr.Err, exec.ErrNotFound) {
			return nil, errToolUnavailable
		}
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return nil, errToolUnavailable
		}
		return nil, errToolFailed
	}
	return stdout.buf.Bytes(), nil
}

func toolNote(tool string, err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errToolUnavailable):
		return tool + " is not available"
	case errors.Is(err, errToolTimeout):
		return tool + " timed out while reading metadata"
	case errors.Is(err, errOutputTooLarge):
		return tool + " output exceeded the size limit"
	default:
		return tool + " could not read this file"
	}
}

func normalizeMIME(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if index := strings.IndexByte(value, ';'); index >= 0 {
		value = strings.TrimSpace(value[:index])
	}
	return value
}
