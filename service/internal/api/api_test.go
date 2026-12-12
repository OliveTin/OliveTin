package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiv1 "github.com/OliveTin/OliveTin/gen/olivetin/api/v1"
	apiv1connect "github.com/OliveTin/OliveTin/gen/olivetin/api/v1/apiv1connect"
	"github.com/OliveTin/OliveTin/internal/auth"
	authpublic "github.com/OliveTin/OliveTin/internal/auth/authpublic"
	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/entities"
	"github.com/OliveTin/OliveTin/internal/executor"
)

func getNewTestServerAndClient(injectedConfig *config.Config) (*httptest.Server, apiv1connect.OliveTinApiServiceClient) {
	ex := executor.DefaultExecutor(injectedConfig)
	ex.RebuildActionMap()
	return getNewTestServerAndClientWithExecutor(injectedConfig, ex)
}

func getNewTestServerAndClientWithExecutor(injectedConfig *config.Config, ex *executor.Executor) (*httptest.Server, apiv1connect.OliveTinApiServiceClient) {
	ex.Cfg = injectedConfig

	apiPath, apiHandler := GetNewHandler(ex)

	mux := http.NewServeMux()
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Infof("HTTP Request: %s %s", r.Method, r.URL.Path)

		// Translate /api/<service>/<method> to <service>/<method>
		fn := path.Base(r.URL.Path)
		r.URL.Path = apiPath + fn

		apiHandler.ServeHTTP(w, r)
	}))

	log.Infof("API path is %s", apiPath)

	httpclient := &http.Client{}

	ts := httptest.NewServer(mux)

	client := apiv1connect.NewOliveTinApiServiceClient(httpclient, ts.URL+"/api")

	log.Infof("Test server URL is %s", ts.URL+"/api"+apiPath)

	return ts, client
}

func TestApplyActionExecTriggersIncludesWebhookHeaderAndQueryMatches(t *testing.T) {
	cfg := &config.Action{
		ExecOnWebhook: []config.WebhookConfig{
			{
				MatchHeaders: map[string]string{"X-GitHub-Event": "push"},
				MatchQuery:   map[string]string{"source": "github"},
			},
		},
	}
	pb := &apiv1.Action{}

	applyActionExecTriggers(pb, cfg)

	require.Len(t, pb.ExecOnWebhooks, 1)
	assert.Equal(t, cfg.ExecOnWebhook[0].MatchHeaders, pb.ExecOnWebhooks[0].MatchHeaders)
	assert.Equal(t, cfg.ExecOnWebhook[0].MatchQuery, pb.ExecOnWebhooks[0].MatchQuery)
}

func TestGetActionsAndStart(t *testing.T) {
	cfg := config.DefaultConfig()

	btn1 := &config.Action{}
	btn1.Title = "blat"
	btn1.ID = "blat"
	btn1.Shell = "echo 'test'"
	cfg.Actions = append(cfg.Actions, btn1)

	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()

	conn, client := getNewTestServerAndClient(cfg)

	respInit, errInit := client.Init(context.Background(), connect.NewRequest(&apiv1.InitRequest{}))
	respGetReady, errReady := client.GetReadyz(context.Background(), connect.NewRequest(&apiv1.GetReadyzRequest{}))

	if errInit != nil {
		t.Errorf("Init request failed: %v", errInit)
		return
	}

	if errReady != nil {
		t.Errorf("GetReadyz request failed: %v", errReady)
		return
	}

	log.Infof("GetReadyz response: %v", respGetReady.Msg)

	//	assert.Equal(t, 1, len(respGb.Msg.Actions), "Got 1 action button back")

	log.Printf("Response: %+v", respInit)

	respSa, err := client.StartAction(context.Background(), connect.NewRequest(&apiv1.StartActionRequest{
		//		ActionId: "blat"
	}))

	require.Error(t, err, "Error 404 after start action")
	assert.Nil(t, respSa, "Nil response for non existing action")

	defer conn.Close()
}

func TestGetEntities(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Entities = []*config.EntityFile{
		{
			Name: "server",
			Properties: []config.EntityProperty{
				{Name: "hostname", Title: "Hostname"},
			},
		},
	}
	cfg.Sanitize()

	ts, client := getNewTestServerAndClient(cfg)
	defer ts.Close()

	setupTestEntities()

	resp, err := client.GetEntities(context.Background(), connect.NewRequest(&apiv1.GetEntitiesRequest{}))

	require.NoError(t, err, "GetEntities should not return an error")
	require.NotNil(t, resp, "GetEntities response should not be nil")
	require.NotNil(t, resp.Msg, "GetEntities response message should not be nil")

	entityDefinitions := resp.Msg.EntityDefinitions
	require.Len(t, entityDefinitions, 3, "Should return 3 entity definitions")

	validateEntityOrderAndStructure(t, entityDefinitions)
	validateNoDuplicates(t, entityDefinitions)
	validateConsistency(t, client, entityDefinitions)
	validateEntityListProperties(t, client)
}

