package executor

import (
	"strconv"
	"strings"

	log "github.com/sirupsen/logrus"

	config "github.com/OliveTin/OliveTin/internal/config"
	entities "github.com/OliveTin/OliveTin/internal/entities"
	"github.com/OliveTin/OliveTin/internal/tpl"
)

const enabledExpressionBlockedOutput = "Action is disabled by its enabledExpression. Blocked from executing."

// IsActionEnabled evaluates an action's enabledExpression against an entity. An expression
// that is empty or fails to evaluate counts as disabled, so a broken interlock fails closed.
func IsActionEnabled(action *config.Action, entity *entities.Entity) bool {
	if action.EnabledExpression == "" {
		return true
	}

	result := strings.TrimSpace(tpl.ParseTemplateOfActionBeforeExec(action.EnabledExpression, entity))

	if result == "" || isEnabledExpressionTemplateError(result, action) {
		return false
	}

	return enabledExpressionResultIsTrue(result)
}

func isEnabledExpressionTemplateError(result string, action *config.Action) bool {
	if !strings.HasPrefix(result, "tpl ") || !strings.Contains(result, "error") {
		return false
	}

	log.WithFields(log.Fields{
		"actionTitle":       action.Title,
		"enabledExpression": action.EnabledExpression,
		"result":            result,
	}).Warn("enabledExpression template evaluation failed, treating as disabled")
	return true
}

func enabledExpressionResultIsTrue(result string) bool {
	if strings.EqualFold(result, "true") {
		return true
	}

	if num, err := strconv.Atoi(result); err == nil {
		return num != 0
	}

	return false
}

// The enabledExpression is an interlock, so it is enforced for every run, including system
// runs such as cron, startup, webhooks and triggers, and not only for the dashboard buttons.
func stepEnabledExpressionCheck(req *ExecutionRequest) bool {
	if IsActionEnabled(req.Binding.Action, req.Binding.Entity) {
		return true
	}

	req.mutateLogEntry(func(entry *InternalLogEntry) {
		entry.Output = enabledExpressionBlockedOutput
		entry.Blocked = true
	})

	log.WithFields(log.Fields{
		"actionTitle":       req.logEntry.ActionTitle,
		"enabledExpression": req.Binding.Action.EnabledExpression,
	}).Warnf("enabledExpression is false. Blocked from executing.")

	return false
}
