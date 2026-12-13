package httpservers

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"sync/atomic"

	log "github.com/sirupsen/logrus"

	"github.com/jamesread/golure/pkg/dirs"

	config "github.com/OliveTin/OliveTin/internal/config"
)

type webUIServer struct {
	cfg *config.Config

	webuiDir string
}

// customThemeCss caches the theme CSS. It is nil until the theme has been
// read once. /theme.css is requested concurrently, so it is an atomic pointer.
var customThemeCss atomic.Pointer[[]byte]

func NewWebUIServer(cfg *config.Config) *webUIServer {
	s := &webUIServer{
		cfg: cfg,
	}

	s.webuiDir = s.findWebuiDir()
	s.setupCustomWebuiDir()

	return s
}

// Web UI files keep their names between releases, and some replacement UIs
// (webUIDir) do not hash their asset names at all. Without Cache-Control,
// browsers cache responses that only carry Last-Modified heuristically, and
// can keep an old UI after an upgrade. no-cache makes them revalidate every
// time; unchanged files still come back as a cheap 304 (see webui_etag.go).
const webuiCacheControl = "no-cache"

func (s *webUIServer) handleWebui(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", webuiCacheControl)

	// http.Dir rejects path traversal; do not Join raw URL paths into ServeFile.
	root := http.Dir(s.webuiDir)

	log.Tracef("Serving webui from %s for %s", s.webuiDir, r.URL.Path)
	serveFileWithContentETag(w, r, root, webuiFileName(r.URL.Path), http.FileServer(root))
}

// Mangle requests for any path like /logs or /config to load the webui index.html
func webuiFileName(urlPath string) string {
	if path.Ext(urlPath) == "" {
		return "/index.html"
	}

	return urlPath
}

func (s *webUIServer) findWebuiDir() string {
	directoriesToSearch := []string{
		s.cfg.WebUIDir,
		"../frontend/dist/",
		"../webui/",
		"../frontend/",
		"/usr/share/OliveTin/frontend/",
		"/usr/share/OliveTin/webui/",
		"/var/www/OliveTin/",
		"/var/www/olivetin/",
		"/etc/OliveTin/frontend/",
	}

	dir, err := dirs.GetFirstExistingDirectory("webui", directoriesToSearch)

	if err != nil {
		log.Warnf("Did not find the webui directory, you will probably get 404 errors.")

		return "./webui" // Should not exist
	}

	log.Infof("Using webui directory: %s", dir)

	return dir
}

func (s *webUIServer) findCustomWebuiDir() string {
	dir := path.Join(s.cfg.GetDir(), "custom-webui")

	return dir
}

func (s *webUIServer) setupCustomWebuiDir() {
	dir := s.findCustomWebuiDir()

	err := os.MkdirAll(path.Join(dir, "themes/"), 0o750)

	if err != nil {
		log.Warnf("Could not create themes directory: %v", err)
	}
}

func shouldReloadThemeCss() bool {
	return customThemeCss.Load() == nil
}

// Files under custom-webui come from themes and other content that operators
// download, so they are read through an os.Root. Symlinks that stay inside
// custom-webui keep working, but anything that resolves outside it is refused.
func (s *webUIServer) openCustomWebuiRoot() (*os.Root, error) {
	return os.OpenRoot(s.findCustomWebuiDir())
}

func closeCustomWebuiRoot(root *os.Root) {
	if err := root.Close(); err != nil {
		log.Warnf("Could not close custom-webui directory: %v", err)
	}
}

// A path that escapes custom-webui is answered like a missing file, so that
// requests cannot tell the two apart.
type customWebuiFS struct {
	fsys fs.FS
}

func (c customWebuiFS) Open(name string) (fs.File, error) {
	file, err := c.fsys.Open(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Debugf("Refusing to serve custom-webui file %q: %v", name, err)
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}

	return file, err
}

func (s *webUIServer) loadThemeCss() []byte {
	root, err := s.openCustomWebuiRoot()
	if err != nil {
		log.Warnf("Could not open custom-webui directory: %v", err)
		return nil
	}
	defer closeCustomWebuiRoot(root)

	themeCssFilename := path.Join("themes", s.cfg.ThemeName, "theme.css")

	css, err := root.ReadFile(themeCssFilename)
	if err != nil {
		log.Tracef("Theme CSS file not read: %s: %v", themeCssFilename, err)
		return nil
	}

	return css
}

func (s *webUIServer) generateThemeCss(w http.ResponseWriter, r *http.Request) {
	if shouldReloadThemeCss() || s.cfg.ThemeCacheDisabled {
		css := s.loadThemeCss()
		customThemeCss.Store(&css)
	}

	w.Header().Add("Content-Type", "text/css")
	w.Header().Set("Cache-Control", webuiCacheControl)
	_, err := w.Write(*customThemeCss.Load())
	if err != nil {
		log.WithFields(log.Fields{
			"error": err,
		}).Warnf("Failed to write theme CSS")
	}
}

func (s *webUIServer) handleCustomWebui() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", webuiCacheControl)

		root, err := s.openCustomWebuiRoot()
		if err != nil {
			log.Warnf("Could not open custom-webui directory: %v", err)
			http.NotFound(w, r)
			return
		}
		defer closeCustomWebuiRoot(root)

		files := http.FS(customWebuiFS{fsys: root.FS()})
		fileServer := http.StripPrefix("/custom-webui/", http.FileServer(files))
		name := "/" + strings.TrimPrefix(r.URL.Path, "/custom-webui/")
		serveFileWithContentETag(w, r, files, name, fileServer)
	})
}
