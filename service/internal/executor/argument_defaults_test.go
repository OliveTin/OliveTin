package executor

import (
	"testing"

	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/configissues"
	"github.com/OliveTin/OliveTin/internal/entities"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateArgumentDefaultSkipsTemplates(t *testing.T) {
	action := &config.Action{Title: "Deploy", ID: "deploy"}
	arg := &config.ActionArgument{
		Name:    "host",
		Type:    "ascii_identifier",
		Default: `{{ host.name }}`,
	}

	assert.Nil(t, validateArgumentDefault(action, arg))
}

func TestValidateArgumentDefaultLiteralInvalid(t *testing.T) {
	action := &config.Action{Title: "Deploy", ID: "deploy"}
	arg := &config.ActionArgument{
		Name:    "host",
		Type:    "ascii_identifier",
		Default: "not a valid id!!",
	}

	issue := validateArgumentDefault(action, arg)
	require.NotNil(t, issue)
	assert.Equal(t, configissues.CodeArgDefaultInvalid, issue.Code)
}

func TestValidateArgumentDefaultLiteralValid(t *testing.T) {
	action := &config.Action{Title: "Deploy", ID: "deploy"}
	arg := &config.ActionArgument{
		Name:    "host",
		Type:    "ascii_identifier",
		Default: "example.com",
	}

	assert.Nil(t, validateArgumentDefault(action, arg))
}

func entityDefaultConfig(entityName string) *config.Config {
	cfg := config.DefaultConfig()
	cfg.Entities = []*config.EntityFile{{File: entityName + ".yaml", Name: entityName}}
	cfg.Actions = []*config.Action{
		{
			Title: "Run on server",
			ID:    "run-on-server-" + entityName,
			Shell: "echo {{ .Arguments.target }}",
			Arguments: []config.ActionArgument{
				{
					Name:    "target",
					Entity:  entityName,
					Default: "All",
					Choices: []config.ActionArgumentChoice{
						{Title: "{{ .CurrentEntity.name }}", Value: "{{ .CurrentEntity.name }}"},
					},
				},
			},
		},
	}

	return cfg
}

func TestValidateArgumentDefaultsWaitsForConfiguredEntitiesToLoad(t *testing.T) {
	entityName := "defaults_startup_servers"
	entities.ClearEntitiesOfType(entityName)
	t.Cleanup(func() { entities.ClearEntitiesOfType(entityName) })

	cfg := entityDefaultConfig(entityName)

	assert.Empty(t, validateArgumentDefaults(cfg), "the default cannot be checked before the entity file has been loaded")
}

func TestValidateArgumentDefaultsAcceptsEntityValueAfterLoad(t *testing.T) {
	entityName := "defaults_loaded_servers"
	entities.ClearEntitiesOfType(entityName)
	t.Cleanup(func() { entities.ClearEntitiesOfType(entityName) })

	entities.AddEntity(entityName, "0", map[string]any{"name": "All"})
	entities.AddEntity(entityName, "1", map[string]any{"name": "alpha"})
	entities.MarkEntityLoadAttempted(entityName)

	cfg := entityDefaultConfig(entityName)

	assert.Empty(t, validateArgumentDefaults(cfg))
}

func TestValidateArgumentDefaultsReportsMissingEntityValueAfterLoad(t *testing.T) {
	entityName := "defaults_missing_servers"
	entities.ClearEntitiesOfType(entityName)
	t.Cleanup(func() { entities.ClearEntitiesOfType(entityName) })

	entities.AddEntity(entityName, "0", map[string]any{"name": "alpha"})
	entities.MarkEntityLoadAttempted(entityName)

	cfg := entityDefaultConfig(entityName)

	issues := validateArgumentDefaults(cfg)
	require.Len(t, issues, 1)
	assert.Equal(t, configissues.CodeArgDefaultInvalid, issues[0].Code)
	assert.Equal(t, "All", issues[0].Source)
}

func TestValidateArgumentDefaultsChecksUnconfiguredEntityTypesImmediately(t *testing.T) {
	entityName := "defaults_unconfigured_servers"
	entities.ClearEntitiesOfType(entityName)
	t.Cleanup(func() { entities.ClearEntitiesOfType(entityName) })

	cfg := entityDefaultConfig(entityName)
	cfg.Entities = nil

	issues := validateArgumentDefaults(cfg)
	require.Len(t, issues, 1)
	assert.Equal(t, configissues.CodeArgDefaultInvalid, issues[0].Code)
}

func TestValidateArgumentDefaultsChecksPlainArgumentsWhenAnEntityHasNoName(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Entities = []*config.EntityFile{{File: "unnamed.yaml"}}
	cfg.Actions = []*config.Action{
		{
			Title: "Ping",
			ID:    "ping-unnamed-entity",
			Shell: "ping {{ .Arguments.host }}",
			Arguments: []config.ActionArgument{
				{Name: "host", Type: "ascii_identifier", Default: "not a valid id!!"},
			},
		},
	}

	issues := validateArgumentDefaults(cfg)
	require.Len(t, issues, 1, "an entity declared without a name must not stop plain argument defaults from being checked")
	assert.Equal(t, configissues.CodeArgDefaultInvalid, issues[0].Code)
}
