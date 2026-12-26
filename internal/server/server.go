package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/ingest"
	"github.com/Crashmere/Kino/internal/media"
	"github.com/Crashmere/Kino/internal/store"
)

type Server struct {
	cfg    config.Config
	store  *store.Store
	ingest *ingest.Service
	hls    *media.HLSManager
	gpu    *media.GPUManager
	assets fs.FS
}

func NewHandler(cfg config.Config, st *store.Store, ing *ingest.Service, hls *media.HLSManager, gpu *media.GPUManager, assets fs.FS) http.Handler {
	s := &Server{
		cfg:    cfg,
		store:  st,
		ingest: ing,
		hls:    hls,
		gpu:    gpu,
		assets: assets,
	}

	apiMux := http.NewServeMux()
	s.registerCatalogRoutes(apiMux)
	s.registerImportRoutes(apiMux)
	s.registerPlaybackRoutes(apiMux)
	s.registerHighlightsDiaryOpsRoutes(apiMux)

	ingestMux := http.NewServeMux()
	s.registerIngestV1Routes(ingestMux)

	extMux := http.NewServeMux()
	s.registerExtV1Routes(extMux)

	prefix := strings.TrimSuffix(cfg.Prefix, "/")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[kino/http] panic on %s %s: %v", r.Method, r.URL.Path, rec)
				writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "服务端内部错误")
			}
		}()

		// Strip optional prefix so both /kino/... and direct /... work cleanly
		relPath := r.URL.Path
		if prefix != "" && (relPath == prefix || strings.HasPrefix(relPath, prefix+"/")) {
			relPath = strings.TrimPrefix(relPath, prefix)
			if relPath == "" {
				relPath = "/"
			}
		}

		// Health check
		if relPath == "/healthz" {
			s.handleHealthz(w, r)
			return
		}

		// Agent /ingest/v1/ namespace (dedicated Bearer Token auth)
		if strings.HasPrefix(relPath, "/ingest/v1/") {
			if !s.authorizeIngest(r) {
				writeJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "缺少或无效的导入专用 Bearer Token")
				return
			}
			r2 := cloneRequestWithPath(r, relPath)
			ingestMux.ServeHTTP(w, r2)
			return
		}

		// External player /ext/v1/ namespace (12h signed single-file token, GET/HEAD only)
		if strings.HasPrefix(relPath, "/ext/v1/") {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				writeJSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "外部直链仅支持 GET/HEAD")
				return
			}
			r2 := cloneRequestWithPath(r, relPath)
			extMux.ServeHTTP(w, r2)
			return
		}

		// Web /api/ namespace
		if strings.HasPrefix(relPath, "/api/") {
			if isMutatingMethod(r.Method) && !s.checkOrigin(r) {
				writeJSONError(w, http.StatusForbidden, "FORBIDDEN_ORIGIN", "请求 Origin 未获允许")
				return
			}
			r2 := cloneRequestWithPath(r, relPath)
			apiMux.ServeHTTP(w, r2)
			return
		}

		// Exact public icons, static assets & SPA fallback
		s.serveStaticOrSPA(w, r, relPath)
	})
}

func cloneRequestWithPath(r *http.Request, newPath string) *http.Request {
	r2 := r.Clone(r.Context())
	u := *r.URL
	u.Path = newPath
	r2.URL = &u
	return r2
}

func isMutatingMethod(m string) bool {
	return m == http.MethodPost || m == http.MethodPut || m == http.MethodPatch || m == http.MethodDelete
}

