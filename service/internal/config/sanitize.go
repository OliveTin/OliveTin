package config

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/template"

	"github.com/OliveTin/OliveTin/internal/configissues"
	"github.com/OliveTin/OliveTin/internal/env"
	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
)

// Sanitize will look for common configuration issues, and fix them. For example,
// populating undefined fields - name -> title, etc.
func (cfg *Config) Sanitize() {
	cfg.sanitizeLogLevel()
	cfg.sanitizeAuthRequireGuestsToLogin()
	cfg.sanitizeLogHistoryPageSize()
	cfg.sanitizeLogHistoryLimit()
	cfg.sanitizeLogOutputMaxBytes()
	cfg.sanitizeLocalUsers()
	cfg.sanitizeSecurityHeaders()
	cfg.sanitizeOnClickDefaults()

	// log.Infof("cfg %p", cfg)

	for idx := range cfg.Actions {
		cfg.Actions[idx].sanitize(cfg)
	}

	cfg.sanitizeDashboardsForInlineActions()
	cfg.assignStableActionIDs()
	cfg.reportPendingActionIssues()

	cfg.sanitizeActionGroups()
	cfg.sanitizeEntities()

	if err := cfg.validateReservedActionArgumentNames(); err != nil {
		log.Fatalf("%v", err)
	}

	if err := cfg.validateChecklistChoiceValues(); err != nil {
		log.Fatalf("%v", err)
	}

	if err := cfg.validateEntityArgumentChoices(); err != nil {
		log.Fatalf("%v", err)
	}
}

func (cfg *Config) validateReservedActionArgumentNames() error {
	for _, action := range cfg.Actions {
		if err := action.validateReservedArgumentNames(); err != nil {
			return err
		}
	}

	return nil
}

func (action *Action) validateReservedArgumentNames() error {
	if action == nil {
		return nil
	}

	for _, arg := range action.Arguments {
		if strings.HasPrefix(arg.Name, ReservedArgumentNamePrefix) {
			return fmt.Errorf("action %q argument %q uses reserved prefix %q", action.Title, arg.Name, ReservedArgumentNamePrefix)
		}
	}

	return nil
}

func (cfg *Config) validateChecklistChoiceValues() error {
	for _, action := range cfg.Actions {
		if err := action.validateChecklistChoiceValues(); err != nil {
			return err
		}
	}

	return nil
}

func (action *Action) validateChecklistChoiceValues() error {
	if action == nil {
		return nil
	}

	for _, arg := range action.Arguments {
		if err := validateChecklistChoicesForArgument(action.Title, arg); err != nil {
			return err
		}
	}

	return nil
}

func validateChecklistChoicesForArgument(actionTitle string, arg ActionArgument) error {
	if arg.Type != "checklist" {
		return nil
	}

	for _, choice := range arg.Choices {
		if strings.TrimSpace(choice.Value) == "" {
			return fmt.Errorf(
				`action %q argument %q choice value must not be empty`,
				actionTitle,
				arg.Name,
			)
		}
	}

	return nil
}

func (cfg *Config) validateEntityArgumentChoices() error {
	for _, action := range cfg.Actions {
		if err := action.validateEntityArgumentChoices(); err != nil {
			return err
		}
	}

	return nil
}

func (action *Action) validateEntityArgumentChoices() error {
	if action == nil {
		return nil
	}

	for _, arg := range action.Arguments {
		if err := validateEntityArgumentChoicesForArgument(action.Title, arg); err != nil {
			return err
		}
	}

	return nil
}

func validateEntityArgumentChoicesForArgument(actionTitle string, arg ActionArgument) error {
	if arg.Entity == "" || len(arg.Choices) == 1 {
		return nil
	}

	return fmt.Errorf(
		`action %q argument %q with entity must define exactly one choice template`,
		actionTitle,
		arg.Name,
	)
}

