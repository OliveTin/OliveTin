package executor

import (
	"bytes"
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	authpublic "github.com/OliveTin/OliveTin/internal/auth/authpublic"
	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testOutputMarker = "OliveTin::output truncated"

func newTestOutputStreamer(cfg *config.Config) *OutputStreamer {
	e := DefaultExecutor(cfg)
	req := &ExecutionRequest{Cfg: cfg, executor: e, logEntry: &InternalLogEntry{}}
	return &OutputStreamer{Req: req}
}

func writeNumberedChunks(t *testing.T, streamer *OutputStreamer, chunkSize, count int) string {
	t.Helper()
	last := ""
	for i := range count {
		chunk := fmt.Sprintf("%08d", i) + strings.Repeat("x", chunkSize-9) + "\n"
		n, err := streamer.Write([]byte(chunk))
		require.NoError(t, err)
		require.Equal(t, len(chunk), n)
		last = chunk
	}
	return last
}

func TestOutputStreamerKeepsOnlyTheTail(t *testing.T) {
	cfg := config.DefaultConfig()
	streamer := newTestOutputStreamer(cfg)

	last := writeNumberedChunks(t, streamer, 32*1024, 96) // 3 MiB

	output := streamer.String()
	assert.True(t, strings.HasPrefix(output, testOutputMarker), "truncated output should start with a marker")
	assert.LessOrEqual(t, len(output), 1<<20+200)
	assert.True(t, strings.HasSuffix(output, last), "the most recent output must be kept")
	assert.NotContains(t, output, "00000000xxx", "the oldest output should be dropped")
}

func TestOutputStreamerDoesNotMarkShortOutput(t *testing.T) {
	streamer := newTestOutputStreamer(config.DefaultConfig())

	_, err := streamer.Write([]byte("hello\n"))
	require.NoError(t, err)

	assert.Equal(t, "hello\n", streamer.String())
}

func TestOutputStreamerWriteDoesNotCopyWholeBufferPerChunk(t *testing.T) {
	streamer := newTestOutputStreamer(config.DefaultConfig())
	chunk := bytes.Repeat([]byte("a"), 4*1024)

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for range 4096 { // 16 MiB in 4 KiB chunks
		_, err := streamer.Write(chunk)
		require.NoError(t, err)
	}
	runtime.ReadMemStats(&after)

	assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(64<<20), "writing output should cost about the size of the output, not the square of it")
}

func TestLargeActionOutputIsTruncatedToTail(t *testing.T) {
	cfg := config.DefaultConfig()
	e := DefaultExecutor(cfg)
	cfg.Actions = append(cfg.Actions, &config.Action{
		Title:   "big",
		Shell:   "head -c 3145728 /dev/zero | tr '\\0' 'a' | fold -w 100; echo the-end",
		Timeout: 60,
	})
	cfg.Sanitize()
	e.RebuildActionMap()

	req := ExecutionRequest{
		AuthenticatedUser: &authpublic.AuthenticatedUser{Username: "u"},
		Cfg:               cfg,
		Binding:           e.FindBindingWithNoEntity(cfg.Actions[0]),
	}
	wg, _ := e.ExecRequest(&req)
	wg.Wait()

	output := req.LogEntry().Output
	assert.True(t, strings.HasPrefix(output, testOutputMarker))
	assert.LessOrEqual(t, len(output), 1<<20+200)
	assert.Contains(t, output, "the-end\n")
}

func TestOutputStreamerUsesConfiguredLimit(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.LogOutputMaxBytes = 10

	streamer := newTestOutputStreamer(cfg)
	_, err := streamer.Write([]byte("0123456789abcdefghij"))
	require.NoError(t, err)

	assert.Equal(t, "OliveTin::output truncated, showing the last 10 bytes\nabcdefghij", streamer.String())
}

func TestOutputStreamerDoesNotStartWithPartialCharacter(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.LogOutputMaxBytes = 4

	streamer := newTestOutputStreamer(cfg)
	_, err := streamer.Write([]byte("aaaaé€"))
	require.NoError(t, err)

	assert.True(t, strings.HasSuffix(streamer.String(), "\n€"))
}

func TestRunningActionOutputIsVisibleBeforeItFinishes(t *testing.T) {
	cfg := config.DefaultConfig()
	e := DefaultExecutor(cfg)
	cfg.Actions = append(cfg.Actions, &config.Action{
		Title:   "slow",
		Shell:   "echo first-line; sleep 5",
		Timeout: 10,
	})
	cfg.Sanitize()
	e.RebuildActionMap()

	req := ExecutionRequest{
		AuthenticatedUser: &authpublic.AuthenticatedUser{Username: "u"},
		Cfg:               cfg,
		Binding:           e.FindBindingWithNoEntity(cfg.Actions[0]),
	}
	wg, trackingID := e.ExecRequest(&req)

	require.Eventually(t, func() bool {
		snapshot, ok := e.SnapshotLog(trackingID)
		return ok && !snapshot.ExecutionFinished && snapshot.Output == "first-line\n"
	}, 4*time.Second, 20*time.Millisecond)

	entry, ok := e.GetLog(trackingID)
	require.True(t, ok)
	assert.Equal(t, "first-line\n", entry.Output)

	require.NoError(t, e.Kill(entry))
	wg.Wait()
}

func TestOutputStreamerSurvivesAHugeLimit(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.LogOutputMaxBytes = math.MaxInt/2 + 1
	streamer := newTestOutputStreamer(cfg)

	require.NotPanics(t, func() {
		_, err := streamer.Write([]byte("hello\n"))
		require.NoError(t, err)
	})
	assert.Equal(t, "hello\n", streamer.String())
}