func validateEntityListProperties(t *testing.T, client apiv1connect.OliveTinApiServiceClient) {
	t.Helper()

	resp, err := client.GetEntities(context.Background(), connect.NewRequest(&apiv1.GetEntitiesRequest{
		EntityType: "server",
		Page:       1,
		PageSize:   10,
	}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.EntityDefinitions, 1)

	serverDef := resp.Msg.EntityDefinitions[0]
	require.NotNil(t, serverDef, "server entity definition should be present")
	require.Len(t, serverDef.Properties, 1)
	assert.Equal(t, "hostname", serverDef.Properties[0].Name)
	assert.Equal(t, "Hostname", serverDef.Properties[0].Title)
	assert.Equal(t, int32(3), serverDef.TotalInstances)
	require.Len(t, serverDef.Instances, 3)
	assert.Equal(t, "alpha.example.com", serverDef.Instances[0].Fields["hostname"])
}

func setupTestEntities() {
	entities.ClearEntitiesOfType("server")
	entities.ClearEntitiesOfType("database")
	entities.ClearEntitiesOfType("application")

	entities.AddEntity("server", "zebra", map[string]any{"title": "Server Zebra", "hostname": "zebra.example.com"})
	entities.AddEntity("server", "alpha", map[string]any{"title": "Server Alpha", "hostname": "alpha.example.com"})
	entities.AddEntity("server", "beta", map[string]any{"title": "Server Beta", "hostname": "beta.example.com"})

	entities.AddEntity("database", "mysql", map[string]any{"title": "MySQL Database", "type": "mysql"})
	entities.AddEntity("database", "postgres", map[string]any{"title": "PostgreSQL Database", "type": "postgres"})

	entities.AddEntity("application", "webapp", map[string]any{"title": "Web Application", "port": 8080})
}

func validateEntityOrderAndStructure(t *testing.T, entityDefinitions []*apiv1.EntityDefinition) {
	t.Helper()

	require.GreaterOrEqual(t, len(entityDefinitions), 3, "Need at least three entity definitions before indexing")

	assert.Equal(t, "application", entityDefinitions[0].Title, "First entity should be 'application' (alphabetically first)")
	assert.Len(t, entityDefinitions[0].Instances, 1, "Application should have 1 instance")
	assert.Equal(t, "webapp", entityDefinitions[0].Instances[0].UniqueKey, "Application instance should be 'webapp'")

	assert.Equal(t, "database", entityDefinitions[1].Title, "Second entity should be 'database' (alphabetically second)")
	assert.Len(t, entityDefinitions[1].Instances, 2, "Database should have 2 instances")
	assert.Equal(t, "mysql", entityDefinitions[1].Instances[0].UniqueKey, "First database instance should be 'mysql' (alphabetically first)")
	assert.Equal(t, "postgres", entityDefinitions[1].Instances[1].UniqueKey, "Second database instance should be 'postgres' (alphabetically second)")

	assert.Equal(t, "server", entityDefinitions[2].Title, "Third entity should be 'server' (alphabetically third)")
	assert.Empty(t, entityDefinitions[2].Instances, "Server instances should not be included in bulk list response")
	assert.Equal(t, int32(3), entityDefinitions[2].TotalInstances, "Server should report total instance count")
}

func validateNoDuplicates(t *testing.T, entityDefinitions []*apiv1.EntityDefinition) {
	t.Helper()

	instanceKeys := make(map[string]map[string]bool)
	for _, def := range entityDefinitions {
		instanceKeys[def.Title] = make(map[string]bool)
		for _, inst := range def.Instances {
			assert.False(t, instanceKeys[def.Title][inst.UniqueKey], "Instance key %s should not be duplicated in entity %s", inst.UniqueKey, def.Title)
			instanceKeys[def.Title][inst.UniqueKey] = true
		}
	}
}

func validateConsistency(t *testing.T, client apiv1connect.OliveTinApiServiceClient, entityDefinitions []*apiv1.EntityDefinition) {
	t.Helper()

	resp2, err2 := client.GetEntities(context.Background(), connect.NewRequest(&apiv1.GetEntitiesRequest{}))
	require.NoError(t, err2, "Second GetEntities call should not return an error")
	require.NotNil(t, resp2.Msg)
	require.Len(t, resp2.Msg.EntityDefinitions, len(entityDefinitions), "Second call should return same number of entity definitions")

	for i, def := range entityDefinitions {
		assert.Equal(t, def.Title, resp2.Msg.EntityDefinitions[i].Title, "Entity order should be consistent across calls")
		require.Len(t, resp2.Msg.EntityDefinitions[i].Instances, len(def.Instances), "Instance count should be consistent")
		for j, inst := range def.Instances {
			assert.Equal(t, inst.UniqueKey, resp2.Msg.EntityDefinitions[i].Instances[j].UniqueKey, "Instance order should be consistent across calls")
		}
	}
}

func TestEvaluateEnabledExpression(t *testing.T) {
	tests := []struct {
		entity         *entities.Entity
		name           string
		expression     string
		expectedResult bool
	}{
		{
			name:           "empty expression returns true",
			expression:     "",
			entity:         nil,
			expectedResult: true,
		},
		{
			name:           "literal true returns true",
			expression:     "true",
			entity:         nil,
			expectedResult: true,
		},
		{
			name:           "literal True returns true (case insensitive)",
			expression:     "True",
			entity:         nil,
			expectedResult: true,
		},
		{
			name:           "literal 1 returns true",
			expression:     "1",
			entity:         nil,
			expectedResult: true,
		},
		{
			name:           "literal false returns false",
			expression:     "false",
			entity:         nil,
			expectedResult: false,
		},
		{
			name:           "literal 0 returns false",
			expression:     "0",
			entity:         nil,
			expectedResult: false,
		},
		{
			name:           "empty result returns false",
			expression:     "{{ .NonExistent }}",
			entity:         nil,
			expectedResult: false,
		},
		{
			name:           "expression with CurrentEntity true",
			expression:     "{{ eq .CurrentEntity.powered_on true }}",
			entity:         &entities.Entity{Data: map[string]any{"powered_on": true}},
			expectedResult: true,
		},
		{
			name:           "expression with CurrentEntity false",
			expression:     "{{ eq .CurrentEntity.powered_on true }}",
			entity:         &entities.Entity{Data: map[string]any{"powered_on": false}},
			expectedResult: false,
		},
		{
			name:           "expression with CurrentEntity integer 1",
			expression:     "{{ .CurrentEntity.status }}",
			entity:         &entities.Entity{Data: map[string]any{"status": 1}},
			expectedResult: true,
		},
		{
			name:           "expression with CurrentEntity integer 0",
			expression:     "{{ .CurrentEntity.status }}",
			entity:         &entities.Entity{Data: map[string]any{"status": 0}},
			expectedResult: false,
		},
		{
			name:           "template parse error returns false",
			expression:     "{{ invalid syntax }}",
			entity:         nil,
			expectedResult: false,
		},
		{
			name:           "template exec error returns false",
			expression:     "{{ .CurrentEntity.nonexistent }}",
			entity:         nil,
			expectedResult: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			action := &config.Action{
				EnabledExpression: tt.expression,
			}
			result := executor.IsActionEnabled(action, tt.entity)
			assert.Equal(t, tt.expectedResult, result, "IsActionEnabled should return expected result")
		})
	}
}