func (cfg *Config) sanitizeDashboardsForInlineActions() {
	for _, dashboard := range cfg.Dashboards {
		cfg.sanitizeDashboardComponentForInlineActions(dashboard)
	}
}
func (cfg *Config) sanitizeDashboardComponentForInlineActions(component *DashboardComponent) {
	visited := make(map[*DashboardComponent]bool)
	cfg.sanitizeDashboardComponentForInlineActionsHelper(component, visited)
}

func (cfg *Config) sanitizeDashboardComponentForInlineActionsHelper(component *DashboardComponent, visited map[*DashboardComponent]bool) {
	if component == nil {
		return
	}

	if visited[component] {
		return
	}

	visited[component] = true

	cfg.sanitizeInlineAction(component)
	cfg.sanitizeChildDashboardComponents(component, visited)
}

func (cfg *Config) sanitizeInlineAction(component *DashboardComponent) {
	if component.InlineAction == nil {
		return
	}

	sanitizeInlineActionTitles(component)

	if component.Entity != "" && component.InlineAction.Entity == "" {
		component.InlineAction.Entity = component.Entity
	}

	component.InlineAction.sanitize(cfg)

	cfg.addInlineActionIfNotExists(component.InlineAction)
}

func (cfg *Config) addInlineActionIfNotExists(action *Action) {
	if cfg.inlineActionExists(action) {
		return
	}

	cfg.Actions = append(cfg.Actions, action)
}

func sanitizeInlineActionTitles(component *DashboardComponent) {
	if component.InlineAction.Title == "" {
		component.InlineAction.Title = component.Title
	}

	if component.Title == "" {
		component.Title = component.InlineAction.Title
	}
}

func (cfg *Config) inlineActionExists(action *Action) bool {
	if cfg.inlineActionPointerExists(action) {
		return true
	}

	if cfg.inlineActionIDExists(action) {
		return true
	}

	return false
}

func (cfg *Config) inlineActionPointerExists(action *Action) bool {
	return slices.Contains(cfg.Actions, action)
}

func (cfg *Config) inlineActionIDExists(action *Action) bool {
	if action.ID == "" {
		return false
	}

	for _, existingAction := range cfg.Actions {
		if existingAction.ID == action.ID {
			return true
		}
	}

	return false
}

func (cfg *Config) sanitizeChildDashboardComponents(component *DashboardComponent, visited map[*DashboardComponent]bool) {
	for _, child := range component.Contents {
		if child.Entity == "" {
			child.Entity = component.Entity
		}

		cfg.sanitizeDashboardComponentForInlineActionsHelper(child, visited)
	}
}

func (cfg *Config) sanitizeLogLevel() {
	if logLevel, err := log.ParseLevel(cfg.LogLevel); err == nil {
		log.Info("Setting log level to ", logLevel)
		log.SetLevel(logLevel)
	}
}

func (action *Action) sanitize(cfg *Config) {
	if action.Timeout < 3 {
		action.Timeout = 3
	}

	action.ID = getActionID(action)
	action.Icon = lookupHTMLIcon(action.Icon, cfg.DefaultIconForActions)
	migrateActionOnClick(action)
	action.sanitizeJustification()
	cfg.reportUnknownOnClick(action)
	action.OnClick = sanitizeOnClick(action.OnClick, cfg)
	action.PopupOnStart = action.OnClick

	sanitizeActionExecutionMode(action)

	if action.MaxConcurrent < 1 {
		action.MaxConcurrent = 1
	}

	action.Groups = dedupeStrings(action.Groups)

	for idx := range action.Arguments {
		action.Arguments[idx].sanitize(cfg, action)
	}
}

func sanitizeActionExecutionMode(action *Action) {
	prioritizeExecToolOverShellAndExec(action)
	if len(action.Exec) > 0 && action.Shell != "" {
		log.Warnf("Action %q has both shell and exec; using exec only", action.Title)
		action.Shell = ""
	}
	clearIncompleteExecTool(action)
}

