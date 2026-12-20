package logfilter

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/vm"
)

// DefaultScanBudget is how many bytes of log text one evaluation (for
// example, one GetLogs request) may lowercase and search before it stops.
const DefaultScanBudget = 256 << 20

// ErrScanBudgetExceeded is returned once an evaluation has searched more log
// text than its budget allows.
var ErrScanBudgetExceeded = errors.New("filter searched too much log output; use a narrower filter or a date filter")

// evalEnv is the environment programs run against. includes() and hasTag()
// are fields rather than global functions so that they use per-evaluation
// state: both lowercase record text, which is charged to the scan budget.
type evalEnv struct {
	Includes func(params ...any) (any, error) `expr:"includes"`
	HasTag   func(params ...any) (any, error) `expr:"hasTag"`
	Record
}

type loweredString struct {
	original string
	lower    string
}

// Evaluator runs one compiled filter against many log records. It lowercases
// each field at most once per record, stops when its context is done, and
// stops once it has searched DefaultScanBudget bytes.
type Evaluator struct {
	ctx     context.Context
	program *vm.Program
	lowered []loweredString
	budget  int64
	scanned int64
}

// NewEvaluator returns an Evaluator for program. A nil program matches every record.
func NewEvaluator(ctx context.Context, program *vm.Program) *Evaluator {
	return &Evaluator{ctx: ctx, program: program, budget: DefaultScanBudget}
}

// Match evaluates the filter against one record.
func (evaluator *Evaluator) Match(record Record) (bool, error) {
	if evaluator.program == nil {
		return true, nil
	}
	if err := evaluator.ctx.Err(); err != nil {
		return false, err
	}

	clear(evaluator.lowered)
	evaluator.lowered = evaluator.lowered[:0]

	return runProgram(evaluator.program, evalEnv{Record: record, Includes: evaluator.includes, HasTag: evaluator.hasTag})
}

func runProgram(program *vm.Program, env evalEnv) (bool, error) {
	result, err := expr.Run(program, env)
	if err != nil {
		return false, err
	}

	matched, ok := result.(bool)
	if !ok {
		return false, fmt.Errorf("filter expression must return a boolean")
	}

	return matched, nil
}

func (evaluator *Evaluator) includes(params ...any) (any, error) {
	haystack, needle, err := includesArguments(params)
	if err != nil {
		return nil, err
	}
	return evaluator.containsFold(haystack, needle)
}

func (evaluator *Evaluator) hasTag(params ...any) (any, error) {
	tags, needle, err := hasTagArguments(params)
	if err != nil {
		return nil, err
	}
	return evaluator.tagListIncludes(tags, needle)
}

func hasTagArguments(params []any) ([]string, string, error) {
	if len(params) < 2 {
		return nil, "", fmt.Errorf("hasTag expects 2 arguments, got %d", len(params))
	}
	tags, ok := params[0].([]string)
	if !ok {
		return nil, "", fmt.Errorf("expected []string for tags")
	}
	needle, ok := params[1].(string)
	if !ok {
		return nil, "", fmt.Errorf("expected string for needle")
	}
	return tags, needle, nil
}

func (evaluator *Evaluator) tagListIncludes(tags []string, needle string) (bool, error) {
	for _, tag := range tags {
		found, err := evaluator.containsFold(tag, needle)
		if found || err != nil {
			return found, err
		}
	}
	return false, nil
}

func includesArguments(params []any) (string, string, error) {
	if len(params) < 2 {
		return "", "", fmt.Errorf("includes expects 2 arguments, got %d", len(params))
	}
	haystack, ok := params[0].(string)
	if !ok {
		return "", "", fmt.Errorf("expected string for haystack")
	}
	needle, ok := params[1].(string)
	if !ok {
		return "", "", fmt.Errorf("expected string for needle")
	}
	return haystack, needle, nil
}

func (evaluator *Evaluator) containsFold(haystack, needle string) (bool, error) {
	lowerHaystack, err := evaluator.lower(haystack)
	if err != nil {
		return false, err
	}
	lowerNeedle, err := evaluator.lower(needle)
	if err != nil {
		return false, err
	}
	if err := evaluator.spend(len(lowerHaystack)); err != nil {
		return false, err
	}
	return strings.Contains(lowerHaystack, lowerNeedle), nil
}

// lower returns the lowercase form of value, reusing the result when the same
// string (usually the same field of the current record) was lowercased
// already. Comparing costs far less than lowercasing again: strings of
// different lengths are rejected at once.
func (evaluator *Evaluator) lower(value string) (string, error) {
	for _, cached := range evaluator.lowered {
		if cached.original == value {
			return cached.lower, nil
		}
	}
	if err := evaluator.spend(len(value)); err != nil {
		return "", err
	}

	lower := strings.ToLower(value)
	evaluator.lowered = append(evaluator.lowered, loweredString{original: value, lower: lower})
	return lower, nil
}

func (evaluator *Evaluator) spend(n int) error {
	evaluator.scanned += int64(n)
	if evaluator.scanned > evaluator.budget {
		return ErrScanBudgetExceeded
	}
	return nil
}