func (s *Server) checkOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	for _, allowed := range s.cfg.Origins {
		if strings.EqualFold(strings.TrimRight(allowed, "/"), strings.TrimRight(origin, "/")) {
			return true
		}
	}
	// Allow same-origin matching forwarded host/proto (handles nas LAN, vps:8443, ali, and localhost dev)
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto == "" {
		if r.TLS != nil {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	expected := proto + "://" + r.Host
	if strings.EqualFold(origin, expected) {
		return true
	}
	if strings.HasPrefix(origin, "http://127.0.0.1:") || strings.HasPrefix(origin, "http://localhost:") {
		return true
	}
	return false
}

func (s *Server) authorizeIngest(r *http.Request) bool {
	token := strings.TrimSpace(s.cfg.IngestToken)
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if token != "" {
		if !strings.HasPrefix(auth, "Bearer ") {
			return false
		}
		got := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		return subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
	}
	// When no token is configured yet, allow only direct nas loopback (no X-Forwarded-For).
	if r.Header.Get("X-Forwarded-For") != "" {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return host == "127.0.0.1" || host == "::1"
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"app":     "kino",
		"version": s.cfg.Version,
	})
}

func (s *Server) serveStaticOrSPA(w http.ResponseWriter, r *http.Request, relPath string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	clean := strings.TrimPrefix(path.Clean("/"+relPath), "/")
	if clean == "" {
		clean = "index.html"
	}

	// Exact MIME types for icons/manifest/wasm so GET and HEAD Content-Type always agree
	setStrictMime := func(name string) {
		switch strings.ToLower(path.Ext(name)) {
		case ".png":
			w.Header().Set("Content-Type", "image/png")
		case ".ico":
			w.Header().Set("Content-Type", "image/x-icon")
		case ".svg":
			w.Header().Set("Content-Type", "image/svg+xml")
		case ".json":
			if strings.HasSuffix(name, "manifest.json") {
				w.Header().Set("Content-Type", "application/manifest+json")
			} else {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
			}
		case ".wasm":
			w.Header().Set("Content-Type", "application/wasm")
		case ".js", ".mjs":
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		case ".css":
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		case ".woff2":
			w.Header().Set("Content-Type", "font/woff2")
		case ".html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		default:
			if mt := mime.TypeByExtension(path.Ext(name)); mt != "" {
				w.Header().Set("Content-Type", mt)
			}
		}
	}

	serveEmbedded := func(name string, cacheControl string) bool {
		f, err := s.assets.Open(name)
		if err != nil {
			return false
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || info.IsDir() {
			return false
		}
		data, err := io.ReadAll(f)
		if err != nil {
			return false
		}
		setStrictMime(name)
		if cacheControl != "" {
			w.Header().Set("Cache-Control", cacheControl)
		}
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
		return true
	}

	if clean != "index.html" {
		cc := "public, max-age=3600"
		if strings.HasPrefix(clean, "assets/") {
			cc = "public, max-age=31536000, immutable"
		}
		if serveEmbedded(clean, cc) {
			return
		}
		// Never fall back to HTML for missing static asset / icon requests
		if strings.Contains(path.Base(clean), ".") {
			http.NotFound(w, r)
			return
		}
	}

	if !serveEmbedded("index.html", "no-cache") {
		http.Error(w, "Kino frontend bundle missing", http.StatusServiceUnavailable)
	}
}

func detectGateway(r *http.Request) (label string, isPublic bool) {
	host := strings.ToLower(r.Host)
	if strings.Contains(host, ":8443") {
		return "vps:8443", true
	}
	if strings.HasPrefix(host, "127.0.0.1") || strings.HasPrefix(host, "localhost") ||
		strings.HasPrefix(host, "192.168.") || strings.HasPrefix(host, "10.") ||
		strings.HasSuffix(host, ".local") || strings.HasPrefix(host, "nas.") {
		return "nas LAN", false
	}
	if strings.Contains(host, "ali") {
		return "ali", true
	}
	// Treat external public domains as public gateway (cap default bitrate)
	return host, true
}

func requestBaseURL(r *http.Request, prefix string) string {
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto == "" {
		if r.TLS != nil {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	return proto + "://" + r.Host + strings.TrimSuffix(prefix, "/")
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	if err := dec.Decode(dst); err != nil {
		return store.ErrBadRequest("INVALID_JSON", "请求体 JSON 格式无效："+err.Error())
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

func handleErr(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	var ae *store.AppError
	if errors.As(err, &ae) {
		writeJSONError(w, ae.Status, ae.Code, ae.Message)
		return
	}
	log.Printf("[kino/api] error: %v", err)
	writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
}