func prioritizeExecToolOverShellAndExec(action *Action) {
	if !execToolIsFullyConfigured(action) {
		return
	}
	if action.Shell == "" && len(action.Exec) == 0 {
		return
	}
	log.Warnf("Action %q has both execTool and shell/exec; using execTool only", action.Title)
	action.Shell = ""
	action.Exec = nil
}

func execToolIsFullyConfigured(action *Action) bool {
	t := action.ExecTool
	if t == nil {
		return false
	}
	if t.Name == "" {
		return false
	}
	return t.Config != nil
}

func clearIncompleteExecTool(action *Action) {
	if action.ExecTool == nil || (action.ExecTool.Name != "" && action.ExecTool.Config != nil) {
		return
	}
	log.Warnf("Action %q has execTool with missing name or config; clearing execTool", action.Title)
	action.ExecTool = nil
}

// pendingActionIssue is an issue about an action held in
// Config.pendingActionIssues until Sanitize has given the action its final ID.
type pendingActionIssue struct {
	action *Action
	issue  configissues.Issue
}

// reportActionIssue records an issue about an action, to be reported by
// reportPendingActionIssues once every action has its final ID. An action
// without an id is given a stable ID only after all actions, inline dashboard
// actions included, have been sanitized, so an issue that took the ID earlier
// would name an ID that no action has, and be hidden from everyone.
func (cfg *Config) reportActionIssue(action *Action, issue configissues.Issue) {
	cfg.pendingActionIssues = append(cfg.pendingActionIssues, pendingActionIssue{action: action, issue: issue})
}

func (cfg *Config) reportPendingActionIssues() {
	for _, pending := range cfg.pendingActionIssues {
		pending.issue.ActionID = pending.action.ID
		configissues.ReportSticky(pending.issue)
	}

	cfg.pendingActionIssues = nil
}

func dedupeStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))

	for _, value := range values {
		out = appendUniqueString(out, seen, value)
	}

	return out
}

func appendUniqueString(out []string, seen map[string]struct{}, value string) []string {
	if value == "" {
		return out
	}

	if _, found := seen[value]; found {
		return out
	}

	seen[value] = struct{}{}

	return append(out, value)
}

const defaultActionGroupQueueSize = 5

func (cfg *Config) sanitizeActionGroups() {
	for _, group := range cfg.ActionGroups {
		if group == nil {
			continue
		}

		if group.QueueSize <= 0 {
			group.QueueSize = defaultActionGroupQueueSize
		}

		group.Icon = lookupHTMLIcon(group.Icon, cfg.DefaultIconForActions)
	}
}

func (cfg *Config) sanitizeEntities() {
	for _, entityFile := range cfg.Entities {
		if entityFile == nil {
			continue
		}

		entityFile.Icon = lookupHTMLIcon(entityFile.Icon, "")
		sanitizeEntityProperties(entityFile)
	}
}

func sanitizeEntityProperties(entityFile *EntityFile) {
	for idx := range entityFile.Properties {
		if entityFile.Properties[idx].Title == "" {
			entityFile.Properties[idx].Title = entityFile.Properties[idx].Name
		}
	}
}

func (cfg *Config) sanitizeAuthRequireGuestsToLogin() {
	if cfg.AuthRequireGuestsToLogin {
		log.Infof("AuthRequireGuestsToLogin is enabled. All defaultPermissions will be set to false")

		cfg.DefaultPermissions.View = false
		cfg.DefaultPermissions.Exec = false
		cfg.DefaultPermissions.Logs = false
		cfg.DefaultPermissions.Kill = false
	}
}

func (cfg *Config) sanitizeLogHistoryPageSize() {
	if cfg.LogHistoryPageSize < 10 {
		log.Warnf("LogsHistoryLimit is too low, setting it to 10")
		cfg.LogHistoryPageSize = 10
	} else if cfg.LogHistoryPageSize > 100 {
		log.Warnf("LogsHistoryLimit is high, you can do this, but expect browser lag.")
	}
}

