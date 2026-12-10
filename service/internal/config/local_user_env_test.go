package config

import (
	"strings"
	"testing"

	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OliveTin/OliveTin/internal/configissues"
)

func envUnsetIssueMessages() []string {
	var messages []string
	for _, issue := range configissues.CopySticky() {
		if issue.Code == configissues.CodeEnvUnset {
			messages = append(messages, issue.Message)
		}
	}
	return messages
}

func TestLocalUserCredentialFromSetEnvIsExpanded(t *testing.T) {
	t.Setenv("OLIVETIN_TEST_API_KEY", "key-from-environment")

	user := &LocalUser{Username: "set", ApiKey: "{{ .Env.OLIVETIN_TEST_API_KEY }}"}
	expandLocalUserEnvTemplates(user)

	assert.Equal(t, "key-from-environment", user.ApiKey)
}

func TestLocalUserCredentialFromUnsetEnvIsDisabled(t *testing.T) {
	configissues.BeginConfigLoad()
	t.Cleanup(configissues.BeginConfigLoad)

	user := &LocalUser{
		Username: "automation",
		ApiKey:   "{{ .Env.OLIVETIN_TEST_UNSET_API_KEY }}",
		Password: "{{ .Env.OLIVETIN_TEST_UNSET_PASSWORD }}",
	}
	expandLocalUserEnvTemplates(user)

	assert.Empty(t, user.ApiKey, "the text of an unexpanded template must not become the API key")
	assert.Empty(t, user.Password)

	messages := envUnsetIssueMessages()
	require.Len(t, messages, 2)
	assert.Contains(t, messages[0], `password of local user "automation"`)
	assert.Contains(t, messages[1], `apiKey of local user "automation"`)
	assert.Contains(t, messages[1], "OLIVETIN_TEST_UNSET_API_KEY")
}

func TestLocalUserLiteralCredentialIsUnchanged(t *testing.T) {
	user := &LocalUser{Username: "literal", ApiKey: "plain-key", Password: "$argon2id$v=19$m=65536,t=4,p=6$abc$def"}
	expandLocalUserEnvTemplates(user)

	assert.Equal(t, "plain-key", user.ApiKey)
	assert.Equal(t, "$argon2id$v=19$m=65536,t=4,p=6$abc$def", user.Password)
}

func TestLocalUserCredentialThatIsNotAValidTemplateIsDisabledWithoutQuotingIt(t *testing.T) {
	configissues.BeginConfigLoad()
	t.Cleanup(configissues.BeginConfigLoad)

	user := &LocalUser{Username: "broken", ApiKey: "s3cr3t{{ notafunction s3cr3t }}"}
	expandLocalUserEnvTemplates(user)

	assert.Empty(t, user.ApiKey)

	messages := envUnsetIssueMessages()
	require.Len(t, messages, 1)
	assert.NotContains(t, messages[0], "s3cr3t")
	assert.NotContains(t, messages[0], "notafunction")
}

func TestLocalUserCredentialFromUnsetEnvIsLoggedOnceWhenPublished(t *testing.T) {
	hook := logtest.NewGlobal()
	previousLevel := log.GetLevel()
	log.SetLevel(log.InfoLevel)
	configissues.BeginConfigLoad()
	t.Cleanup(func() {
		log.SetLevel(previousLevel)
		log.StandardLogger().ReplaceHooks(make(log.LevelHooks))
		configissues.BeginConfigLoad()
		configissues.ReplaceLoadIssues(nil)
	})

	user := &LocalUser{Username: "logged-once", ApiKey: "{{ .Env.OLIVETIN_TEST_UNSET_LOGGED_ONCE }}"}
	expandLocalUserEnvTemplates(user)
	configissues.ReplaceLoadIssues(configissues.CopySticky())

	assert.Equal(t, 1, countLogEntriesContaining(hook, `local user "logged-once"`), "the issue is logged once, by the issue list")
	assert.Equal(t, 1, countListedEnvUnsetIssues("logged-once"), "Diagnostics lists the issue once")
}

func countLogEntriesContaining(hook *logtest.Hook, text string) int {
	count := 0
	for _, entry := range hook.AllEntries() {
		if strings.Contains(entry.Message, text) {
			count++
		}
	}
	return count
}

func countListedEnvUnsetIssues(source string) int {
	count := 0
	for _, issue := range configissues.List() {
		if issue.Code == configissues.CodeEnvUnset && issue.Source == source {
			count++
		}
	}
	return count
}
