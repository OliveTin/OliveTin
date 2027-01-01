package tpl

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyTemplatesToExecToolConfig(t *testing.T) {
	source := map[string]any{
		"image": "app:{{ tag }}",
		"env":   map[string]any{"TAG": "{{ .Arguments.tag }}"},
		"args":  []any{"--tag", "{{ tag }}", 3, true},
	}

	out, err := ApplyTemplatesToExecToolConfig(source, nil, map[string]string{"tag": "v1"})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"image": "app:v1",
		"env":   map[string]any{"TAG": "v1"},
		"args":  []any{"--tag", "v1", 3, true},
	}, out)
	assert.Equal(t, "app:{{ tag }}", source["image"], "the config itself must not change")
}

func TestApplyTemplatesToExecToolConfigErrors(t *testing.T) {
	_, err := ApplyTemplatesToExecToolConfig(map[string]any{"image": "{{ missing }}"}, nil, nil)
	require.Error(t, err)

	nested := map[string]any{}
	for range maxExecToolConfigDepth + 1 {
		nested = map[string]any{"inner": nested}
	}
	_, err = ApplyTemplatesToExecToolConfig(nested, nil, nil)
	require.Error(t, err)
}