func (cfg *Config) sanitizeLogHistoryLimit() {
	if cfg.LogHistoryLimit < MinimumLogHistoryLimit {
		log.Warnf("logHistoryLimit %d is too low, setting it to %d", cfg.LogHistoryLimit, MinimumLogHistoryLimit)
		cfg.LogHistoryLimit = MinimumLogHistoryLimit
	}
}

func (cfg *Config) sanitizeLogOutputMaxBytes() {
	if cfg.LogOutputMaxBytes <= 0 {
		log.Warnf("logOutputMaxBytes %d is not valid, setting it to %d", cfg.LogOutputMaxBytes, DefaultLogOutputMaxBytes)
		cfg.LogOutputMaxBytes = DefaultLogOutputMaxBytes
	}
}

func (cfg *Config) sanitizeLocalUsers() {
	for _, user := range cfg.AuthLocalUsers.Users {
		expandLocalUserEnvTemplates(user)
	}

	if err := validateUniqueLocalUserAPIKeys(cfg.AuthLocalUsers.Users); err != nil {
		log.Fatalf("%v", err)
	}
}

func expandLocalUserEnvTemplates(user *LocalUser) {
	if user == nil {
		return
	}

	user.Password = expandLocalUserCredential(user, "password", user.Password)
	user.ApiKey = expandLocalUserCredential(user, "apiKey", user.ApiKey)
}

// A credential whose template cannot be expanded is cleared, which disables it. Keeping the
// text of the template would make that text a working API key, and the text is the same for
// every install that copies the documented example.
func expandLocalUserCredential(user *LocalUser, field string, value string) string {
	if value == "" {
		return ""
	}

	expanded, err := expandEnvTemplate(value)
	if err != nil {
		reportLocalUserCredentialIssue(user, configissues.SeverityError,
			fmt.Sprintf("The %s of local user %q could not be expanded, so it is disabled: %v", field, user.Username, err))
		return ""
	}

	// An empty credential is refused, so this fails closed, but without a report
	// a variable that is set but empty would disable the credential silently.
	if expanded == "" {
		reportLocalUserCredentialIssue(user, configissues.SeverityWarning,
			fmt.Sprintf("The %s of local user %q expanded to an empty value, so it is disabled", field, user.Username))
	}

	return expanded
}

// The issue list logs the issue when it is published, like other sticky issues,
// so it is not logged here as well.
func reportLocalUserCredentialIssue(user *LocalUser, severity string, message string) {
	configissues.ReportSticky(configissues.Issue{
		Severity: severity,
		Code:     configissues.CodeEnvUnset,
		Message:  message,
		Source:   user.Username,
	})
}

// validateUniqueLocalUserAPIKeys returns an error when two local users share the same non-empty apiKey.
func validateUniqueLocalUserAPIKeys(users []*LocalUser) error {
	seen := make(map[string]string)

	for _, user := range users {
		if err := recordUniqueLocalUserAPIKey(seen, user); err != nil {
			return err
		}
	}

	return nil
}

func recordUniqueLocalUserAPIKey(seen map[string]string, user *LocalUser) error {
	if user == nil || user.ApiKey == "" {
		return nil
	}

	if prior, ok := seen[user.ApiKey]; ok {
		return fmt.Errorf("duplicate authLocalUsers apiKey for users %q and %q", prior, user.Username)
	}

	seen[user.ApiKey] = user.Username

	return nil
}

func (cfg *Config) sanitizeSecurityHeaders() {
	cfg.sanitizeSecurityHeadersCSP()
	cfg.sanitizeSecurityHeadersXFrameOptions()
}

