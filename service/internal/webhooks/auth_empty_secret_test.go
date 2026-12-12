package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/OliveTin/OliveTin/internal/config"
)

// A secret that refers to an unset environment variable is cleared when the
// config is loaded, so a webhook with an empty secret must refuse every request.
func TestWebhookWithEmptySecretRefusesRequests(t *testing.T) {
	body := []byte(`{}`)
	mac := hmac.New(sha256.New, []byte(""))
	mac.Write(body)

	for _, authType := range []string{"hmac-sha256", "hmac-sha1", "bearer", "basic"} { // DevSkim: ignore DS126858
		t.Run(authType, func(t *testing.T) {
			req := unauthenticatedWebhookRequest(t)
			req.Header.Set("X-Webhook-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
			req.Header.Set("Authorization", "Bearer ")
			req.SetBasicAuth("", "")

			verifier := NewAuthVerifier(config.WebhookConfig{AuthType: authType})

			assert.False(t, verifier.Verify(req, body))
		})
	}
}
