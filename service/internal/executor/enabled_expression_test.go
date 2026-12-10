package executor

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/OliveTin/OliveTin/internal/auth"
	authpublic "github.com/OliveTin/OliveTin/internal/auth/authpublic"
	config "github.com/OliveTin/OliveTin/internal/config"
	entities "github.com/OliveTin/OliveTin/internal/entities"
)

func runValveAction(t *testing.T, enabledExpression string, valveState string, user func(*config.Config) *authpublic.AuthenticatedUser) *InternalLogEntry {
	t.Helper()

	cfg := config.DefaultConfig()
	e := DefaultExecutor(cfg)
	action := &config.Action{
		Title:             "Open valve",
		Shell:             "echo OPENING",
		EnabledExpression: enabledExpression,
	}
	cfg.Actions = append(cfg.Actions, action)
	cfg.Sanitize()

	req := ExecutionRequest{
		AuthenticatedUser: user(cfg),
		Cfg:               cfg,
		Binding: &ActionBinding{
			ID:     "open-valve-garden",
			Action: action,
			Entity: &entities.Entity{Data: map[string]any{"state": valveState}, UniqueKey: "garden"},
		},
	}

	wg, _ := e.ExecRequest(&req)
	wg.Wait()

	return req.logEntry
}

func operatorUser(*config.Config) *authpublic.AuthenticatedUser {
	return &authpublic.AuthenticatedUser{Username: "alice"}
}

func cronUser(cfg *config.Config) *authpublic.AuthenticatedUser {
	return auth.UserFromSystem(cfg, "cron")
}

const openValveWhenClosed = `{{ eq .CurrentEntity.state "closed" }}`

func TestEnabledExpressionBlocksDisabledAction(t *testing.T) {
	entry := runValveAction(t, openValveWhenClosed, "open", operatorUser)

	assert.True(t, entry.Blocked)
	assert.Equal(t, enabledExpressionBlockedOutput, entry.Output)
	assert.NotContains(t, entry.Output, "OPENING")
}

func TestEnabledExpressionAllowsEnabledAction(t *testing.T) {
	entry := runValveAction(t, openValveWhenClosed, "closed", operatorUser)

	assert.False(t, entry.Blocked)
	assert.Equal(t, int32(0), entry.ExitCode)
	assert.Contains(t, entry.Output, "OPENING")
}

func TestEnabledExpressionBlocksSystemRuns(t *testing.T) {
	entry := runValveAction(t, openValveWhenClosed, "open", cronUser)

	assert.True(t, entry.Blocked)
	assert.Equal(t, enabledExpressionBlockedOutput, entry.Output)
}

func TestEnabledExpressionThatFailsToEvaluateBlocks(t *testing.T) {
	entry := runValveAction(t, `{{ eq .CurrentEntity.state `, "closed", operatorUser)

	assert.True(t, entry.Blocked)
	assert.Equal(t, enabledExpressionBlockedOutput, entry.Output)
}

func TestActionWithoutEnabledExpressionRuns(t *testing.T) {
	entry := runValveAction(t, "", "open", operatorUser)

	assert.False(t, entry.Blocked)
	assert.Contains(t, entry.Output, "OPENING")
}