func TestBuildActionWithEnabledExpression(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.DefaultPermissions.Exec = true

	action := &config.Action{
		Title:             "Test Action",
		Shell:             "echo test",
		EnabledExpression: "{{ eq .CurrentEntity.enabled true }}",
	}
	cfg.Actions = append(cfg.Actions, action)

	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()

	binding := findBindingByTitle(ex, "Test Action")
	assert.NotNil(t, binding, "Binding should be found")

	rr := &DashboardRenderRequest{
		AuthenticatedUser: &authpublic.AuthenticatedUser{Username: "testuser"},
		cfg:               cfg,
		ex:                ex,
	}

	testWithEntity(t, binding, rr, true, true, "Action should be executable when entity.enabled is true")
	testWithEntity(t, binding, rr, false, false, "Action should not be executable when entity.enabled is false")

	bindingNoExpr := findBindingByTitle(ex, "Test Action No Expression")
	if bindingNoExpr == nil {
		actionNoExpression := &config.Action{
			Title: "Test Action No Expression",
			Shell: "echo test",
		}
		cfg.Actions = append(cfg.Actions, actionNoExpression)
		ex.RebuildActionMap()
		bindingNoExpr = findBindingByTitle(ex, "Test Action No Expression")
	}

	actionResult := buildAction(bindingNoExpr, rr)
	assert.True(t, actionResult.CanExec, "Action without enabledExpression should be executable")
}

func findBindingByTitle(ex *executor.Executor, title string) *executor.ActionBinding {
	ex.MapActionBindingsLock.RLock()
	defer ex.MapActionBindingsLock.RUnlock()

	for _, b := range ex.MapActionBindings {
		if b.Action.Title == title {
			return b
		}
	}
	return nil
}

func testWithEntity(t *testing.T, binding *executor.ActionBinding, rr *DashboardRenderRequest, enabled bool, expectedCanExec bool, message string) {
	t.Helper()

	binding.Entity = &entities.Entity{
		UniqueKey: "test-entity",
		Data:      map[string]any{"enabled": enabled},
	}

	actionResult := buildAction(binding, rr)
	assert.Equal(t, expectedCanExec, actionResult.CanExec, message)
}

// buildExecWithoutLogsTestConfig returns config for GHSA-jm28-2wcr-qf3h: user "runner" may exec but not read logs.
func buildExecWithoutLogsTestConfig(t *testing.T) (*config.Config, *authpublic.AuthenticatedUser) {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.AuthHttpHeaderUsername = "X-Ot-User"
	cfg.DefaultPermissions.View = false
	cfg.DefaultPermissions.Exec = false
	cfg.DefaultPermissions.Logs = false

	cfg.Actions = append(cfg.Actions, &config.Action{
		ID:    "run_only",
		Title: "Run Only",
		Shell: "echo sensitive-output",
		Icon:  "🔒",
	})

	cfg.AccessControlLists = append(cfg.AccessControlLists, &config.AccessControlList{
		Name:             "runner",
		MatchUsernames:   []string{"runner"},
		AddToEveryAction: true,
		Permissions:      config.PermissionsList{View: true, Exec: true, Logs: false, Kill: false},
	})

	runner := &authpublic.AuthenticatedUser{Username: "runner"}
	runner.BuildUserAcls(cfg)
	return cfg, runner
}

// TestStartActionAndWaitDeniesLogsPermission (GHSA-jm28-2wcr-qf3h) asserts sync execution endpoints
// enforce logs ACL and do not return action output to users allowed to exec but not read logs.
func TestStartActionAndWaitDeniesLogsPermission(t *testing.T) {
	cfg, _ := buildExecWithoutLogsTestConfig(t)
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	ts, client := getNewTestServerAndClientWithExecutor(cfg, ex)
	defer ts.Close()

	req := connect.NewRequest(&apiv1.StartActionAndWaitRequest{
		ActionId: "run_only",
	})
	req.Header().Set("X-Ot-User", "runner")

	_, err := client.StartActionAndWait(context.Background(), req)
	require.Error(t, err)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err),
		"user with exec:true and logs:false must not receive log output from StartActionAndWait")
}

// buildViewPermissionTestConfig returns config and users for GHSA view-permission tests:
// one action "secret_action", ACL "restricted" (view:false, logs:false) for user "low", ACL "full" (view:true, logs:true) for user "admin".
func buildViewPermissionTestConfig(t *testing.T) (*config.Config, *authpublic.AuthenticatedUser, *authpublic.AuthenticatedUser) {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.DefaultPermissions.View = false
	cfg.DefaultPermissions.Exec = false
	cfg.DefaultPermissions.Logs = false

	cfg.Actions = append(cfg.Actions, &config.Action{
		ID:    "secret_action",
		Title: "Secret Action",
		Shell: "echo sensitive",
		Icon:  "🔒",
	})

	cfg.AccessControlLists = append(cfg.AccessControlLists,
		&config.AccessControlList{
			Name:             "restricted",
			MatchUsernames:   []string{"low"},
			AddToEveryAction: true,
			Permissions:      config.PermissionsList{View: false, Exec: false, Logs: false, Kill: false},
		},
		&config.AccessControlList{
			Name:             "full",
			MatchUsernames:   []string{"admin"},
			AddToEveryAction: true,
			Permissions:      config.PermissionsList{View: true, Exec: true, Logs: true, Kill: true},
		},
	)

	lowUser := &authpublic.AuthenticatedUser{Username: "low"}
	lowUser.BuildUserAcls(cfg)
	adminUser := &authpublic.AuthenticatedUser{Username: "admin"}
	adminUser.BuildUserAcls(cfg)
	return cfg, lowUser, adminUser
}

// TestViewPermissionExcludedFromDashboard (GHSA: view permission) asserts that when a user has view: false,
// the default dashboard must not include that action. Covers GetDashboard not leaking action metadata.
func TestViewPermissionExcludedFromDashboard(t *testing.T) {
	cfg, lowUser, _ := buildViewPermissionTestConfig(t)
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()

	rr := &DashboardRenderRequest{
		AuthenticatedUser: lowUser,
		cfg:               cfg,
		ex:                ex,
	}
	db := buildDefaultDashboard(rr)

	bindingIdsInDashboard := bindingIdsInDashboardContents(db.Contents)
	assert.NotContains(t, bindingIdsInDashboard, "secret_action",
		"user with view:false must not see action in dashboard; got bindingIds: %v", bindingIdsInDashboard)
}

// TestGetActionBindingDeniedWhenNoViewPermission (GHSA: view permission) asserts that GetActionBinding
// returns permission denied for a user with view: false. Covers GetActionBinding not exposing action details.
func TestGetActionBindingDeniedWhenNoViewPermission(t *testing.T) {
	cfg, lowUser, _ := buildViewPermissionTestConfig(t)
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	api := newServer(ex)

	_, err := api.getActionBindingResponse(lowUser, "secret_action")
	require.Error(t, err)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err),
		"user with view:false must get permission denied from GetActionBinding")
}

