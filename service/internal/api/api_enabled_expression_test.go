package api

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiv1 "github.com/OliveTin/OliveTin/gen/olivetin/api/v1"
	apiv1connect "github.com/OliveTin/OliveTin/gen/olivetin/api/v1/apiv1connect"
	config "github.com/OliveTin/OliveTin/internal/config"
	entities "github.com/OliveTin/OliveTin/internal/entities"
	"github.com/OliveTin/OliveTin/internal/executor"
)

type valveTestServer struct {
	client      apiv1connect.OliveTinApiServiceClient
	ex          *executor.Executor
	openBinding string
}

func newValveTestServer(t *testing.T, state string) *valveTestServer {
	t.Helper()

	t.Cleanup(func() { entities.ClearEntitiesOfType("valve") })
	entities.ClearEntitiesOfType("valve")
	entities.AddEntity("valve", "garden", map[string]any{"title": "Garden valve", "state": state})

	cfg := config.DefaultConfig()
	cfg.Actions = append(cfg.Actions, &config.Action{
		Title:             "Open valve",
		ID:                "open_valve",
		Entity:            "valve",
		EnabledExpression: `{{ eq .CurrentEntity.state "closed" }}`,
		Shell:             "echo OPENING",
	})
	cfg.Sanitize()

	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()
	ts, client := getNewTestServerAndClientWithExecutor(cfg, ex)
	t.Cleanup(ts.Close)

	return &valveTestServer{client: client, ex: ex, openBinding: findOpenValveBindingID(t, ex)}
}

func findOpenValveBindingID(t *testing.T, ex *executor.Executor) string {
	t.Helper()

	for id, binding := range ex.MapActionBindings {
		if binding.Action != nil && binding.Action.ID == "open_valve" && binding.Entity != nil {
			return id
		}
	}

	t.Fatal("no binding for open_valve")
	return ""
}

func (s *valveTestServer) setValveState(state string) {
	entities.AddEntity("valve", "garden", map[string]any{"title": "Garden valve", "state": state})
	s.ex.RebuildActionMap()
}

func TestStartActionAndWaitBlocksDisabledAction(t *testing.T) {
	s := newValveTestServer(t, "open")

	resp, err := s.client.StartActionAndWait(context.Background(), connect.NewRequest(&apiv1.StartActionAndWaitRequest{ActionId: s.openBinding}))
	require.NoError(t, err)

	assert.True(t, resp.Msg.LogEntry.Blocked)
	assert.Contains(t, resp.Msg.LogEntry.Output, "enabledExpression")
}

func TestStartActionBlocksDisabledAction(t *testing.T) {
	s := newValveTestServer(t, "open")

	resp, err := s.client.StartAction(context.Background(), connect.NewRequest(&apiv1.StartActionRequest{
		BindingId:        s.openBinding,
		UniqueTrackingId: uuid.NewString(),
	}))
	require.NoError(t, err)

	waitForLogFinished(t, s.ex, resp.Msg.ExecutionTrackingId)
	entry, ok := s.ex.GetLog(resp.Msg.ExecutionTrackingId)
	require.True(t, ok)
	assert.True(t, entry.Blocked)
	assert.Contains(t, entry.Output, "enabledExpression")
}

func TestLatchingToggleInterlockAndRestart(t *testing.T) {
	s := newValveTestServer(t, "closed")

	first, err := s.client.StartActionAndWait(context.Background(), connect.NewRequest(&apiv1.StartActionAndWaitRequest{ActionId: s.openBinding}))
	require.NoError(t, err)
	assert.False(t, first.Msg.LogEntry.Blocked)
	assert.Contains(t, first.Msg.LogEntry.Output, "OPENING")

	s.setValveState("open")

	restart, err := s.client.RestartAction(context.Background(), connect.NewRequest(&apiv1.RestartActionRequest{
		ExecutionTrackingId: first.Msg.LogEntry.ExecutionTrackingId,
	}))
	require.NoError(t, err)

	waitForLogFinished(t, s.ex, restart.Msg.ExecutionTrackingId)
	entry, ok := s.ex.GetLog(restart.Msg.ExecutionTrackingId)
	require.True(t, ok)
	assert.True(t, entry.Blocked)
	assert.Contains(t, entry.Output, "enabledExpression")
}
