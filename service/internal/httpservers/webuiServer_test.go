package httpservers

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/OliveTin/OliveTin/internal/config"
)

func TestHandleWebuiSetsCacheControl(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "app.js"), []byte("// app"), 0o600))

	s := &webUIServer{webuiDir: dir}

	for _, p := range []string{"/", "/app.js", "/logs"} {
		rec := httptest.NewRecorder()
		s.handleWebui(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, p, nil))

		assert.Equal(t, http.StatusOK, rec.Code, p)
		assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"), p)
		assert.NotEmpty(t, rec.Header().Get("ETag"), p)
		assert.Empty(t, rec.Header().Get("Last-Modified"), p)
	}
}

func getWithHeader(t *testing.T, handler http.Handler, urlPath string, header string, value string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, urlPath, nil)
	if header != "" {
		req.Header.Set(header, value)
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	return rec
}

func newCustomWebuiTestServer(t *testing.T) (*webUIServer, string) {
	t.Helper()

	configDir := t.TempDir()
	themeDir := filepath.Join(configDir, "custom-webui", "themes", "example")
	require.NoError(t, os.MkdirAll(themeDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(themeDir, "theme.css"), []byte("body {}"), 0o600))

	outsideFile := filepath.Join(configDir, "config.yaml")
	require.NoError(t, os.WriteFile(outsideFile, []byte("secret: value"), 0o600))

	require.NoError(t, os.Symlink(outsideFile, filepath.Join(themeDir, "absolute-escape")))
	require.NoError(t, os.Symlink("../../../config.yaml", filepath.Join(themeDir, "relative-escape")))
	require.NoError(t, os.Symlink("theme.css", filepath.Join(themeDir, "inside-link.css")))

	cfg := config.DefaultConfig()
	cfg.SetDir(configDir)
	cfg.ThemeName = "example"
	cfg.ThemeCacheDisabled = true

	return &webUIServer{cfg: cfg}, themeDir
}

func getCustomWebui(t *testing.T, s *webUIServer, urlPath string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	s.handleCustomWebui().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, urlPath, nil))

	return rec
}

func writeFileWithModTime(t *testing.T, filename string, content string, modTime time.Time) {
	t.Helper()

	require.NoError(t, os.WriteFile(filename, []byte(content), 0o600))
	require.NoError(t, os.Chtimes(filename, modTime, modTime))
}

func TestHandleWebuiRevalidatesByContent(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	appFile := filepath.Join(dir, "app.js")
	modTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	writeFileWithModTime(t, appFile, "// old app", modTime)

	s := &webUIServer{webuiDir: dir}
	handler := http.HandlerFunc(s.handleWebui)

	first := getWithHeader(t, handler, "/app.js", "", "")
	require.Equal(t, http.StatusOK, first.Code)
	oldETag := first.Header().Get("ETag")

	unchanged := getWithHeader(t, handler, "/app.js", "If-None-Match", oldETag)
	assert.Equal(t, http.StatusNotModified, unchanged.Code)

	writeFileWithModTime(t, appFile, "// new app", modTime.Add(-time.Hour))

	replaced := getWithHeader(t, handler, "/app.js", "If-None-Match", oldETag)
	assert.Equal(t, http.StatusOK, replaced.Code)
	assert.Equal(t, "// new app", replaced.Body.String())
	assert.NotEqual(t, oldETag, replaced.Header().Get("ETag"))

	legacy := getWithHeader(t, handler, "/app.js", "If-Modified-Since", modTime.Format(http.TimeFormat))
	assert.Equal(t, http.StatusOK, legacy.Code)
	assert.Equal(t, "// new app", legacy.Body.String())
}