// TestValidateArgumentTypeDeniesGuestsWhenLoginRequired (GHSA-f637-w7p2-m7fx) asserts that when
// guests must log in, ValidateArgumentType does not bypass dashboard access controls.
func TestValidateArgumentTypeDeniesGuestsWhenLoginRequired(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AuthRequireGuestsToLogin = true
	cfg.Actions = append(cfg.Actions, &config.Action{
		ID:    "a1",
		Title: "Probe",
		Shell: "echo",
		Arguments: []config.ActionArgument{
			{Name: "x", Type: "ascii"},
		},
	})
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	ts, client := getNewTestServerAndClient(cfg)
	defer ts.Close()

	_, err := client.ValidateArgumentType(context.Background(), connect.NewRequest(&apiv1.ValidateArgumentTypeRequest{
		BindingId:    "a1",
		ArgumentName: "x",
		Value:        "v",
		Type:         "ascii",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err),
		"guest must not call ValidateArgumentType when AuthRequireGuestsToLogin is true")
}

// TestValidateArgumentTypeDeniedWithoutViewPermission (GHSA-f637-w7p2-m7fx) asserts ValidateArgumentType
// respects the same view ACL as GetActionBinding so the RPC cannot enumerate restricted actions.
func TestValidateArgumentTypeDeniedWithoutViewPermission(t *testing.T) {
	cfg, _, _ := buildViewPermissionTestConfig(t)
	cfg.AuthHttpHeaderUsername = "X-Ot-User"
	for i := range cfg.Actions {
		if cfg.Actions[i].ID == "secret_action" {
			cfg.Actions[i].Arguments = []config.ActionArgument{{Name: "target", Type: "ascii"}}
			break
		}
	}
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	ts, client := getNewTestServerAndClient(cfg)
	defer ts.Close()

	req := connect.NewRequest(&apiv1.ValidateArgumentTypeRequest{
		BindingId:    "secret_action",
		ArgumentName: "target",
		Value:        "ok",
		Type:         "ascii",
	})
	req.Header().Set("X-Ot-User", "low")

	_, err := client.ValidateArgumentType(context.Background(), req)
	require.Error(t, err)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err),
		"user with view:false must get permission denied from ValidateArgumentType")
}

// TestValidateArgumentTypeAllowedWithViewPermission (GHSA-f637-w7p2-m7fx) asserts authenticated users
// with view access can still use ValidateArgumentType for argument validation.
func TestValidateArgumentTypeAllowedWithViewPermission(t *testing.T) {
	cfg, _, _ := buildViewPermissionTestConfig(t)
	cfg.AuthHttpHeaderUsername = "X-Ot-User"
	for i := range cfg.Actions {
		if cfg.Actions[i].ID == "secret_action" {
			cfg.Actions[i].Arguments = []config.ActionArgument{{Name: "target", Type: "ascii"}}
			break
		}
	}
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	ts, client := getNewTestServerAndClient(cfg)
	defer ts.Close()

	req := connect.NewRequest(&apiv1.ValidateArgumentTypeRequest{
		BindingId:    "secret_action",
		ArgumentName: "target",
		Value:        "ok",
		Type:         "ascii",
	})
	req.Header().Set("X-Ot-User", "admin")

	resp, err := client.ValidateArgumentType(context.Background(), req)
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Msg)
	assert.True(t, resp.Msg.Valid, "admin with view:true should get successful validation for a valid ascii value")
}

// TestViewPermissionAllowedSeesAction (GHSA: view permission) asserts that a user with view: true
// still sees the action in the dashboard and can fetch it via GetActionBinding.
func TestViewPermissionAllowedSeesAction(t *testing.T) {
	cfg, _, adminUser := buildViewPermissionTestConfig(t)
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	api := newServer(ex)

	rr := &DashboardRenderRequest{
		AuthenticatedUser: adminUser,
		cfg:               cfg,
		ex:                ex,
	}
	db := buildDefaultDashboard(rr)
	bindingIdsInDashboard := bindingIdsInDashboardContents(db.Contents)
	assert.Contains(t, bindingIdsInDashboard, "secret_action",
		"user with view:true must see action in dashboard; got bindingIds: %v", bindingIdsInDashboard)

	resp, err := api.getActionBindingResponse(adminUser, "secret_action")
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Action)
	assert.Equal(t, "secret_action", resp.Action.BindingId)
}

// TestGetActionBindingAllowsHiddenWhenViewAllowed asserts that hidden is not a security control:
// users with view permission can fetch action details for hidden actions (e.g. webhook helpers).
func TestGetActionBindingAllowsHiddenWhenViewAllowed(t *testing.T) {
	cfg, lowUser, adminUser := buildViewPermissionTestConfig(t)
	cfg.Actions = append(cfg.Actions, &config.Action{
		ID:     "webhook_helper",
		Title:  "Webhook Helper",
		Shell:  "echo webhook",
		Hidden: true,
	})
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	api := newServer(ex)

	rr := &DashboardRenderRequest{
		AuthenticatedUser: adminUser,
		cfg:               cfg,
		ex:                ex,
	}
	db := buildDefaultDashboard(rr)
	assert.NotContains(t, bindingIdsInDashboardContents(db.Contents), "webhook_helper",
		"hidden actions must stay off the default dashboard")

	resp, err := api.getActionBindingResponse(adminUser, "webhook_helper")
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Action)
	assert.Equal(t, "webhook_helper", resp.Action.BindingId)
	assert.Equal(t, "Webhook Helper", resp.Action.Title)

	_, err = api.getActionBindingResponse(lowUser, "webhook_helper")
	require.Error(t, err)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err),
		"users without view ACL must still be denied for hidden actions")
}

// TestViewPermissionExcludedFromCustomDashboard (issue #921) asserts that when a custom dashboard
// lists an action by title, users without view permission do not see that action (title or icon).
func TestViewPermissionExcludedFromCustomDashboard(t *testing.T) {
	cfg, lowUser, _ := buildViewPermissionTestConfig(t)
	cfg.Dashboards = []*config.DashboardComponent{
		{
			Title: "Custom",
			Contents: []*config.DashboardComponent{
				{Title: "Secret Action"},
			},
		},
	}
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()

	rr := &DashboardRenderRequest{
		AuthenticatedUser: lowUser,
		cfg:               cfg,
		ex:                ex,
	}
	dashboard := findDashboardByTitle(rr, "Custom")
	require.NotNil(t, dashboard)
	db := buildDashboardFromConfig(dashboard, rr)
	require.NotNil(t, db)

	bindingIdsInDashboard := bindingIdsInDashboardContents(db.Contents)
	assert.NotContains(t, bindingIdsInDashboard, "secret_action",
		"user with view:false must not see action on custom dashboard; got bindingIds: %v", bindingIdsInDashboard)
	assert.False(t, dashboardContentsContainForbiddenComponent(db.Contents, "Secret Action", "🔒"),
		"user with view:false must not see Secret Action title or lock icon in custom dashboard")
}

