package executor

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const argumentTypesDocPath = "../../../docs/modules/ROOT/pages/args/types.adoc"

func readArgumentTypesDoc(t *testing.T) string {
	t.Helper()

	content, err := os.ReadFile(argumentTypesDocPath)
	require.NoError(t, err)

	return string(content)
}

func argumentTypeTableRow(doc string, argType string) (string, bool) {
	row := regexp.MustCompile(`(?m)^\| ` + regexp.QuoteMeta(argType) + ` +\|.*$`)
	match := row.FindString(doc)

	return match, match != ""
}

// Operators read the reference table to pick a type, so every type that
// shell: refuses must say so in its own row, not only in the list below it.
func TestEveryShellUnsafeArgumentTypeIsDocumented(t *testing.T) {
	doc := readArgumentTypesDoc(t)
	_, blockedList, found := strings.Cut(doc, "[#shell-blocked-arg-types]")
	require.True(t, found, "the page must keep its list of types that cannot be used with shell:")

	for argType := range shellUnsafeArgumentTypes {
		assert.Contains(t, blockedList, "* `"+argType+"`", "%s must be in the list of types that cannot be used with shell:", argType)

		row, inTable := argumentTypeTableRow(doc, argType)
		if !inTable {
			continue
		}

		assert.Contains(t, strings.ToLower(row), "not allowed with `shell:`", "the table row for %s must say it cannot be used with shell:", argType)
	}
}
