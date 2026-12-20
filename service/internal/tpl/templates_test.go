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

func TestParseTemplateForHTMLEscapesUnquotedAttribute(t *testing.T) {
	ent := &entities.Entity{Data: map[string]any{"image": `x onerror=alert(1)`}}

	out := ParseTemplateForHTML(`<img src={{ .CurrentEntity.image }} alt={{ .CurrentEntity.image }}>`, ent, false)

	assert.NotContains(t, out, " onerror=")
	assert.Equal(t, `<img src=x%20onerror&#61;alert%281%29 alt=x&#32;onerror&#61;alert(1)>`, out)
}

func TestParseTemplateForHTMLEscapesQuotedAttribute(t *testing.T) {
	ent := &entities.Entity{Data: map[string]any{"name": `a" onmouseover="alert(1)`}}

	out := ParseTemplateForHTML(`<span title="{{ .CurrentEntity.name }}">x</span>`, ent, false)

	assert.Equal(t, `<span title="a&#34; onmouseover=&#34;alert(1)">x</span>`, out)
}

func TestParseTemplateForHTMLNeutralisesJavascriptURL(t *testing.T) {
	ent := &entities.Entity{Data: map[string]any{"link": `javascript:alert(1)`}}

	out := ParseTemplateForHTML(`<a href="{{ .CurrentEntity.link }}">open</a>`, ent, false)

	assert.NotContains(t, out, "javascript:")
	assert.Equal(t, `<a href="#ZgotmplZ">open</a>`, out)
}

func TestParseTemplateForHTMLKeepsOrdinaryURL(t *testing.T) {
	ent := &entities.Entity{Data: map[string]any{"image": `custom-webui/server 1.png`}}

	out := ParseTemplateForHTML(`<img src="{{ .CurrentEntity.image }}" />`, ent, false)

	assert.Equal(t, `<img src="custom-webui/server%201.png" />`, out)
}

func TestParseTemplateForHTMLEscapesTextContent(t *testing.T) {
	ent := &entities.Entity{Data: map[string]any{"state": `<script>alert(1)</script>`}}

	out := ParseTemplateForHTML(`<strong>{{ .CurrentEntity.state }}</strong>`, ent, false)

	assert.Equal(t, `<strong>&lt;script&gt;alert(1)&lt;/script&gt;</strong>`, out)
}

func TestParseTemplateForHTMLAllowHtmlKeepsAttributeValues(t *testing.T) {
	ent := &entities.Entity{Data: map[string]any{"image": `x onerror=alert(1)`, "link": `javascript:alert(1)`}}

	out := ParseTemplateForHTML(`<img src={{ .CurrentEntity.image }}><a href="{{ .CurrentEntity.link }}">`, ent, true)

	assert.Equal(t, `<img src=x onerror=alert(1)><a href="javascript:alert(1)">`, out)
}

func TestParseTemplateForHTMLKeepsStaticIcons(t *testing.T) {
	icons := []string{
		`&#x1F600;`,
		"\U0001F600",
		`<img src="custom-webui/x.png" />`,
		`<iconify-icon icon="mdi:server"></iconify-icon>`,
		`<i class="fa fa-server"`,
	}

	for _, icon := range icons {
		assert.Equal(t, icon, ParseTemplateForHTML(icon, &entities.Entity{Data: map[string]any{}}, false))
		assert.Equal(t, icon, ParseTemplateForHTML(icon, nil, false))
	}
}

func TestParseTemplateForHTMLSupportsLegacySyntaxAndFuncs(t *testing.T) {
	ent := &entities.Entity{Data: map[string]any{"hostname": `<h>`, "count": 3}}

	out := ParseTemplateForHTML(`{{ server.hostname }} {{ .CurrentEntity.count | Json }} {{ .CurrentEntity.hostname | Json }}`, ent, false)

	assert.Equal(t, `&lt;h&gt; 3 &#34;\u003ch\u003e&#34;`, out)
}

func TestParseTemplateForHTMLKeepsEnvHTML(t *testing.T) {
	saved := cachedEnvMap
	cachedEnvMap = map[string]string{"ICON": `<img src="/custom-webui/x.png" />`}
	defer func() { cachedEnvMap = saved }()

	ent := &entities.Entity{Data: map[string]any{"name": `<b>`}}

	out := ParseTemplateForHTML(`{{ .Env.ICON }} {{ .CurrentEntity.name }}`, ent, false)

	assert.Equal(t, `<img src="/custom-webui/x.png" /> &lt;b&gt;`, out)
}

func TestParseTemplateForHTMLFailsClosed(t *testing.T) {
	ent := &entities.Entity{Data: map[string]any{"name": `x`}}

	assert.Empty(t, ParseTemplateForHTML(`<img src="{{ .CurrentEntity.name }}`, ent, false))
}