// TestViewPermissionExcludedFromEntityDashboard (GHSA: view permission) asserts that when a dashboard
// has an entity fieldset listing an action, users without view permission do not see that action.
func TestViewPermissionExcludedFromEntityDashboard(t *testing.T) {
	entities.ClearEntitiesOfType("vp_entity_test")
	defer entities.ClearEntitiesOfType("vp_entity_test")
	entities.AddEntity("vp_entity_test", "1", map[string]any{"title": "Test Entity"})

	cfg, lowUser, _ := buildViewPermissionTestConfig(t)
	cfg.Dashboards = []*config.DashboardComponent{
		{
			Title: "WithEntity",
			Contents: []*config.DashboardComponent{
				{
					Title: "Servers", Type: "fieldset", Entity: "vp_entity_test",
					Contents: []*config.DashboardComponent{{Title: "Secret Action"}},
				},
			},
		},
	}
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()

	rr := &DashboardRenderRequest{
		AuthenticatedUser: lowUser,
		cfg:               cfg,
		ex:                ex,
	}
	dashboard := findDashboardByTitle(rr, "WithEntity")
	require.NotNil(t, dashboard)
	db := buildDashboardFromConfig(dashboard, rr)
	require.NotNil(t, db)

	bindingIdsInDashboard := bindingIdsInDashboardContents(db.Contents)
	assert.NotContains(t, bindingIdsInDashboard, "secret_action",
		"user with view:false must not see action in entity fieldset; got bindingIds: %v", bindingIdsInDashboard)
	assert.False(t, dashboardContentsContainForbiddenComponent(db.Contents, "Secret Action", "🔒"),
		"user with view:false must not see Secret Action title or lock icon in entity dashboard")
}

func bindingIdsInDashboardContents(contents []*apiv1.DashboardComponent) []string {
	var ids []string
	for _, c := range contents {
		ids = append(ids, bindingIdsFromComponent(c)...)
	}
	return ids
}

func bindingIdsFromComponent(c *apiv1.DashboardComponent) []string {
	if c == nil {
		return nil
	}
	var ids []string
	if c.Action != nil && c.Action.BindingId != "" {
		ids = append(ids, c.Action.BindingId)
	}
	return append(ids, bindingIdsInDashboardContents(c.Contents)...)
}

func componentHasForbiddenTitleOrIcon(c *apiv1.DashboardComponent, forbiddenTitle, forbiddenIcon string) bool {
	return c != nil && (c.Title == forbiddenTitle || c.Icon == forbiddenIcon)
}

func componentOrDescendantsContainForbidden(c *apiv1.DashboardComponent, forbiddenTitle, forbiddenIcon string) bool {
	if c == nil {
		return false
	}
	if componentHasForbiddenTitleOrIcon(c, forbiddenTitle, forbiddenIcon) {
		return true
	}
	return dashboardContentsContainForbiddenComponent(c.Contents, forbiddenTitle, forbiddenIcon)
}

// dashboardContentsContainForbiddenComponent recursively walks contents and returns true if any
// component has Title == forbiddenTitle or Icon == forbiddenIcon.
func dashboardContentsContainForbiddenComponent(contents []*apiv1.DashboardComponent, forbiddenTitle, forbiddenIcon string) bool {
	for _, c := range contents {
		if componentOrDescendantsContainForbidden(c, forbiddenTitle, forbiddenIcon) {
			return true
		}
	}
	return false
}

func TestOrderTopLevelDashboardComponents_RegularFieldsetsPreserveConfigOrder(t *testing.T) {
	zebra := &apiv1.DashboardComponent{Title: "Zebra", Type: "fieldset", EntityType: ""}
	alpha := &apiv1.DashboardComponent{Title: "Alpha", Type: "fieldset", EntityType: ""}
	root := &apiv1.DashboardComponent{Title: "Actions", Type: "fieldset", EntityType: ""}
	components := []*apiv1.DashboardComponent{zebra, alpha, root}

	out := orderTopLevelDashboardComponents(components, root)

	require.Len(t, out, 3)
	assert.Same(t, zebra, out[0], "first must be Zebra (config order)")
	assert.Same(t, alpha, out[1], "second must be Alpha (config order)")
	assert.Same(t, root, out[2], "third must be root Actions fieldset")
}

func TestOrderTopLevelDashboardComponents_SortablesSorted(t *testing.T) {
	entityBeta := &apiv1.DashboardComponent{Title: "Beta", Type: "fieldset", EntityType: "server"}
	entityAlpha := &apiv1.DashboardComponent{Title: "Alpha", Type: "fieldset", EntityType: "server"}
	components := []*apiv1.DashboardComponent{entityBeta, entityAlpha}

	out := orderTopLevelDashboardComponents(components, nil)

	require.Len(t, out, 2)
	assert.Equal(t, "Alpha", out[0].Title, "sortables ordered by title")
	assert.Equal(t, "Beta", out[1].Title)
}

// TestEventStreamACLNoLeakToUnauthorizedUser (GHSA-228v-wc5r-j8m7) asserts that EventStream
// does not send execution events or output chunks to users who are not allowed to view that action's logs.
func TestEventStreamACLNoLeakToUnauthorizedUser(t *testing.T) {
	cfg, lowUser, adminUser := buildViewPermissionTestConfig(t)
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	api := newServer(ex)

	binding := ex.FindBindingByID("secret_action")
	require.NotNil(t, binding, "secret_action binding must exist")

	clientLow, clientAdmin := addEventStreamTestClients(t, api, lowUser, adminUser)
	defer removeEventStreamTestClients(api, clientLow, clientAdmin)

	runEventStreamTestExecution(t, ex, cfg, binding, adminUser)
	adminEvents := drainEventStreamUntilFinished(clientAdmin.channel, 2*time.Second)
	lowEvents := drainEventStreamWithTimeout(clientLow.channel, 50*time.Millisecond)

	assertEventStreamLowUserReceivesNothing(t, lowEvents)
	assertEventStreamAdminReceivesSecretActionEvents(t, adminEvents)
}

