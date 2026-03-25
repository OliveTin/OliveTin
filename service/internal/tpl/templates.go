package tpl

import (
	"encoding/json"
	"fmt"
	htmltemplate "html/template"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/OliveTin/OliveTin/internal/entities"
	"github.com/OliveTin/OliveTin/internal/env"
	"github.com/OliveTin/OliveTin/internal/installationinfo"
	log "github.com/sirupsen/logrus"
)

func jsonFunc(v any) (string, error) {
	if v == nil {
		return "null", nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// Root template (funcs/options). parseTemplate clones before Parse — text/template
// must not receive concurrent Parse calls on the same instance.
var tpl = template.New("tpl").
	Option("missingkey=error").
	Funcs(template.FuncMap{"Json": jsonFunc})

// Root template for output shown as HTML. html/template escapes each value
// for where it lands (text, attribute, unquoted attribute, URL, ...). Like
// tpl, it is cloned before every Parse.
var htmlTpl = htmltemplate.New("htmlTpl").
	Option("missingkey=error").
	Funcs(htmltemplate.FuncMap{"Json": jsonFunc})

type olivetinInfo struct {
	Build   *installationinfo.BuildInfo
	Runtime *installationinfo.RuntimeInfo
}

var legacyArgumentRegex = regexp.MustCompile(`{{\s*([a-zA-Z0-9_]+)\s*}}`)
var legacyEntityPropertiesRegex = regexp.MustCompile(`{{\s*([a-zA-Z0-9_]+)\.([a-zA-Z0-9_\.]+)\s*}}`)

type generalTemplateContext struct {
	OliveTin olivetinInfo
	Env      map[string]string
}

type actionTemplateContext struct {
	CurrentEntity any
	Arguments     map[string]string

	// These are deliberately repeated because embedding structs
	// won't work in text/template.
	OliveTin olivetinInfo
	Env      map[string]string
}

var (
	cachedOliveTinInfo olivetinInfo
	cachedEnvMap       map[string]string
)

func init() {
	cachedOliveTinInfo = olivetinInfo{
		Build:   installationinfo.Build,
		Runtime: installationinfo.Runtime,
	}

	cachedEnvMap = env.BuildEnvMap()
}

func GetNewGeneralTemplateContext() *generalTemplateContext {
	return &generalTemplateContext{
		OliveTin: cachedOliveTinInfo,
		Env:      cachedEnvMap,
	}
}

func migrateLegacyEntityProperties(rawShellCommand string) string {
	foundArgumentNames := legacyEntityPropertiesRegex.FindAllStringSubmatch(rawShellCommand, -1)

	for _, match := range foundArgumentNames {
		entityName := match[1]
		argName := match[2]
		fullMatch := match[0] // The entire matched string like "{{ server.hostname }}"

		if strings.Contains(argName, ".") {
			replacement := "{{ .CurrentEntity." + argName + " }}"

			rawShellCommand = strings.ReplaceAll(rawShellCommand, fullMatch, replacement)

			log.WithFields(log.Fields{
				"old": entityName,
				"new": ".CurrentEntity",
			}).Debugf("Legacy entity variable name found, changing to CurrentEntity")
			continue
		}

		if !strings.HasPrefix(argName, ".Arguments.") {
			replacement := "{{ .CurrentEntity." + argName + " }}"

			rawShellCommand = strings.ReplaceAll(rawShellCommand, fullMatch, replacement)

			log.WithFields(log.Fields{
				"old": argName,
				"new": ".CurrentEntity." + argName,
			}).Debugf("Legacy variable name found, changing to CurrentEntity")
		}
	}

	return rawShellCommand
}

func migrateLegacyArgumentNames(rawShellCommand string) string {
	matches := legacyArgumentRegex.FindAllStringSubmatchIndex(rawShellCommand, -1)

	for _, match := range slices.Backward(matches) {
		fullMatchStart := match[0]
		fullMatchEnd := match[1]
		argNameStart := match[2]
		argNameEnd := match[3]

		argName := rawShellCommand[argNameStart:argNameEnd]

		log.WithFields(log.Fields{
			"old": argName,
			"new": ".Arguments." + argName,
		}).Debugf("Legacy variable name found, changing to Argument")

		replacement := "{{ .Arguments." + argName + " }}"
		rawShellCommand = rawShellCommand[:fullMatchStart] + replacement + rawShellCommand[fullMatchEnd:]
	}

	return rawShellCommand
}

func ParseTemplateWithActionContext(source string, ent *entities.Entity, args map[string]string) (string, error) {
	source = migrateLegacyArgumentNames(source)
	source = migrateLegacyEntityProperties(source)

	result, err := parseTemplate(source, newActionTemplateContext(ent, args))

	if isMissingArgumentError, argName := checkMissingArgumentError(err); isMissingArgumentError {
		return "", fmt.Errorf("required arg not provided: %s", argName)
	}

	if err != nil {
		return "", err
	}

	return result, nil
}

func newActionTemplateContext(ent *entities.Entity, args map[string]string) *actionTemplateContext {
	var entdata any

	if ent != nil {
		entdata = ent.Data
	}

	return &actionTemplateContext{
		OliveTin: cachedOliveTinInfo,
		Env:      cachedEnvMap,

		Arguments:     args,
		CurrentEntity: entdata,
	}
}

func checkMissingArgumentError(err error) (bool, string) {
	if err == nil {
		return false, ""
	}

	if strings.Contains(err.Error(), "map has no entry for key") {
		re := regexp.MustCompile(`\.Arguments\.(\w+)`)
		match := re.FindStringSubmatch(err.Error())
		if len(match) > 1 {
			return true, match[1]
		}
	}

	return false, ""
}

func parseTemplate(source string, data any) (string, error) {
	clone, err := tpl.Clone()
	if err != nil {
		return "", err
	}

	t, err := clone.Parse(source)

	if err != nil {
		return "", err
	}

	var sb strings.Builder
	err = t.Execute(&sb, data)

	if err != nil {
		log.WithFields(log.Fields{
			"source": source,
			"err":    err,
		}).Errorf("Error executing template")

		return "", err
	} else {
		return sb.String(), nil
	}
}

const maxExecToolConfigDepth = 64

// ApplyTemplatesToExecToolConfig recursively applies action templates to all string values in config.
// Depth-first over maps and slices; only string values are templated. Returns an error if any template fails.
func ApplyTemplatesToExecToolConfig(config map[string]any, ent *entities.Entity, args map[string]string) (map[string]any, error) {
	out, err := applyTemplatesToValue(config, ent, args, 0)
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, nil
	}
	return out.(map[string]any), nil
}

func applyTemplatesToValue(v any, ent *entities.Entity, args map[string]string, depth int) (any, error) {
	if depth > maxExecToolConfigDepth {
		return nil, fmt.Errorf("execTool config nested too deeply")
	}
	if s, ok := v.(string); ok {
		return ParseTemplateWithActionContext(s, ent, args)
	}
	return applyTemplatesToComposite(v, ent, args, depth)
}

func applyTemplatesToComposite(v any, ent *entities.Entity, args map[string]string, depth int) (any, error) {
	if m, ok := v.(map[string]any); ok {
		return applyTemplatesToMap(m, ent, args, depth)
	}
	if items, ok := v.([]any); ok {
		return applyTemplatesToSliceAny(items, ent, args, depth)
	}
	if strItems, ok := v.([]string); ok {
		return applyTemplatesToSliceAny(stringSliceAsAnySlice(strItems), ent, args, depth)
	}
	return v, nil
}

func stringSliceAsAnySlice(val []string) []any {
	out := make([]any, len(val))
	for i, s := range val {
		out[i] = s
	}
	return out
}

func applyTemplatesToMap(val map[string]any, ent *entities.Entity, args map[string]string, depth int) (map[string]any, error) {
	result := make(map[string]any, len(val))
	for k, elem := range val {
		transformed, err := applyTemplatesToValue(elem, ent, args, depth+1)
		if err != nil {
			return nil, err
		}
		result[k] = transformed
	}
	return result, nil
}

func applyTemplatesToSliceAny(val []any, ent *entities.Entity, args map[string]string, depth int) ([]any, error) {
	result := make([]any, len(val))
	for i, elem := range val {
		transformed, err := applyTemplatesToValue(elem, ent, args, depth+1)
		if err != nil {
			return nil, err
		}
		result[i] = transformed
	}
	return result, nil
}

func ParseTemplateOfActionBeforeExec(source string, ent *entities.Entity) string {
	result, err := ParseTemplateWithActionContext(source, ent, nil)
	if err != nil {
		log.WithFields(log.Fields{
			"source": source,
			"err":    err,
		}).Errorf("Error parsing template of action before exec")
		return ""
	}
	return result
}

// CheckActionTemplateParses migrates legacy template syntax and reports parse
// errors only (execution against entity/argument data is not attempted).
func CheckActionTemplateParses(source string) error {
	if source == "" {
		return nil
	}

	source = migrateLegacyArgumentNames(source)
	source = migrateLegacyEntityProperties(source)

	clone, err := tpl.Clone()
	if err != nil {
		return err
	}

	_, err = clone.Parse(source)
	return err
}

/*
func ParseTemplateBoolWith(source string, ent *entities.Entity) bool {
	source = strings.TrimSpace(source)

	tplBool := ParseTemplateOfActionBeforeExec(source, ent)

	return tplBool == "true"
}
*/

// ParseTemplateForHTML renders a template whose result the web UI shows as
// HTML (display titles, action icons). The template source is operator
// config and may contain HTML. Entity field values are escaped by
// html/template for where they land (text, attribute, unquoted attribute,
// URL, ...), unless allowHtml (config insecureAllowHtml) is set. .Env values
// come from the operator, like the template, so they are not escaped. If the
// template cannot be rendered safely, the result is empty.
func ParseTemplateForHTML(source string, ent *entities.Entity, allowHtml bool) string {
	if allowHtml || ent == nil || !strings.Contains(source, "{{") {
		return ParseTemplateOfActionBeforeExec(source, ent)
	}

	return parseHTMLTemplateOrEmpty(source, ent)
}

// htmlTemplateContext is actionTemplateContext for html/template, with .Env
// marked as trusted HTML. There are no arguments when rendering HTML.
type htmlTemplateContext struct {
	CurrentEntity any
	Arguments     map[string]string
	OliveTin      olivetinInfo
	Env           map[string]htmltemplate.HTML
}

func newHTMLTemplateContext(ent *entities.Entity) *htmlTemplateContext {
	env := make(map[string]htmltemplate.HTML, len(cachedEnvMap))

	for k, v := range cachedEnvMap {
		env[k] = htmltemplate.HTML(v) // #nosec G203 -- operator environment, trusted like config
	}

	return &htmlTemplateContext{
		CurrentEntity: ent.Data,
		OliveTin:      cachedOliveTinInfo,
		Env:           env,
	}
}

func parseHTMLTemplateOrEmpty(source string, ent *entities.Entity) string {
	result, err := parseHTMLTemplate(source, newHTMLTemplateContext(ent))
	if err != nil {
		log.WithFields(log.Fields{
			"source": source,
			"err":    err,
		}).Errorf("Error parsing HTML template")

		return ""
	}

	return result
}

func parseHTMLTemplate(source string, data any) (string, error) {
	source = migrateLegacyArgumentNames(source)
	source = migrateLegacyEntityProperties(source)

	clone, err := htmlTpl.Clone()
	if err != nil {
		return "", err
	}

	t, err := clone.Parse(source)
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	err = t.Execute(&sb, data)

	return sb.String(), err
}
