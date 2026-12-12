package tpl

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/OliveTin/OliveTin/internal/entities"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseTemplateWithActionContext_Json(t *testing.T) {
	tests := []struct {
		name           string
		source         string
		ent            *entities.Entity
		args           map[string]string
		expectedOutput string
		expectError    bool
		checkJsonOnly  bool
	}{
		{
			name:           "Arguments piped to Json",
			source:         `echo {{ .Arguments | Json }}`,
			ent:            nil,
			args:           map[string]string{"value": "true", "ot_username": "alice"},
			expectedOutput: `echo `,
			expectError:    false,
			checkJsonOnly:  true,
		},
		{
			name:           "CurrentEntity field piped to Json",
			source:         `curl -d {{ .CurrentEntity.foo.bar | Json }}`,
			ent:            &entities.Entity{Data: map[string]any{"foo": map[string]any{"bar": "baz"}}},
			args:           nil,
			expectedOutput: `curl -d "baz"`,
			expectError:    false,
		},
		{
			name:           "CurrentEntity nested object piped to Json",
			source:         `curl --json -d {{ .CurrentEntity.payload | Json }}`,
			ent:            &entities.Entity{Data: map[string]any{"payload": map[string]any{"on": true}}},
			args:           nil,
			expectedOutput: `curl --json -d {"on":true}`,
			expectError:    false,
		},
		{
			name:           "Single argument value as Json",
			source:         `echo {{ .Arguments.value | Json }}`,
			ent:            nil,
			args:           map[string]string{"value": "hello"},
			expectedOutput: `echo "hello"`,
			expectError:    false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output, err := ParseTemplateWithActionContext(tt.source, tt.ent, tt.args)
			if tt.expectError {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			if tt.checkJsonOnly {
				assertJsonOutput(t, output, tt.expectedOutput, tt.args)
			} else {
				assert.Equal(t, tt.expectedOutput, output)
			}
		})
	}
}

func assertJsonOutput(t *testing.T, output, expectedPrefix string, args map[string]string) {
	t.Helper()
	prefix := strings.TrimSuffix(expectedPrefix, " ")
	assert.True(t, strings.HasPrefix(output, prefix), "output %q should start with %q", output, prefix)
	jsonPart := strings.TrimPrefix(output, prefix)
	jsonPart = strings.TrimSpace(jsonPart)
	var decoded map[string]string
	err := json.Unmarshal([]byte(jsonPart), &decoded)
	require.NoError(t, err)
	for k, v := range args {
		assert.Equal(t, v, decoded[k], "decoded JSON should contain %s=%s", k, v)
	}
	assert.Len(t, decoded, len(args))
}

func TestParseTemplateForHTMLEscapesEntityValues(t *testing.T) {
	ent := &entities.Entity{Data: map[string]any{
		"name":   `x<img src=x onerror=alert(1)>`,
		"nested": map[string]any{"list": []any{`<b>"a" & 'b'</b>`, 3}},
		"anykey": map[any]any{"k": "<u>"},
		"count":  7,
	}}

	out := ParseTemplateForHTML(`<strong>{{ .CurrentEntity.name }}</strong> {{ index .CurrentEntity.nested.list 0 }} {{ .CurrentEntity.count }} {{ index .CurrentEntity.anykey "k" }}`, ent, false)

	assert.Equal(t, `<strong>x&lt;img src=x onerror=alert(1)&gt;</strong> &lt;b&gt;&#34;a&#34; &amp; &#39;b&#39;&lt;/b&gt; 7 &lt;u&gt;`, out)
}

func TestParseTemplateForHTMLDoesNotModifyEntity(t *testing.T) {
	data := map[string]any{"name": `<i>x</i>`, "nested": map[string]any{"v": `<i>y</i>`}}
	ent := &entities.Entity{Data: data}

	ParseTemplateForHTML(`{{ .CurrentEntity.name }}`, ent, false)

	assert.Equal(t, `<i>x</i>`, data["name"])
	assert.Equal(t, `<i>y</i>`, data["nested"].(map[string]any)["v"])
}

func TestParseTemplateForHTMLAllowHtmlKeepsEntityValues(t *testing.T) {
	ent := &entities.Entity{Data: map[string]any{"name": `<i>x</i>`}}

	out := ParseTemplateForHTML(`{{ .CurrentEntity.name }}`, ent, true)

	assert.Equal(t, `<i>x</i>`, out)
}

func TestParseTemplateForHTMLWithoutEntity(t *testing.T) {
	assert.Equal(t, `<b>Static</b>`, ParseTemplateForHTML(`<b>Static</b>`, nil, false))
}

func TestParseTemplateOfActionBeforeExecKeepsEntityValuesUnescaped(t *testing.T) {
	ent := &entities.Entity{Data: map[string]any{"name": `a & b`}}

	assert.Equal(t, `a & b`, ParseTemplateOfActionBeforeExec(`{{ .CurrentEntity.name }}`, ent))
}
