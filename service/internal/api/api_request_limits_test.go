package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/OliveTin/OliveTin/internal/config"
)

func postRawLogin(t *testing.T, url string, body []byte, gzipped bool) (int, string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/api/LocalUserLogin", bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	if gzipped {
		req.Header.Set("Content-Encoding", "gzip")
	}

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	return resp.StatusCode, string(respBody)
}

func gzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()

	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	require.NoError(t, err)
	_, err = zw.Write(data)
	require.NoError(t, err)
	require.NoError(t, zw.Close())

	return buf.Bytes()
}

func loginBodyWithUsernameSize(n int) []byte {
	return []byte(`{"username":"` + strings.Repeat("A", n) + `","password":"x"}`)
}

func connectErrorCode(t *testing.T, body string) string {
	t.Helper()

	var parsed struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &parsed), "body: %.200s", body)

	return parsed.Code
}

func TestApiRefusesGzipBodyThatDecompressesPastTheLimit(t *testing.T) {
	ts, _ := getNewTestServerAndClient(config.DefaultConfig())
	defer ts.Close()

	compressed := gzipBytes(t, loginBodyWithUsernameSize(MaxRequestBodyBytes))
	require.Less(t, len(compressed), MaxRequestBodyBytes, "the compressed body itself must be under the limit")

	status, body := postRawLogin(t, ts.URL, compressed, true)

	assert.Equal(t, http.StatusTooManyRequests, status)
	assert.Equal(t, "resource_exhausted", connectErrorCode(t, body))
}

func TestApiRefusesUncompressedBodyPastTheLimit(t *testing.T) {
	ts, _ := getNewTestServerAndClient(config.DefaultConfig())
	defer ts.Close()

	status, body := postRawLogin(t, ts.URL, loginBodyWithUsernameSize(MaxRequestBodyBytes), false)

	assert.Equal(t, http.StatusTooManyRequests, status)
	assert.Equal(t, "resource_exhausted", connectErrorCode(t, body))
}

func TestApiAcceptsBodyUnderTheLimit(t *testing.T) {
	ts, _ := getNewTestServerAndClient(config.DefaultConfig())
	defer ts.Close()

	status, _ := postRawLogin(t, ts.URL, gzipBytes(t, loginBodyWithUsernameSize(1024)), true)

	assert.Equal(t, http.StatusOK, status)
}

func newLocalLoginTestServerURL(t *testing.T) string {
	t.Helper()

	cfg := config.DefaultConfig()
	cfg.SetDir(t.TempDir())
	cfg.AuthLocalUsers.Enabled = true

	ts, _ := getNewTestServerAndClient(cfg)
	t.Cleanup(ts.Close)

	return ts.URL
}

func TestLocalUserLoginRejectsOverlongUsernameAndBoundsTheLog(t *testing.T) {
	url := newLocalLoginTestServerURL(t)
	hook := logtest.NewGlobal()
	defer hook.Reset()

	status, body := postRawLogin(t, url, loginBodyWithUsernameSize(64<<10), false)

	assert.NotEqual(t, http.StatusOK, status)
	assert.Equal(t, "invalid_argument", connectErrorCode(t, body))

	for _, entry := range hook.AllEntries() {
		if username, ok := entry.Data["username"].(string); ok {
			assert.LessOrEqual(t, len(username), 256, "logged username must be bounded: %q", entry.Message)
		}
	}
}

func TestLocalUserLoginLogsUsernameWithControlCharactersEscaped(t *testing.T) {
	url := newLocalLoginTestServerURL(t)
	hook := logtest.NewGlobal()
	defer hook.Reset()

	status, _ := postRawLogin(t, url, []byte(`{"username":"bob\nlevel=info msg=forged","password":"x"}`), false)
	require.Equal(t, http.StatusOK, status)

	found := false
	for _, entry := range hook.AllEntries() {
		if username, ok := entry.Data["username"].(string); ok {
			found = true
			assert.NotContains(t, username, "\n")
			assert.Contains(t, username, `bob\nlevel=info`)
		}
	}
	assert.True(t, found, "expected a log entry with the username field")
}

func TestUsernameForLogTruncates(t *testing.T) {
	got := usernameForLog(strings.Repeat("é", 1000))

	assert.Equal(t, strings.Repeat("é", maxLoggedUsernameRunes)+"...", got)
	assert.Equal(t, "alice", usernameForLog("alice"))
}
