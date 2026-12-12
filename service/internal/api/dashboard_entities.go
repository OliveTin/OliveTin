package api

import (
	"sort"

	apiv1 "github.com/OliveTin/OliveTin/gen/olivetin/api/v1"
	acl "github.com/OliveTin/OliveTin/internal/acl"
	config "github.com/OliveTin/OliveTin/internal/config"
	entities "github.com/OliveTin/OliveTin/internal/entities"
	"github.com/OliveTin/OliveTin/internal/executor"
	"github.com/OliveTin/OliveTin/internal/tpl"
	log "github.com/sirupsen/logrus"
)

func buildEntityFieldsets(entityTitle string, tpl *config.DashboardComponent, rr *DashboardRenderRequest) []*apiv1.DashboardComponent {
	if !acl.IsAllowedViewEntityType(rr.cfg, rr.AuthenticatedUser, entityFileForType(rr.cfg, entityTitle)) {
		return nil
	}

	ret := make([]*apiv1.DashboardComponent, 0)

	orderedEntities := entities.GetEntityInstancesOrdered(entityTitle)
	for _, ent := range orderedEntities {
		fs := buildEntityFieldset(tpl, ent, rr)

		if len(fs.Contents) > 0 {
			ret = append(ret, fs)
		}
	}

	return ret
}

func buildEntityFieldset(component *config.DashboardComponent, ent *entities.Entity, rr *DashboardRenderRequest) *apiv1.DashboardComponent {
	return &apiv1.DashboardComponent{
		Title:      tpl.ParseTemplateOfActionBeforeExec(component.Title, ent),
		Type:       "fieldset",
		Contents:   removeFieldsetIfHasNoLinks(buildEntityFieldsetContents(component.Contents, ent, component.Entity, rr)),
		CssClass:   tpl.ParseTemplateOfActionBeforeExec(component.CssClass, ent),
		Action:     rr.findActionForEntity(component.Title, ent),
		EntityType: component.Entity,
		EntityKey:  ent.UniqueKey,
	}
}

func removeFieldsetIfHasNoLinks(contents []*apiv1.DashboardComponent) []*apiv1.DashboardComponent {
	return contents
	/*
		for _, subitem := range contents {
			if subitem.Type == "link" {
				return contents
			}
		}

		log.Infof("removeFieldsetIfHasNoLinks: %+v", contents)

		return nil
	*/
}

func buildEntityFieldsetContents(contents []*config.DashboardComponent, ent *entities.Entity, entityType string, rr *DashboardRenderRequest) []*apiv1.DashboardComponent {
	ret := make([]*apiv1.DashboardComponent, 0)

	for _, subitem := range contents {
		c := cloneItem(subitem, ent, entityType, rr)

		log.Tracef("cloneItem: %+v", c)

		if c != nil {
			ret = append(ret, c)
		}
	}

	return ret
}

func cloneItem(subitem *config.DashboardComponent, ent *entities.Entity, entityType string, rr *DashboardRenderRequest) *apiv1.DashboardComponent {
	clone := &apiv1.DashboardComponent{}
	clone.CssClass = tpl.ParseTemplateOfActionBeforeExec(subitem.CssClass, ent)

	if isLinkType(subitem.Type) {
		return cloneLinkItem(subitem, ent, clone, rr)
	}

	return cloneNonLinkItem(subitem, ent, entityType, clone, rr)
}

func isLinkType(itemType string) bool {
	return itemType == "" || itemType == "link"
}

func cloneLinkItem(subitem *config.DashboardComponent, ent *entities.Entity, clone *apiv1.DashboardComponent, rr *DashboardRenderRequest) *apiv1.DashboardComponent {
	// Prefer an entity-specific action when available, but fall back to a
	// non-entity-scoped action with the same title. This allows inline actions
	// defined inside entity dashboards to work without requiring an explicit
	// entity binding.
	action := rr.findActionForEntity(subitem.Title, ent)
	if action == nil {
		action = rr.findAction(subitem.Title)
	}
	if action == nil {
		return nil
	}
	clone.Type = "link"
	clone.Title = tpl.ParseTemplateOfActionBeforeExec(subitem.Title, ent)
	clone.Action = action
	return clone
}

func cloneNonLinkItem(subitem *config.DashboardComponent, ent *entities.Entity, entityType string, clone *apiv1.DashboardComponent, rr *DashboardRenderRequest) *apiv1.DashboardComponent {
	clone.Title = parseComponentTitle(subitem.Type, subitem.Title, ent, rr.cfg)
	clone.Type = subitem.Type

	if isDirectoryWithEntity(clone.Type, ent, entityType) {
		clone.EntityType = entityType
		clone.EntityKey = ent.UniqueKey
	}

	if len(subitem.Contents) > 0 {
		clone.Contents = buildEntityFieldsetContents(subitem.Contents, ent, entityType, rr)
	}

	return clone
}

func isDirectoryWithEntity(itemType string, ent *entities.Entity, entityType string) bool {
	return itemType == "directory" && ent != nil && entityType != ""
}

// An action that is bound to an entity can be listed on a dashboard outside of
// an entity fieldset. There is no entity to pick from the dashboard in that
// case, so a button is shown for every entity instance, the same as on the
// default "Actions" dashboard, rather than the action silently disappearing.
func isEntityActionReferencedWithoutEntity(subitem *config.DashboardComponent, rr *DashboardRenderRequest, entity *entities.Entity) bool {
	if entity != nil || !isLinkType(subitem.Type) || len(subitem.Contents) > 0 {
		return false
	}

	return rr.findAction(subitem.Title) == nil
}

func buildLinksForEachEntityBinding(subitem *config.DashboardComponent, rr *DashboardRenderRequest) []*apiv1.DashboardComponent {
	rr.ex.MapActionBindingsLock.RLock()
	defer rr.ex.MapActionBindingsLock.RUnlock()

	links := make([]*apiv1.DashboardComponent, 0)

	for _, binding := range rr.ex.MapActionBindings {
		if !isViewableEntityBindingForTitle(binding, subitem.Title, rr) {
			continue
		}

		if link := defaultDashboardComponentFromBinding(binding, rr); link != nil {
			link.CssClass = tpl.ParseTemplateOfActionBeforeExec(subitem.CssClass, binding.Entity)
			links = append(links, link)
		}
	}

	sort.SliceStable(links, func(i, j int) bool {
		return entityKeyLess(links[i].EntityKey, links[j].EntityKey)
	})

	return links
}

func isViewableEntityBindingForTitle(binding *executor.ActionBinding, title string, rr *DashboardRenderRequest) bool {
	if binding == nil || binding.Entity == nil || binding.Action == nil || binding.Action.Title != title {
		return false
	}

	return rr.canViewBindingForDashboard(binding)
}

// parseComponentTitle renders a dashboard component title against an entity.
// Display titles are shown as HTML in the web UI, so entity values in them
// are HTML-escaped (unless insecureAllowHtml); other titles are plain text.
func parseComponentTitle(componentType string, title string, ent *entities.Entity, cfg *config.Config) string {
	if componentType == "display" {
		return tpl.ParseTemplateForHTML(title, ent, cfg.InsecureAllowHtml)
	}

	return tpl.ParseTemplateOfActionBeforeExec(title, ent)
}
