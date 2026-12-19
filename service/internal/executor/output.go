package executor

import (
	"fmt"
	"sync"
	"unicode/utf8"

	config "github.com/OliveTin/OliveTin/internal/config"
)

// OutputStreamer collects a command's stdout and stderr. It keeps at most
// logOutputMaxBytes of the most recent output, and each Write costs about the
// size of the chunk written, however much output came before it.
type OutputStreamer struct {
	Req       *ExecutionRequest
	buf       []byte
	truncated bool
	mu        sync.Mutex
}

func (ost *OutputStreamer) Write(o []byte) (n int, err error) {
	for _, listener := range ost.Req.executor.copyListeners() {
		listener.OnOutputChunk(o, ost.Req.TrackingID)
	}

	ost.mu.Lock()
	defer ost.mu.Unlock()

	ost.buf = append(ost.buf, o...)
	ost.dropOldOutput()

	return len(o), nil
}

// dropOldOutput lets the buffer grow to twice the limit before moving the
// tail to the front, so the copy is paid for by the output written since the
// last one.
func (ost *OutputStreamer) dropOldOutput() {
	limit := ost.limit()
	if len(ost.buf)-limit <= limit {
		return
	}

	kept := copy(ost.buf, ost.buf[len(ost.buf)-limit:])
	ost.buf = ost.buf[:kept]
	ost.truncated = true
}

func (ost *OutputStreamer) String() string {
	ost.mu.Lock()
	defer ost.mu.Unlock()

	limit := ost.limit()
	if !ost.truncated && len(ost.buf) <= limit {
		return string(ost.buf)
	}

	return truncatedOutputMarker(limit) + string(trimPartialRune(ost.buf[max(0, len(ost.buf)-limit):]))
}

func (ost *OutputStreamer) limit() int {
	if ost.Req == nil || ost.Req.Cfg == nil || ost.Req.Cfg.LogOutputMaxBytes <= 0 {
		return config.DefaultLogOutputMaxBytes
	}
	return ost.Req.Cfg.LogOutputMaxBytes
}

// trimPartialRune drops UTF-8 continuation bytes left at the start of the
// tail when the cut fell in the middle of a character.
func trimPartialRune(tail []byte) []byte {
	for i := 0; i < utf8.UTFMax && len(tail) > 0 && !utf8.RuneStart(tail[0]); i++ {
		tail = tail[1:]
	}
	return tail
}

func truncatedOutputMarker(limit int) string {
	return "OliveTin::output truncated, showing the last " + formatByteSize(limit) + "\n"
}

func formatByteSize(n int) string {
	if n%(1<<20) == 0 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return fmt.Sprintf("%d bytes", n)
}