func TestHandleWebuiMissingFile(t *testing.T) {
	t.Parallel()

	s := &webUIServer{webuiDir: t.TempDir()}

	rec := getWithHeader(t, http.HandlerFunc(s.handleWebui), "/missing.js", "", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestHandleCustomWebuiRevalidatesByContent(t *testing.T) {
	t.Parallel()

	configDir := t.TempDir()
	iconsDir := filepath.Join(configDir, "custom-webui", "icons")
	require.NoError(t, os.MkdirAll(iconsDir, 0o750))

	iconFile := filepath.Join(iconsDir, "open.svg")
	modTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	writeFileWithModTime(t, iconFile, "<svg>old</svg>", modTime)

	cfg := config.DefaultConfig()
	cfg.SetDir(configDir)
	handler := (&webUIServer{cfg: cfg}).handleCustomWebui()

	first := getWithHeader(t, handler, "/custom-webui/icons/open.svg", "", "")
	require.Equal(t, http.StatusOK, first.Code)
	assert.Equal(t, "no-cache", first.Header().Get("Cache-Control"))
	assert.Empty(t, first.Header().Get("Last-Modified"))

	writeFileWithModTime(t, iconFile, "<svg>new</svg>", modTime)

	replaced := getWithHeader(t, handler, "/custom-webui/icons/open.svg", "If-None-Match", first.Header().Get("ETag"))
	assert.Equal(t, http.StatusOK, replaced.Code)
	assert.Equal(t, "<svg>new</svg>", replaced.Body.String())

	missing := getWithHeader(t, handler, "/custom-webui/icons/closed.svg", "", "")
	assert.Equal(t, http.StatusNotFound, missing.Code)
}

func TestCustomWebuiServesFilesInsideDirectory(t *testing.T) {
	t.Parallel()

	s, _ := newCustomWebuiTestServer(t)

	for _, urlPath := range []string{"/custom-webui/themes/example/theme.css", "/custom-webui/themes/example/inside-link.css"} {
		rec := getCustomWebui(t, s, urlPath)

		assert.Equal(t, http.StatusOK, rec.Code, urlPath)
		assert.Equal(t, "body {}", rec.Body.String(), urlPath)
		assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"), urlPath)
	}
}

func TestCustomWebuiRefusesSymlinksOutsideDirectory(t *testing.T) {
	t.Parallel()

	s, _ := newCustomWebuiTestServer(t)

	for _, urlPath := range []string{"/custom-webui/themes/example/absolute-escape", "/custom-webui/themes/example/relative-escape"} {
		rec := getCustomWebui(t, s, urlPath)

		assert.Equal(t, http.StatusNotFound, rec.Code, urlPath)
		assert.NotContains(t, rec.Body.String(), "secret", urlPath)
	}
}

func TestThemeCssRefusesSymlinkOutsideDirectory(t *testing.T) {
	t.Parallel()

	s, themeDir := newCustomWebuiTestServer(t)

	assert.Equal(t, []byte("body {}"), s.loadThemeCss())

	require.NoError(t, os.Remove(filepath.Join(themeDir, "theme.css")))
	require.NoError(t, os.Symlink(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(themeDir))), "config.yaml"), filepath.Join(themeDir, "theme.css")))

	assert.Nil(t, s.loadThemeCss())
}

func writeOutsideTheme(t *testing.T, themeDir string) string {
	t.Helper()

	configDir := filepath.Dir(filepath.Dir(filepath.Dir(themeDir)))
	outsideDir := filepath.Join(configDir, "outside")
	require.NoError(t, os.MkdirAll(outsideDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(outsideDir, "theme.css"), []byte("secret: value"), 0o600))

	return outsideDir
}

func TestCustomWebuiRefusesSymlinkedDirectoryOutsideDirectory(t *testing.T) {
	t.Parallel()

	s, themeDir := newCustomWebuiTestServer(t)
	outsideDir := writeOutsideTheme(t, themeDir)
	require.NoError(t, os.Symlink(outsideDir, filepath.Join(filepath.Dir(themeDir), "linked")))

	rec := getCustomWebui(t, s, "/custom-webui/themes/linked/theme.css")
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.NotContains(t, rec.Body.String(), "secret")

	s.cfg.ThemeName = "linked"
	assert.Nil(t, s.loadThemeCss())
}

func TestThemeCssRefusesThemeNameOutsideDirectory(t *testing.T) {
	t.Parallel()

	s, themeDir := newCustomWebuiTestServer(t)
	writeOutsideTheme(t, themeDir)

	s.cfg.ThemeName = "../../outside"
	assert.Nil(t, s.loadThemeCss())
}

// TestThemeCssConcurrentRequests is meant to be run with -race: /theme.css
// can be requested by many browsers at once.
func TestThemeCssConcurrentRequests(t *testing.T) {
	s, _ := newCustomWebuiTestServer(t)
	s.cfg.ThemeCacheDisabled = true

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 20 {
				rec := httptest.NewRecorder()
				s.generateThemeCss(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/theme.css", nil))
				assert.Equal(t, "body {}", rec.Body.String())
			}
		})
	}
	wg.Wait()
}