func TestEntityChangedEventBroadcast(t *testing.T) {
	cfg := config.DefaultConfig()
	ex := executor.DefaultExecutor(cfg)
	api := newServer(ex)
	user := &authpublic.AuthenticatedUser{Username: "entity-test"}

	client := &streamingClient{
		channel:           make(chan *apiv1.EventStreamResponse, 1),
		AuthenticatedUser: user,
		heartbeatStop:     make(chan struct{}),
		heartbeatDone:     make(chan struct{}),
	}
	close(client.heartbeatDone)
	require.NoError(t, api.registerStreamingClient(client))
	defer api.removeClient(client)

	api.onEntityChanged()

	select {
	case ev := <-client.channel:
		require.NotNil(t, ev.GetEntityChanged())
	default:
		t.Fatal("expected EventEntityChanged on event stream")
	}
}

func TestRegisterStreamingClientEnforcesLimit(t *testing.T) {
	cfg := config.DefaultConfig()
	ex := executor.DefaultExecutor(cfg)
	api := newServer(ex)
	clients := make([]*streamingClient, 0, maxEventStreamClients)
	for i := range maxEventStreamClients {
		client := &streamingClient{
			channel:           make(chan *apiv1.EventStreamResponse, 1),
			AuthenticatedUser: &authpublic.AuthenticatedUser{Username: fmt.Sprintf("limit-test-%d", i)},
			heartbeatStop:     make(chan struct{}),
			heartbeatDone:     make(chan struct{}),
		}
		close(client.heartbeatDone)
		require.NoError(t, api.registerStreamingClient(client))
		clients = append(clients, client)
	}

	overflow := &streamingClient{
		channel:           make(chan *apiv1.EventStreamResponse, 1),
		AuthenticatedUser: &authpublic.AuthenticatedUser{Username: "limit-test-overflow"},
		heartbeatStop:     make(chan struct{}),
		heartbeatDone:     make(chan struct{}),
	}
	close(overflow.heartbeatDone)
	err := api.registerStreamingClient(overflow)
	require.ErrorIs(t, err, errEventStreamClientLimit)
	assert.Len(t, api.streamingClients, maxEventStreamClients)

	api.removeClient(clients[0])
	require.NoError(t, api.registerStreamingClient(overflow))
	assert.Len(t, api.streamingClients, maxEventStreamClients)

	for _, client := range clients[1:] {
		api.removeClient(client)
	}
	api.removeClient(overflow)
}

// TestEventStreamReleasesSlotWhenClientDisconnects fills every EventStream slot
// a guest address may hold, disconnects all those clients and expects the slots to be released right
// away, so a new client is accepted instead of being rejected with
// "concurrent client limit reached".
func TestEventStreamReleasesSlotWhenClientDisconnects(t *testing.T) {
	cfg := config.DefaultConfig()
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()

	ts, client := getNewTestServerAndClientWithExecutor(cfg, ex)
	defer ts.Close()

	server := ensureExecutorListener(ex)

	cancels := make([]context.CancelFunc, 0, maxEventStreamClientsPerGuestAddress)
	for range maxEventStreamClientsPerGuestAddress {
		cancels = append(cancels, openEventStreamAndReadHeartbeat(t, client))
	}
	require.Equal(t, maxEventStreamClientsPerGuestAddress, countStreamingClients(server))

	for _, cancel := range cancels {
		cancel()
	}

	// The next heartbeat is 10s away, so anything under that proves the
	// disconnect itself released the slots, not a later failed write.
	require.Eventually(t, func() bool {
		return countStreamingClients(server) == 0
	}, 2*time.Second, 10*time.Millisecond, "disconnected EventStream clients still hold their slots")

	cancel := openEventStreamAndReadHeartbeat(t, client)
	cancel()
}

func openEventStreamAndReadHeartbeat(t *testing.T, client apiv1connect.OliveTinApiServiceClient) context.CancelFunc {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	stream, err := client.EventStream(ctx, connect.NewRequest(&apiv1.EventStreamRequest{}))
	require.NoError(t, err)
	require.True(t, stream.Receive(), "expected an initial heartbeat, got error: %v", stream.Err())
	require.NotNil(t, stream.Msg().GetHeartbeat())

	return cancel
}

func countStreamingClients(api *oliveTinAPI) int {
	api.streamingClientsMutex.RLock()
	defer api.streamingClientsMutex.RUnlock()

	return len(api.streamingClients)
}

func addEventStreamTestClients(t *testing.T, api *oliveTinAPI, lowUser, adminUser *authpublic.AuthenticatedUser) (*streamingClient, *streamingClient) {
	t.Helper()
	clientLow := &streamingClient{
		channel:           make(chan *apiv1.EventStreamResponse, 20),
		AuthenticatedUser: lowUser,
	}
	clientAdmin := &streamingClient{
		channel:           make(chan *apiv1.EventStreamResponse, 20),
		AuthenticatedUser: adminUser,
	}
	api.streamingClientsMutex.Lock()
	api.streamingClients[clientLow] = struct{}{}
	api.streamingClients[clientAdmin] = struct{}{}
	api.streamingClientsMutex.Unlock()
	return clientLow, clientAdmin
}

func removeEventStreamTestClients(api *oliveTinAPI, clientLow, clientAdmin *streamingClient) {
	api.streamingClientsMutex.Lock()
	delete(api.streamingClients, clientLow)
	delete(api.streamingClients, clientAdmin)
	api.streamingClientsMutex.Unlock()
	close(clientLow.channel)
	close(clientAdmin.channel)
}

func runEventStreamTestExecution(t *testing.T, ex *executor.Executor, cfg *config.Config, binding *executor.ActionBinding, adminUser *authpublic.AuthenticatedUser) {
	t.Helper()
	execReq := &executor.ExecutionRequest{
		Binding:           binding,
		Arguments:         map[string]string{},
		TrackingID:        uuid.NewString(),
		Cfg:               cfg,
		AuthenticatedUser: adminUser,
	}
	wg, _ := ex.ExecRequest(execReq)
	wg.Wait()
}

func drainEventStreamUntilFinished(ch <-chan *apiv1.EventStreamResponse, timeout time.Duration) []*apiv1.EventStreamResponse {
	var out []*apiv1.EventStreamResponse
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		ev, finished := recvEventStreamOne(ch, 50*time.Millisecond)
		if ev != nil {
			out = append(out, ev)
		}
		if finished {
			return out
		}
	}
	return out
}

