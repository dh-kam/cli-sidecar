package adapter

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/Bhattisahb121/cli-sidecar/internal/config"
)

var errOutputTooLarge = errors.New("output exceeded configured limit")

// GenericAdapter works with any CLI tool that accepts a prompt as argument
// and outputs the response to stdout.
type GenericAdapter struct {
	cfg config.ToolConfig
}

// NewGenericAdapter creates a new adapter for any CLI tool.
func NewGenericAdapter(cfg config.ToolConfig) *GenericAdapter {
	return &GenericAdapter{cfg: cfg}
}

func (a *GenericAdapter) Name() string {
	return a.cfg.Name
}

func (a *GenericAdapter) Available() bool {
	_, err := exec.LookPath(a.cfg.Command)
	return err == nil
}

func (a *GenericAdapter) buildCmd(ctx context.Context, prompt string) *exec.Cmd {
	args := make([]string, len(a.cfg.Args))
	copy(args, a.cfg.Args)
	args = append(args, prompt)

	cmd := exec.CommandContext(ctx, a.cfg.Command, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	// Inherit environment and add custom env vars
	cmd.Env = os.Environ()
	for k, v := range a.cfg.Env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
	}

	return cmd
}

func (a *GenericAdapter) Execute(ctx context.Context, prompt string) (*Response, error) {
	cmd := a.buildCmd(ctx, prompt)

	stdout := newLimitedBuffer(a.cfg.MaxOutputBytes)
	stderr := newLimitedBuffer(a.cfg.MaxOutputBytes)
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		killProcessGroup(cmd)
		err = <-done
	}

	if err != nil {
		// Include stderr in error for debugging
		errMsg := err.Error()
		if stderr.Len() > 0 {
			errMsg = fmt.Sprintf("%s: %s", errMsg, strings.TrimSpace(stderr.String()))
		}
		if stdout.Exceeded() || stderr.Exceeded() {
			errMsg = errOutputTooLarge.Error()
		}
		return &Response{
			Output: stdout.String(),
			Error:  errMsg,
		}, nil
	}
	if stdout.Exceeded() || stderr.Exceeded() {
		return &Response{
			Output: stdout.String(),
			Error:  errOutputTooLarge.Error(),
		}, nil
	}

	return &Response{
		Output: strings.TrimSpace(stdout.String()),
	}, nil
}

func (a *GenericAdapter) Stream(ctx context.Context, prompt string) (<-chan StreamChunk, error) {
	cmd := a.buildCmd(ctx, prompt)

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to create stdout pipe: %w", err)
	}

	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to create stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start command: %w", err)
	}

	ch := make(chan StreamChunk, 64)
	stopWatcher := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			killProcessGroup(cmd)
		case <-stopWatcher:
		}
	}()

	go func() {
		defer close(ch)
		defer close(stopWatcher)

		// Read stderr in background for error reporting
		var stderrBuf bytes.Buffer
		stderrDone := make(chan error, 1)
		go func() {
			scanner := bufio.NewScanner(stderrPipe)
			scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
			for scanner.Scan() {
				stderrBuf.WriteString(scanner.Text() + "\n")
			}
			stderrDone <- scanner.Err()
		}()

		// Stream stdout line by line
		scanner := bufio.NewScanner(stdoutPipe)
		scanner.Buffer(make([]byte, 0, 256*1024), 1024*1024)

		var outputBytes int64
		for scanner.Scan() {
			text := scanner.Text() + "\n"
			outputBytes += int64(len(text))
			if a.cfg.MaxOutputBytes > 0 && outputBytes > a.cfg.MaxOutputBytes {
				killProcessGroup(cmd)
				sendChunk(ctx, ch, StreamChunk{Error: errOutputTooLarge.Error(), Done: true})
				_ = cmd.Wait()
				<-stderrDone
				return
			}
			select {
			case <-ctx.Done():
				killProcessGroup(cmd)
				sendChunk(ctx, ch, StreamChunk{Error: "cancelled", Done: true})
				_ = cmd.Wait()
				<-stderrDone
				return
			case ch <- StreamChunk{Text: text}:
			}
		}

		scanErr := scanner.Err()
		err := cmd.Wait()
		stderrErr := <-stderrDone

		if scanErr != nil {
			sendChunk(ctx, ch, StreamChunk{Error: scanErr.Error(), Done: true})
			return
		}
		if stderrErr != nil {
			sendChunk(ctx, ch, StreamChunk{Error: stderrErr.Error(), Done: true})
			return
		}
		if err != nil {
			errMsg := err.Error()
			if stderrBuf.Len() > 0 {
				errMsg = strings.TrimSpace(stderrBuf.String())
			}
			sendChunk(ctx, ch, StreamChunk{Error: errMsg, Done: true})
			return
		}

		sendChunk(ctx, ch, StreamChunk{Done: true})
	}()

	return ch, nil
}

func sendChunk(ctx context.Context, ch chan<- StreamChunk, chunk StreamChunk) bool {
	select {
	case ch <- chunk:
		return true
	default:
	}

	select {
	case ch <- chunk:
		return true
	case <-ctx.Done():
		return false
	}
}

func killProcessGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
}

type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int64
	exceeded bool
}

func newLimitedBuffer(limit int64) *limitedBuffer {
	return &limitedBuffer{limit: limit}
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.limit <= 0 {
		return b.buf.Write(p)
	}

	remaining := b.limit - int64(b.buf.Len())
	if remaining <= 0 {
		b.exceeded = true
		return 0, errOutputTooLarge
	}
	if int64(len(p)) > remaining {
		b.exceeded = true
		_, _ = b.buf.Write(p[:remaining])
		return int(remaining), errOutputTooLarge
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) Len() int {
	return b.buf.Len()
}

func (b *limitedBuffer) String() string {
	return b.buf.String()
}

func (b *limitedBuffer) Exceeded() bool {
	return b.exceeded
}
