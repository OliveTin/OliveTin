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
	"github.com/OliveTin/OliveTin/internal/executor"
)

func htmlDisplayTestConfig(dashboardTitle string) *config.Config {
	entities.AddEntity("html_display", "0", map[string]any{
		"content": "<div class=\"content\">test</div>",
	})

	cfg := config.DefaultConfig()
	cfg.Dashboards = []*config.DashboardComponent{
		{
			Title: dashboardTitle,
			Contents: []*config.DashboardComponent{
				{
					Title:  "Compare result",
					Type:   "fieldset",
					Entity: "html_display",
					Contents: []*config.DashboardComponent{
						{
							Type:     "display",
							CssClass: "full_screen",
							Title:    "<p>{{ html_display.content }}</p>",
						},
					},
				},
			},
		},
	}

	return cfg
}

func buildHtmlDisplayFieldsetTitle(t *testing.T, allowHtml bool) *apiv1.DashboardComponent {
	t.Helper()

	entities.ClearEntitiesOfType("html_display")
	t.Cleanup(func() { entities.ClearEntitiesOfType("html_display") })

	cfg := htmlDisplayTestConfig("Stream status")
	cfg.InsecureAllowHtml = allowHtml

	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()

	rr := &DashboardRenderRequest{
		cfg: cfg,
		ex:  ex,
	}

	fieldsets := buildEntityFieldsets("html_display", cfg.Dashboards[0].Contents[0], rr)
	require.Len(t, fieldsets, 1)

	display := findComponentByType(fieldsets[0].Contents, "display")
	require.NotNil(t, display)
	assert.Equal(t, "full_screen", display.CssClass)

	return display
}

func TestBuildEntityFieldsetDisplayEscapesEntityHtmlByDefault(t *testing.T) {
	display := buildHtmlDisplayFieldsetTitle(t, false)

	assert.Equal(t, "<p>&lt;div class=&#34;content&#34;&gt;test&lt;/div&gt;</p>", display.Title)
}

func TestBuildEntityFieldsetDisplayRendersEntityHtmlWithInsecureAllowHtml(t *testing.T) {
	display := buildHtmlDisplayFieldsetTitle(t, true)

	assert.Equal(t, "<p><div class=\"content\">test</div></p>", display.Title)
}

func TestBuildEntityFieldsetDirectoryTitleIsNotEscaped(t *testing.T) {
	entities.ClearEntitiesOfType("dir_entity")
	defer entities.ClearEntitiesOfType("dir_entity")

	entities.AddEntity("dir_entity", "0", map[string]any{"name": "Tom & Jerry"})

	cfg := config.DefaultConfig()
	fieldset := &config.DashboardComponent{
		Title:  "Dirs",
		Type:   "fieldset",
		Entity: "dir_entity",
		Contents: []*config.DashboardComponent{
			{Type: "directory", Title: "{{ .CurrentEntity.name }}"},
		},
	}

	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()

	fieldsets := buildEntityFieldsets("dir_entity", fieldset, &DashboardRenderRequest{cfg: cfg, ex: ex})
	require.Len(t, fieldsets, 1)

	directory := findComponentByType(fieldsets[0].Contents, "directory")
	require.NotNil(t, directory)
	assert.Equal(t, "Tom & Jerry", directory.Title)
}

func findComponentByType(components []*apiv1.DashboardComponent, componentType string) *apiv1.DashboardComponent {
	for _, component := range components {
		if component.Type == componentType {
			return component
		}

		if found := findNestedComponent(component, componentType); found != nil {
			return found
		}
	}

	return nil
}

func findNestedComponent(component *apiv1.DashboardComponent, componentType string) *apiv1.DashboardComponent {
	if len(component.Contents) == 0 {
		return nil
	}

	return findComponentByType(component.Contents, componentType)
}

func getHtmlDisplayTitleFromServer(t *testing.T, allowHtml bool) string {
	t.Helper()

	entities.ClearEntitiesOfType("html_display")
	t.Cleanup(func() { entities.ClearEntitiesOfType("html_display") })

	cfg := htmlDisplayTestConfig("Html Dashboard")
	cfg.InsecureAllowHtml = allowHtml

	ts, client := getNewTestServerAndClient(cfg)
	defer ts.Close()

	resp, err := client.GetDashboard(context.Background(), connect.NewRequest(&apiv1.GetDashboardRequest{
		Title: "Html Dashboard",
	}))
	require.NoError(t, err)

	display := findComponentByType(resp.Msg.Dashboard.Contents, "display")
	require.NotNil(t, display)
	assert.Equal(t, "full_screen", display.CssClass)

	return display.Title
}

func TestGetDashboardEntityDisplayEscapesEntityHtml(t *testing.T) {
	title := getHtmlDisplayTitleFromServer(t, false)

	assert.Equal(t, "<p>&lt;div class=&#34;content&#34;&gt;test&lt;/div&gt;</p>", title)
}

func TestGetDashboardEntityDisplayHtmlTitleWithInsecureAllowHtml(t *testing.T) {
	title := getHtmlDisplayTitleFromServer(t, true)

	assert.Equal(t, "<p><div class=\"content\">test</div></p>", title)
}

func TestBuildDashboardComponentWithEntityEscapesDisplayTitle(t *testing.T) {
	cfg := config.DefaultConfig()
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	rr := &DashboardRenderRequest{cfg: cfg, ex: ex}

	ent := &entities.Entity{UniqueKey: "0", Data: map[string]any{"name": "<script>x</script>"}}

	display := buildDashboardComponentSimpleWithEntity(&config.DashboardComponent{Type: "display", Title: "<b>{{ .CurrentEntity.name }}</b>"}, rr, ent)
	assert.Equal(t, "<b>&lt;script&gt;x&lt;/script&gt;</b>", display.Title)

	directory := buildDashboardComponentSimpleWithEntity(&config.DashboardComponent{
		Type:     "directory",
		Title:    "{{ .CurrentEntity.name }}",
		Contents: []*config.DashboardComponent{{Type: "display", Title: "x"}},
	}, rr, ent)
	assert.Equal(t, "directory", directory.Type)
	assert.Equal(t, "<script>x</script>", directory.Title)
}

func TestBuildActionEscapesEntityValuesInIconOnly(t *testing.T) {
	for _, allowHtml := range []bool{false, true} {
		cfg := config.DefaultConfig()
		cfg.InsecureAllowHtml = allowHtml
		cfg.Actions = append(cfg.Actions, &config.Action{
			Title: "Restart {{ .CurrentEntity.name }}",
			Icon:  "<span>{{ .CurrentEntity.icon }}</span>",
			Shell: "true",
		})

		ex := executor.DefaultExecutor(cfg)
		ex.RebuildActionMap()
		rr := &DashboardRenderRequest{cfg: cfg, ex: ex}

		binding := findBindingByTitle(ex, "Restart {{ .CurrentEntity.name }}")
		require.NotNil(t, binding)
		binding.Entity = &entities.Entity{UniqueKey: "e", Data: map[string]any{"name": "a & b", "icon": "<img src=x onerror=alert(1)>"}}

		action := buildAction(binding, rr)
		assert.Equal(t, "Restart a & b", action.Title)

		if allowHtml {
			assert.Equal(t, "<span><img src=x onerror=alert(1)></span>", action.Icon)
		} else {
			assert.Equal(t, "<span>&lt;img src=x onerror=alert(1)&gt;</span>", action.Icon)
		}
	}
}
