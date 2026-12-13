package webhooks

import (
	"crypto/hmac"
	"crypto/sha1" // DevSkim: ignore DS126858
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/OliveTin/OliveTin/internal/config"
)

var emptySecretBody = []byte(`{}`)

func signWithEmptyKey(newHash func() hash.Hash) string {
	mac := hmac.New(newHash, []byte(""))
	mac.Write(emptySecretBody)
	return hex.EncodeToString(mac.Sum(nil))
}

// Each request carries the credentials that would be valid if the secret were
// the empty string, so only the empty-secret check refuses it.
var emptySecretCredentials = map[string]func(*http.Request){
	"hmac-sha256": func(req *http.Request) {
		req.Header.Set("X-Webhook-Signature", "sha256="+signWithEmptyKey(sha256.New))
	},
	"hmac-sha1": func(req *http.Request) { // DevSkim: ignore DS126858
		req.Header.Set("X-Webhook-Signature", "sha1="+signWithEmptyKey(sha1.New)) // DevSkim: ignore DS126858
	},
	"bearer": func(req *http.Request) {
		req.Header.Set("Authorization", "Bearer ")
	},
	"basic": func(req *http.Request) {
		req.SetBasicAuth("", "")
	},
}

// A secret that refers to an unset environment variable is cleared when the
// config is loaded, so a webhook with an empty secret must refuse every request.
func TestWebhookWithEmptySecretRefusesRequests(t *testing.T) {
	for authType, addCredentials := range emptySecretCredentials {
		t.Run(authType, func(t *testing.T) {
			req := unauthenticatedWebhookRequest(t)
			addCredentials(req)

			verifier := NewAuthVerifier(config.WebhookConfig{AuthType: authType})

			assert.False(t, verifier.Verify(req, emptySecretBody))
		})
	}
}