func (cfg *Config) sanitizeSecurityHeadersCSP() {
	if !cfg.Security.HeaderContentSecurityPolicy || cfg.Security.ContentSecurityPolicy != "" {
		return
	}
	cfg.Security.ContentSecurityPolicy = ContentSecurityPolicyDefault
}

func (cfg *Config) sanitizeSecurityHeadersXFrameOptions() {
	if !cfg.Security.HeaderXFrameOptions || cfg.Security.XFrameOptions != "" {
		return
	}
	cfg.Security.XFrameOptions = "DENY"
}

// Parse errors can quote parts of the value, which may be a literal secret, so they are not
// passed on.
var errEnvTemplateUnparseable = errors.New("the value is not a valid template")

// expandEnvTemplate expands {{ .Env.VAR }} in config strings using the process environment.
func expandEnvTemplate(source string) (string, error) {
	t, err := template.New("envTemplate").Option("missingkey=error").Parse(source)
	if err != nil {
		return "", errEnvTemplateUnparseable
	}

	var b strings.Builder
	if err := t.Execute(&b, map[string]any{"Env": env.BuildEnvMap()}); err != nil {
		return "", err
	}

	return b.String(), nil
}

func getActionID(action *Action) string {
	if action.ID == "" || action.idGenerated {
		action.idGenerated = true
		return uuid.NewString()
	}

	if strings.Contains(action.ID, "{{") {
		log.Fatalf("Action IDs cannot contain variables")
	}

	return action.ID
}

// onClickModes are the onclick values that change how an action behaves.
var onClickModes = []string{
	"execution-dialog",
	"execution-dialog-output-html",
	"execution-dialog-stdout-only",
	"execution-button",
	"history",
}

// onClickDefaultAliases are accepted values that mean "use the default behaviour".
var onClickDefaultAliases = []string{
	"",
	"default",
	"nothing",
}

func isKnownOnClick(value string) bool {
	return slices.Contains(onClickModes, value) || slices.Contains(onClickDefaultAliases, value)
}

func sanitizeOnClick(raw string, cfg *Config) string {
	if slices.Contains(onClickModes, raw) {
		return raw
	}

	return cfg.DefaultOnClick
}

func (cfg *Config) reportUnknownOnClick(action *Action) {
	// On a second sanitize pass, an action's onclick may already hold the
	// (separately reported) defaultOnClick value.
	if isKnownOnClick(action.OnClick) || action.OnClick == cfg.DefaultOnClick {
		return
	}

	cfg.reportActionIssue(action, configissues.Issue{
		Severity:    configissues.SeverityWarning,
		Code:        configissues.CodeOnClickUnknown,
		Message:     fmt.Sprintf("Unknown onclick value %q, using defaultOnClick (%q) instead", action.OnClick, cfg.DefaultOnClick),
		ActionTitle: action.Title,
		Source:      action.OnClick,
		ConfigFile:  action.SourceFile,
	})
}

func (cfg *Config) reportUnknownDefaultOnClick() {
	if isKnownOnClick(cfg.DefaultOnClick) {
		return
	}

	configissues.ReportSticky(configissues.Issue{
		Severity: configissues.SeverityWarning,
		Code:     configissues.CodeOnClickUnknown,
		Message:  fmt.Sprintf("Unknown defaultOnClick value %q, actions will behave as if it were \"nothing\"", cfg.DefaultOnClick),
		Source:   cfg.DefaultOnClick,
	})
}

func migrateActionOnClick(action *Action) {
	if action.OnClick == "" && action.PopupOnStart != "" {
		action.OnClick = action.PopupOnStart
	}
}

func (action *Action) sanitizeJustification() {
	switch action.Justification {
	case "false":
		action.Justification = ""
	case "true":
		action.Justification = JustificationRequiredNoTemplate
	}
}

func shouldMigrateDefaultOnClickFromPopup(onClick, popupOnStart string) bool {
	if popupOnStart == "" {
		return false
	}
	if onClick == "" {
		return true
	}
	return onClick == "nothing" && popupOnStart != "nothing"
}

