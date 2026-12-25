package api

import (
	ctx "context"
	"fmt"
	"time"

	"connectrpc.com/connect"

	apiv1 "github.com/OliveTin/OliveTin/gen/olivetin/api/v1"
	"github.com/OliveTin/OliveTin/internal/auth"
	"github.com/OliveTin/OliveTin/internal/config"
)

// GetConfigReloadStatus shows config file paths and load errors, the same
// information as the Diagnostics page, so it needs the same permission.
func (api *oliveTinAPI) GetConfigReloadStatus(ctx ctx.Context, req *connect.Request[apiv1.GetConfigReloadStatusRequest]) (*connect.Response[apiv1.GetConfigReloadStatusResponse], error) {
	user := auth.UserFromApiCall(ctx, req, api.cfg)
	if !userCanSeeDiagnostics(user) {
		return nil, connect.NewError(connect.CodePermissionDenied, fmt.Errorf("config reload status is not available for your account"))
	}

	attempts, lastAccepted := config.ConfigLoadAttempts()

	res := &apiv1.GetConfigReloadStatusResponse{
		Attempts: make([]*apiv1.ConfigLoadAttempt, 0, len(attempts)),
	}

	for _, attempt := range attempts {
		res.Attempts = append(res.Attempts, configLoadAttemptToPb(attempt))
	}

	if lastAccepted != nil {
		res.LastAccepted = configLoadAttemptToPb(*lastAccepted)
	}

	return connect.NewResponse(res), nil
}

func configLoadAttemptToPb(attempt config.ConfigLoadAttempt) *apiv1.ConfigLoadAttempt {
	files := make([]*apiv1.ConfigFileLoadStatus, 0, len(attempt.Files))
	for _, file := range attempt.Files {
		files = append(files, &apiv1.ConfigFileLoadStatus{
			Path:    file.Path,
			ModTime: formatReloadStatusTime(file.ModTime),
			Error:   file.Error,
		})
	}

	return &apiv1.ConfigLoadAttempt{
		Startup:    attempt.Startup,
		StartedAt:  formatReloadStatusTime(attempt.StartedAt),
		FinishedAt: formatReloadStatusTime(attempt.FinishedAt),
		Accepted:   attempt.Accepted,
		Error:      attempt.Error,
		Files:      files,
	}
}

func formatReloadStatusTime(when time.Time) string {
	if when.IsZero() {
		return ""
	}

	return when.Format(time.RFC3339Nano)
}
