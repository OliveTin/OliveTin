package logfilter

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// longestRepeatedIncludesFilter repeats includes() on Output as many times as
// the length limit allows.
func longestRepeatedIncludesFilter() string {
	term := `includes(Output,"zq")`
	parts := []string{term}
	for len(strings.Join(append(parts, term), "||")) <= maxFilterLength {
		parts = append(parts, term)
	}
	return strings.Join(parts, "||")
}

func largeOutputRecord() Record {
	return Record{Output: strings.Repeat("Some Log Line Output\n", 100*1024/21), Action: "a", User: "u", Status: "x"}
}

func allocatedBytes(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestMatchesLowercasesEachFieldOncePerEntry(t *testing.T) {
	program, err := Compile(longestRepeatedIncludesFilter())
	require.NoError(t, err)
	record := largeOutputRecord()

	allocated := allocatedBytes(func() {
		_, err = Matches(program, record)
	})

	require.NoError(t, err)
	assert.Less(t, allocated, uint64(3*len(record.Output)), "Output should be lowercased once, not once per includes() call")
}

func TestEvaluatorStopsWhenScanBudgetIsSpent(t *testing.T) {
	program, err := Compile(longestRepeatedIncludesFilter())
	require.NoError(t, err)
	record := largeOutputRecord()

	evaluator := NewEvaluator(t.Context(), program)
	evaluated := 0
	for range 2000 {
		_, err = evaluator.Match(record)
		if err != nil {
			break
		}
		evaluated++
	}

	require.ErrorIs(t, err, ErrScanBudgetExceeded)
	assert.Less(t, evaluated, 2000)
	assert.LessOrEqual(t, evaluator.scanned, int64(DefaultScanBudget)+int64(2*len(record.Output)))
}

func TestEvaluatorAllowsPlainSearchOverFullHistory(t *testing.T) {
	program, err := Compile("zq")
	require.NoError(t, err)
	record := Record{Output: strings.Repeat("Some Log Line Output\n", 10*1024/21)}

	evaluator := NewEvaluator(t.Context(), program)
	for range 2000 {
		matched, err := evaluator.Match(record)
		require.NoError(t, err)
		require.False(t, matched)
	}
}

func TestEvaluatorStopsWhenContextIsCancelled(t *testing.T) {
	program, err := Compile("zq")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	evaluator := NewEvaluator(ctx, program)
	_, err = evaluator.Match(Record{Output: "abc"})
	require.NoError(t, err)

	cancel()
	_, err = evaluator.Match(Record{Output: "abc"})
	require.ErrorIs(t, err, context.Canceled)
}

func TestEvaluatorIncludesIsCaseInsensitiveForFieldsAndLiterals(t *testing.T) {
	program, err := Compile(`includes(Output, "WORLD") && includes("Hello World", Action)`)
	require.NoError(t, err)

	matched, err := NewEvaluator(t.Context(), program).Match(Record{Output: "hello world", Action: "HELLO"})
	require.NoError(t, err)
	assert.True(t, matched)
}