func recvEventStreamOne(ch <-chan *apiv1.EventStreamResponse, timeout time.Duration) (*apiv1.EventStreamResponse, bool) {
	select {
	case ev, ok := <-ch:
		if !ok {
			return nil, true
		}
		return ev, ev.GetExecutionFinished() != nil
	case <-time.After(timeout):
		return nil, true
	}
}

func eventStreamRecvResult(ev *apiv1.EventStreamResponse, ok bool) (*apiv1.EventStreamResponse, bool) {
	if !ok {
		return nil, true
	}
	return ev, false
}

func recvEventStreamWithTimeoutOne(ch <-chan *apiv1.EventStreamResponse, timeout time.Duration) (*apiv1.EventStreamResponse, bool) {
	select {
	case ev, ok := <-ch:
		return eventStreamRecvResult(ev, ok)
	case <-time.After(timeout):
		return nil, true
	}
}

func drainEventStreamWithTimeout(ch <-chan *apiv1.EventStreamResponse, timeout time.Duration) []*apiv1.EventStreamResponse {
	var out []*apiv1.EventStreamResponse
	for {
		ev, done := recvEventStreamWithTimeoutOne(ch, timeout)
		if done {
			return out
		}
		out = append(out, ev)
	}
}

func assertEventStreamLowUserReceivesNothing(t *testing.T, lowEvents []*apiv1.EventStreamResponse) {
	t.Helper()
	for _, ev := range lowEvents {
		assert.Nil(t, ev.GetExecutionStarted(), "low-privilege user must not receive ExecutionStarted")
		assert.Nil(t, ev.GetExecutionFinished(), "low-privilege user must not receive ExecutionFinished")
		assert.Nil(t, ev.GetOutputChunk(), "low-privilege user must not receive OutputChunk")
	}
	assert.Empty(t, lowEvents, "low-privilege user with Logs:false must not receive any execution events")
}

func assertEventStreamAdminReceivesSecretActionEvents(t *testing.T, adminEvents []*apiv1.EventStreamResponse) {
	t.Helper()
	var gotStarted, gotFinished bool
	for _, ev := range adminEvents {
		if ev.GetExecutionStarted() != nil {
			gotStarted = true
			assert.Equal(t, "secret_action", ev.GetExecutionStarted().LogEntry.GetBindingId())
		}
		if ev.GetExecutionFinished() != nil {
			gotFinished = true
			assert.Equal(t, "secret_action", ev.GetExecutionFinished().LogEntry.GetBindingId())
		}
	}
	assert.True(t, gotStarted, "admin must receive ExecutionStarted for secret_action")
	assert.True(t, gotFinished, "admin must receive ExecutionFinished for secret_action")
}

func TestExecutionStatusReturnsBackToDashboards(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{
		{Title: "Dashboard Action", Shell: "echo ok"},
	}
	cfg.Dashboards = []*config.DashboardComponent{
		{
			Title: "Ops",
			Contents: []*config.DashboardComponent{
				{Title: "Dashboard Action"},
			},
		},
	}

	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	binding := ex.FindBindingWithNoEntity(cfg.Actions[0])
	require.NotNil(t, binding)

	_, client := getNewTestServerAndClientWithExecutor(cfg, ex)

	startResp, err := client.StartAction(context.Background(), connect.NewRequest(&apiv1.StartActionRequest{
		BindingId: binding.ID,
	}))
	require.NoError(t, err)

	statusResp, err := client.ExecutionStatus(context.Background(), connect.NewRequest(&apiv1.ExecutionStatusRequest{
		ExecutionTrackingId: startResp.Msg.ExecutionTrackingId,
	}))
	require.NoError(t, err)
	require.NotNil(t, statusResp.Msg)
	require.Len(t, statusResp.Msg.BackToDashboards, 1)
	assert.Equal(t, "Ops", statusResp.Msg.BackToDashboards[0].Title)
	assert.Equal(t, "/dashboards/Ops", statusResp.Msg.BackToDashboards[0].Path)
}