func (cfg *Config) migrateDefaultOnClickFromLegacyPopup() {
	if !shouldMigrateDefaultOnClickFromPopup(cfg.DefaultOnClick, cfg.DefaultPopupOnStart) {
		return
	}
	cfg.DefaultOnClick = cfg.DefaultPopupOnStart
}

func (cfg *Config) sanitizeOnClickDefaults() {
	cfg.migrateDefaultOnClickFromLegacyPopup()

	if cfg.DefaultOnClick == "" {
		cfg.DefaultOnClick = "nothing"
	}

	cfg.reportUnknownDefaultOnClick()
	cfg.DefaultPopupOnStart = cfg.DefaultOnClick
}

func (arg *ActionArgument) sanitize(cfg *Config, action *Action) {
	if arg.Title == "" {
		arg.Title = arg.Name
	}

	for idx, choice := range arg.Choices {
		if choice.Title == "" {
			arg.Choices[idx].Title = choice.Value
		}
	}

	arg.sanitizeNoType(cfg, action)
	// Checklist configuration problems are reported by configcheck.
}

func (arg *ActionArgument) sanitizeNoType(cfg *Config, action *Action) {
	if len(arg.Choices) == 0 && arg.Type == "" {
		cfg.reportActionIssue(action, configissues.Issue{
			Severity:     configissues.SeverityWarning,
			Code:         configissues.CodeArgTypeUnset,
			Message:      "Argument type isn't set, will default to 'ascii' but this may not be safe",
			ArgumentName: arg.Name,
			ActionTitle:  action.Title,
			ConfigFile:   action.SourceFile,
		})
		arg.Type = "ascii"
	}
}

// Logs, queued runs and triggers find their action again by its ID after a
// restart or a config reload, so an action without an id is given one made
// from what it runs and who may use it (see GeneratedActionID), which stays the
// same each time the config is loaded while those stay the same. An action
// without an id whose ID would be the same as another action's, generated or
// configured, keeps the random ID given by getActionID: its logs are not
// linked to any action after a restart or reload, rather than being linked to
// the wrong one, and the actions do not share a binding.
func (cfg *Config) assignStableActionIDs() {
	ids := make(map[*Action]string)
	counts := make(map[string]int)

	for _, action := range cfg.Actions {
		id := stableActionID(action)
		ids[action] = id
		counts[id]++
	}

	for action, id := range ids {
		if action.idGenerated && counts[id] == 1 {
			action.ID = id
		}
	}
}

func stableActionID(action *Action) string {
	if action.idGenerated {
		return GeneratedActionID(action)
	}

	return action.ID
}

// actionIdentity holds what an action runs and who may use it. Logs of an
// action without an id are only linked to an action with the same identity,
// so changing any of these after a restart or reload hides its old logs
// instead of letting the new definition's ACLs decide who sees them.
type actionIdentity struct {
	ExecTool            *ExecToolConfig `json:",omitempty"`
	Title               string
	Shell               string
	ShellAfterCompleted string
	Entity              string
	Exec                []string
	Acls                []string
	Arguments           [][2]string
}

// GeneratedActionID returns the ID given to an action that has no id in the
// config.
func GeneratedActionID(action *Action) string {
	data, err := json.Marshal(identityOfAction(action))
	if err != nil {
		return uuid.NewString()
	}

	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func identityOfAction(action *Action) actionIdentity {
	identity := actionIdentity{
		Title:               action.Title,
		Shell:               action.Shell,
		ShellAfterCompleted: action.ShellAfterCompleted,
		Entity:              action.Entity,
		Exec:                action.Exec,
		ExecTool:            action.ExecTool,
		Acls:                action.Acls,
	}

	for _, arg := range action.Arguments {
		identity.Arguments = append(identity.Arguments, [2]string{arg.Name, arg.Type})
	}

	return identity
}
