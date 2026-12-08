package api

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiv1 "github.com/OliveTin/OliveTin/gen/olivetin/api/v1"
	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/entities"
)

func setupWaterValveEntities(t *testing.T, keys ...string) {
	t.Helper()

	entities.ClearEntitiesOfType("water_valve")
	t.Cleanup(func() { entities.ClearEntitiesOfType("water_valve") })

	for _, key := range keys {
		entities.AddEntity("water_valve", key, map[string]any{
			"title": "Valve " + key,
			"state": "closed",
		})
	}
}

func waterValveConfig(dashboardContents []*config.DashboardComponent) *config.Config {
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{
		{Title: "Open valve", Shell: "echo open", Entity: "water_valve", EnabledExpression: `{{ eq .CurrentEntity.state "closed" }}`},
		{Title: "Close valve", Shell: "echo close", Entity: "water_valve", EnabledExpression: `{{ eq .CurrentEntity.state "open" }}`},
	}
	cfg.Dashboards = []*config.DashboardComponent{
		{Title: "config", Contents: dashboardContents},
	}
	cfg.Sanitize()

	return cfg
}

func getConfigDashboardForTest(t *testing.T, cfg *config.Config) *apiv1.Dashboard {
	t.Helper()

	ts, client := getNewTestServerAndClient(cfg)
	t.Cleanup(ts.Close)

	resp, err := client.GetDashboard(context.Background(), connect.NewRequest(&apiv1.GetDashboardRequest{Title: "config"}))
	require.NoError(t, err)

	return resp.Msg.Dashboard
}

func collectLinks(components []*apiv1.DashboardComponent) []*apiv1.DashboardComponent {
	links := make([]*apiv1.DashboardComponent, 0)

	for _, component := range components {
		if component.Type == "link" {
			links = append(links, component)
		}

		links = append(links, collectLinks(component.Contents)...)
	}

	return links
}

func TestEntityActionsInNonEntityFieldsetAreRenderedForEachEntity(t *testing.T) {
	setupWaterValveEntities(t, "garden")

	cfg := waterValveConfig([]*config.DashboardComponent{
		{
			Title: "Water",
			Type:  "fieldset",
			Contents: []*config.DashboardComponent{
				{Title: "Open valve"},
				{Title: "Close valve"},
			},
		},
	})

	dashboard := getConfigDashboardForTest(t, cfg)
	require.NotNil(t, dashboard)

	links := collectLinks(dashboard.Contents)
	require.Len(t, links, 2)
	assert.Equal(t, "Open valve", links[0].Action.Title)
	assert.True(t, links[0].Action.CanExec)
	assert.Equal(t, "garden", links[0].EntityKey)
	assert.Equal(t, "Close valve", links[1].Action.Title)
	assert.False(t, links[1].Action.CanExec)
}

func TestEntityActionsAsLooseDashboardItemsAreRenderedForEachEntity(t *testing.T) {
	setupWaterValveEntities(t, "1", "2")

	cfg := waterValveConfig([]*config.DashboardComponent{
		{Title: "Open valve"},
	})

	dashboard := getConfigDashboardForTest(t, cfg)
	require.NotNil(t, dashboard)

	links := collectLinks(dashboard.Contents)
	require.Len(t, links, 2)
	assert.Equal(t, "1", links[0].EntityKey)
	assert.Equal(t, "2", links[1].EntityKey)
}

func TestEntityActionsOutsideEntityFieldsetEvaluateCssClassPerEntity(t *testing.T) {
	setupWaterValveEntities(t, "garden")

	cfg := waterValveConfig([]*config.DashboardComponent{
		{Title: "Open valve", CssClass: "valve-{{ water_valve.state }}"},
	})

	dashboard := getConfigDashboardForTest(t, cfg)
	require.NotNil(t, dashboard)

	links := collectLinks(dashboard.Contents)
	require.Len(t, links, 1)
	assert.Equal(t, "valve-closed", links[0].CssClass)
}

func TestEntityActionsOutsideEntityFieldsetHaveUniqueBindingIds(t *testing.T) {
	setupWaterValveEntities(t, "1", "2")

	cfg := waterValveConfig([]*config.DashboardComponent{
		{Title: "Open valve"},
	})

	dashboard := getConfigDashboardForTest(t, cfg)
	require.NotNil(t, dashboard)

	links := collectLinks(dashboard.Contents)
	require.Len(t, links, 2)
	assert.NotEmpty(t, links[0].Action.BindingId)
	assert.NotEqual(t, links[0].Action.BindingId, links[1].Action.BindingId)
}