func TestGetActionBindingReturnsBackToDashboards(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{
		{Title: "Dashboard Action", Shell: "echo ok"},
	}
	cfg.Dashboards = []*config.DashboardComponent{
		{
			Title: "Ops",
			Contents: []*config.DashboardComponent{
				{Title: "Dashboard Action"},
			},
		},
	}

	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	binding := ex.FindBindingWithNoEntity(cfg.Actions[0])
	require.NotNil(t, binding)

	_, client := getNewTestServerAndClientWithExecutor(cfg, ex)

	resp, err := client.GetActionBinding(context.Background(), connect.NewRequest(&apiv1.GetActionBindingRequest{
		BindingId: binding.ID,
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg)
	require.Len(t, resp.Msg.BackToDashboards, 1)
	assert.Equal(t, "Ops", resp.Msg.BackToDashboards[0].Title)
	assert.Equal(t, "/dashboards/Ops", resp.Msg.BackToDashboards[0].Path)
}

func TestBuildActionIncludesGroups(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.ActionGroups = map[string]*config.ActionGroup{
		"con2queue10": {MaxConcurrent: 2, QueueSize: 10},
	}
	cfg.Actions = []*config.Action{
		{Title: "Long running action", Shell: "sleep 1", Groups: []string{"con2queue10", "missing"}},
	}
	cfg.Sanitize()

	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	binding := ex.FindBindingWithNoEntity(cfg.Actions[0])
	require.NotNil(t, binding)

	rr := &DashboardRenderRequest{cfg: cfg, ex: ex}
	actionResult := buildAction(binding, rr)

	require.Len(t, actionResult.Groups, 2)
	assert.Equal(t, "con2queue10", actionResult.Groups[0].Name)
	assert.Equal(t, int32(2), actionResult.Groups[0].MaxConcurrent)
	assert.Equal(t, int32(10), actionResult.Groups[0].QueueSize)
	assert.Equal(t, "missing", actionResult.Groups[1].Name)
	assert.Equal(t, int32(0), actionResult.Groups[1].MaxConcurrent)
}

func TestBuildChoicesExpandsChecklistEntityChoices(t *testing.T) {
	entities.AddEntity("room", "0", map[string]any{"hostname": "attic"})
	entities.AddEntity("room", "1", map[string]any{"hostname": "basement"})
	t.Cleanup(func() {
		entities.ClearEntitiesOfType("room")
	})

	cfg := config.DefaultConfig()
	cfg.Entities = []*config.EntityFile{
		{Name: "room", File: "room.yaml"},
	}
	cfg.Sanitize()

	user := &authpublic.AuthenticatedUser{Username: "guest", Provider: "system"}
	user.BuildUserAcls(cfg)

	arg := config.ActionArgument{
		Type:   "checklist",
		Entity: "room",
		Choices: []config.ActionArgumentChoice{
			{Title: "{{ room.hostname }}", Value: "{{ room.hostname }}"},
		},
	}

	choices := buildChoices(arg, &DashboardRenderRequest{AuthenticatedUser: user, cfg: cfg})
	require.Len(t, choices, 2)
	assert.Equal(t, "attic", choices[0].Value)
	assert.Equal(t, "attic", choices[0].Title)
	assert.Equal(t, "basement", choices[1].Value)
	assert.Equal(t, "basement", choices[1].Title)
}

func TestValidateArgumentTypeRejectsUnboundCustomRegex(t *testing.T) {
	cfg := config.DefaultConfig()
	ts, client := getNewTestServerAndClient(cfg)
	defer ts.Close()

	resp, err := client.ValidateArgumentType(context.Background(), connect.NewRequest(&apiv1.ValidateArgumentTypeRequest{
		Value: "aaaa",
		Type:  "regex:a+",
	}))
	require.NoError(t, err)
	assert.False(t, resp.Msg.Valid, "a caller-supplied regex must not be evaluated without a binding")
	assert.Contains(t, resp.Msg.Description, "custom regex types can only be validated for a configured action argument")
}

func TestValidateArgumentTypeUnboundBuiltinTypeStillValidates(t *testing.T) {
	cfg := config.DefaultConfig()
	ts, client := getNewTestServerAndClient(cfg)
	defer ts.Close()

	valid, err := client.ValidateArgumentType(context.Background(), connect.NewRequest(&apiv1.ValidateArgumentTypeRequest{
		Value: "hello",
		Type:  "ascii",
	}))
	require.NoError(t, err)
	assert.True(t, valid.Msg.Valid)

	invalid, err := client.ValidateArgumentType(context.Background(), connect.NewRequest(&apiv1.ValidateArgumentTypeRequest{
		Value: "hello; rm -rf /",
		Type:  "ascii_identifier",
	}))
	require.NoError(t, err)
	assert.False(t, invalid.Msg.Valid)
}

func TestValidateArgumentTypeBoundCustomRegexStillValidates(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Actions = append(cfg.Actions, &config.Action{
		ID:    "regex_action",
		Title: "Regex action",
		Exec:  []string{"echo", "{{ code }}"},
		Arguments: []config.ActionArgument{
			{Name: "code", Type: "regex:[a-z]{3}"},
		},
	})
	cfg.Sanitize()
	ts, client := getNewTestServerAndClient(cfg)
	defer ts.Close()

	resp, err := client.ValidateArgumentType(context.Background(), connect.NewRequest(&apiv1.ValidateArgumentTypeRequest{
		BindingId:    "regex_action",
		ArgumentName: "code",
		Value:        "abc",
		Type:         "regex:[a-z]{3}",
	}))
	require.NoError(t, err)
	assert.True(t, resp.Msg.Valid, "configured custom regex arguments must still validate")
}

func newLimitTestStreamingClient(user *authpublic.AuthenticatedUser, remoteHost string) *streamingClient {
	client := &streamingClient{
		channel:           make(chan *apiv1.EventStreamResponse, 1),
		AuthenticatedUser: user,
		remoteHost:        remoteHost,
		heartbeatStop:     make(chan struct{}),
		heartbeatDone:     make(chan struct{}),
	}
	close(client.heartbeatDone)
	return client
}

func TestRegisterStreamingClientLimitsEachUser(t *testing.T) {
	api := newServer(executor.DefaultExecutor(config.DefaultConfig()))
	alice := &authpublic.AuthenticatedUser{Username: "alice", Provider: "local"}

	for range maxEventStreamClientsPerUser {
		require.NoError(t, api.registerStreamingClient(newLimitTestStreamingClient(alice, "192.0.2.1")))
	}

	err := api.registerStreamingClient(newLimitTestStreamingClient(alice, "192.0.2.2"))
	require.ErrorIs(t, err, errEventStreamIdentityLimit)

	sameNameOtherProvider := &authpublic.AuthenticatedUser{Username: "alice", Provider: "oauth2"}
	require.NoError(t, api.registerStreamingClient(newLimitTestStreamingClient(sameNameOtherProvider, "192.0.2.1")))
}

func TestRegisterStreamingClientLimitsGuestsPerAddress(t *testing.T) {
	api := newServer(executor.DefaultExecutor(config.DefaultConfig()))
	guest := &authpublic.AuthenticatedUser{Username: "guest", Provider: "system"}

	for range maxEventStreamClientsPerGuestAddress {
		require.NoError(t, api.registerStreamingClient(newLimitTestStreamingClient(guest, "192.0.2.1")))
	}

	err := api.registerStreamingClient(newLimitTestStreamingClient(guest, "192.0.2.1"))
	require.ErrorIs(t, err, errEventStreamIdentityLimit)

	require.NoError(t, api.registerStreamingClient(newLimitTestStreamingClient(guest, "192.0.2.2")))
}

// TestEventStreamGuestCannotTakeEverySlot opens streams as a guest until the
// server refuses, then checks that a logged-in user can still connect.
func TestEventStreamGuestCannotTakeEverySlot(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AuthLocalUsers.Enabled = true
	cfg.AuthLocalUsers.Users = []*config.LocalUser{{Username: "alice"}}
	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()

	ts, client := getNewTestServerAndClientWithExecutor(cfg, ex)
	defer ts.Close()

	for range maxEventStreamClientsPerGuestAddress {
		cancel := openEventStreamAndReadHeartbeat(t, client)
		defer cancel()
	}

	// Cancel before ts.Close runs, or Close waits for these streams forever.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream, err := client.EventStream(ctx, connect.NewRequest(&apiv1.EventStreamRequest{}))
	require.NoError(t, err)
	require.False(t, stream.Receive())
	assert.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(stream.Err()))

	sid := uuid.NewString()
	auth.RegisterUserSession(cfg, "local", sid, "alice")
	req := connect.NewRequest(&apiv1.EventStreamRequest{})
	req.Header().Set("Cookie", "olivetin-sid-local="+sid)
	userStream, err := client.EventStream(ctx, req)
	require.NoError(t, err)
	require.True(t, userStream.Receive(), "logged-in user was refused: %v", userStream.Err())
}
