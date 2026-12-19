package executor

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/configcheck"
	"github.com/OliveTin/OliveTin/internal/configissues"
	"github.com/OliveTin/OliveTin/internal/entities"
)

func (e *Executor) FindBindingByID(id string) *ActionBinding {
	e.MapActionBindingsLock.RLock()
	pair, found := e.MapActionBindings[id]
	e.MapActionBindingsLock.RUnlock()

	if !found {
		return nil
	}

	return pair
}

// Triggers such as cron keep the action they were set up with, and a config
// reload replaces every action. Looking the binding up by its ID, rather than
// by the action pointer, finds the action as it is configured now, and nothing
// once the action has been removed.
func (e *Executor) FindBindingWithNoEntity(action *config.Action) *ActionBinding {
	if action == nil {
		return nil
	}

	binding := e.FindBindingByID(generateActionBindingId(action, ""))
	if binding == nil || binding.Entity != nil {
		return nil
	}

	return binding
}

type RebuildActionMapRequest struct {
	Cfg              *config.Config
	dashboardTargets *dashboardTargetIndex
}

func validateArgumentDefaults(cfg *config.Config) []configissues.Issue {
	if cfg == nil {
		return nil
	}
	out := make([]configissues.Issue, 0)
	for _, action := range cfg.Actions {
		out = append(out, validateActionArgumentDefaults(cfg, action)...)
	}
	return out
}

func validateActionArgumentDefaults(cfg *config.Config, action *config.Action) []configissues.Issue {
	if action == nil {
		return nil
	}
	out := make([]configissues.Issue, 0)
	for i := range action.Arguments {
		if configcheck.EntityLoadPending(cfg, action.Arguments[i].Entity) {
			continue
		}
		if issue := validateArgumentDefault(action, &action.Arguments[i]); issue != nil {
			out = append(out, *issue)
		}
	}
	return out
}

func validateArgumentDefault(action *config.Action, arg *config.ActionArgument) *configissues.Issue {
	if arg.Default == "" {
		return nil
	}
	if strings.Contains(arg.Default, "{{") {
		return nil
	}
	if err := ValidateArgument(arg, arg.Default, action); err != nil {
		return &configissues.Issue{
			Severity:     configissues.SeverityWarning,
			Code:         configissues.CodeArgDefaultInvalid,
			Message:      fmt.Sprintf("Argument default value failed validation: %v", err),
			ActionID:     action.ID,
			ActionTitle:  action.Title,
			ArgumentName: arg.Name,
			Source:       arg.Default,
			ConfigFile:   action.SourceFile,
		}
	}
	return nil
}

func (e *Executor) RebuildActionMap() {
	defaultIssues := validateArgumentDefaults(e.Cfg)

	e.MapActionBindingsLock.Lock()

	clear(e.MapActionBindings)

	req := &RebuildActionMapRequest{
		Cfg:              e.Cfg,
		dashboardTargets: buildDashboardTargetIndex(e.Cfg),
	}

	duplicateIDs := e.Cfg.DuplicateActionIDSet()

	for configOrder, action := range e.Cfg.Actions {
		registerActionUnlessDuplicate(e, configOrder, action, req, duplicateIDs)
	}

	e.MapActionBindingsLock.Unlock()

	// A reload can move a queued action into groups that have room, or remove
	// it. The queue is otherwise only checked when a run is queued or
	// finishes, so check it now against the new bindings.
	e.drainGroupQueue()

	configcheck.Rebuild(e.Cfg, defaultIssues...)

	for _, l := range e.copyListeners() {
		l.OnActionMapRebuilt()
	}
}

// Actions that share an id are not bound, nor are their entity bindings, so
// every way of starting an action (the API, webhooks, cron and the other
// triggers, dashboards and queued runs) finds none of them. Binding one of
// them would let it silently take the place of the others. configcheck reports
// the shared id.
func registerActionUnlessDuplicate(e *Executor, configOrder int, action *config.Action, req *RebuildActionMapRequest, duplicateIDs map[string]bool) {
	if action == nil || duplicateIDs[action.ID] {
		return
	}

	if action.Entity != "" {
		registerActionsFromEntities(e, configOrder, action.Entity, action, req)
	} else {
		registerAction(e, configOrder, action, req)
	}
}

func registerAction(e *Executor, configOrder int, action *config.Action, req *RebuildActionMapRequest) {
	bindingId := generateActionBindingId(action, "")

	e.MapActionBindings[bindingId] = &ActionBinding{
		ID:           bindingId,
		Action:       action,
		Entity:       nil,
		ConfigOrder:  configOrder,
		OnDashboards: resolveOnDashboards(req.dashboardTargets, action.Title, ""),
	}
}

func registerActionsFromEntities(e *Executor, configOrder int, entityTitle string, tpl *config.Action, req *RebuildActionMapRequest) {
	for _, ent := range entities.GetEntityInstancesOrdered(entityTitle) {
		registerActionFromEntity(e, configOrder, tpl, ent, req)
	}
}

func registerActionFromEntity(e *Executor, configOrder int, tpl *config.Action, ent *entities.Entity, req *RebuildActionMapRequest) {
	virtualActionId := generateActionBindingId(tpl, ent.UniqueKey)

	e.MapActionBindings[virtualActionId] = &ActionBinding{
		ID:           virtualActionId,
		Action:       tpl,
		Entity:       ent,
		ConfigOrder:  configOrder,
		OnDashboards: resolveOnDashboards(req.dashboardTargets, tpl.Title, ent.UniqueKey),
	}
}

// A binding ID must name one action (and entity) and stay the same across
// restarts and reloads, because saved logs, queued runs and triggers are
// linked back to their action by it. Entity bindings use the action's ID, not
// its title, so another action with the same title never takes them over.
func generateActionBindingId(action *config.Action, entityPrefix string) string {
	if entityPrefix == "" {
		return actionIdentity(action)
	}

	h := sha256.New()
	h.Write([]byte(actionIdentity(action) + "." + entityPrefix))

	return fmt.Sprintf("%x", h.Sum(nil))
}

// Sanitize gives every action an ID; an action that has not been through it
// (in tests) is given the ID Sanitize would give it.
func actionIdentity(action *config.Action) string {
	if action.ID != "" {
		return action.ID
	}

	return config.GeneratedActionID(action)
}
