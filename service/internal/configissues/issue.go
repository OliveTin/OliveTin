package configissues

const (
	SeverityWarning = "warning"
	SeverityError   = "error"

	CodeActionGroupUnknown       = "action_group_unknown"
	CodeActionGroupUnenforced    = "action_group_unenforced"
	CodeActionIDDuplicate        = "action_id_duplicate"
	CodeActionBindingIDCollision = "action_binding_id_collision"
	CodeArgTypeUnset             = "arg_type_unset"
	CodeArgNameReservedEnv       = "arg_name_reserved_env"
	CodeChecklistNoChoices       = "checklist_no_choices"
	CodeEntityArgumentChoices    = "entity_argument_choices"
	CodeEnvUnset                 = "env_unset"
	CodeSecretTemplateText       = "secret_template_text"
	CodeIncludeMissing           = "include_missing"
	CodeIncludeParse             = "include_parse"
	CodeConfigDecode             = "config_decode"
	CodeTemplateParse            = "template_parse"
	CodeArgDefaultInvalid        = "arg_default_invalid"
	CodeEntityFile               = "entity_file"
	CodeEntityEmpty              = "entity_empty"
	CodeEntityTypeUnconfigured   = "entity_type_unconfigured"
	CodeCronInvalid              = "cron_invalid"
	CodeCronEntityBinding        = "cron_entity_binding"
	CodeWatcherPath              = "watcher_path"
	CodeAclUnknown               = "acl_unknown"
	CodeDeprecatedAPICall        = "deprecated_api_call"
	CodeOnClickUnknown           = "onclick_unknown"
	CodeDashboardTypeUnknown     = "dashboard_type_unknown"
	CodeWebhookAuthTypeUnset     = "webhook_auth_type_unset"
	CodeWebhookTemplateUnknown   = "webhook_template_unknown"
	CodeWebhookUnsignedArg       = "webhook_unsigned_argument"
)

// Issue is a configuration warning or error surfaced on Diagnostics.
type Issue struct {
	Severity     string
	Code         string
	Message      string
	ActionID     string
	ActionTitle  string
	ArgumentName string
	Source       string
	ConfigFile   string
}
