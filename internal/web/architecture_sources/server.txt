// Package web serves the panel (the Windows counterpart of the LuCI app) on 127.0.0.1 and its
// JSON API. Access needs the token stored in an admin-only file; the launcher passes it once and
// the browser keeps it as an HttpOnly SameSite=Strict cookie.
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/byetube"
)

//go:embed ui
var uiFS embed.FS

func tokenPath() string { return app.P("state", "token") }

// Token returns (creating if needed) the panel access token. HOST
// callers only: Token mints a fresh token when the file cannot be
// read — the right move for the host that owns the file, and a trap
// for everyone else (see StoredToken).
var (
	tokenMu     sync.Mutex
	mintedToken string // kept when persisting fails, so the cookie stays valid for this process
)

func Token() string {
	tokenMu.Lock()
	defer tokenMu.Unlock()
	t := strings.TrimSpace(app.ReadText(tokenPath()))
	if len(t) >= 32 {
		mintedToken = ""
		return t
	}
	if mintedToken != "" {
		return mintedToken
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	t = hex.EncodeToString(b)
	if err := app.WriteText(tokenPath(), t); err != nil {
		mintedToken = t
	}
	return t
}

// StoredToken returns the persisted panel token WITHOUT creating one:
// ok is false when the file is missing, implausible, or UNREADABLE —
// the state ACL (Administrators + SYSTEM) keeps it from every
// non-elevated process by design. Unelevated callers (the launcher
// stub, the tray companion) must use it to decide whether they may
// build a login URL at all: Token() would hand them a random token
// that was never persisted, and the panel would answer «Неверный
// токен» — the 2026-12-04 episode, root-caused in the 1.3.7 hunt: a
// clean self-update never rotates the token (the update swaps only
// the exe, Token() is unchanged since 1.2.0); the dead-end page came
// from a token fabricated by a process that could not read the file.
func StoredToken() (string, bool) {
	t := strings.TrimSpace(app.ReadText(tokenPath()))
	if len(t) < 32 {
		return "", false
	}
	return t, true
}

// PanelURL is the URL an unelevated caller may open: the login URL
// when the stored token is readable by this process, the bare panel
// address otherwise. The browser's zm_token cookie (MaxAge a year,
// set by every successful login) authenticates the bare address; a
// browser without the cookie lands on the panel's own explanation
// page — never on the «Неверный токен» dead end.
func PanelURL() string {
	if t, ok := StoredToken(); ok {
		return BaseURL() + "/login?t=" + t
	}
	return BaseURL() + "/"
}

func Port() int { return app.S().Port }

func BaseURL() string { return fmt.Sprintf("http://127.0.0.1:%d", Port()) }

// LoginURL is what the launcher opens: it sets the cookie and redirects to the panel.
func LoginURL() string { return BaseURL() + "/login?t=" + Token() }

type handler func(ctx context.Context, a Args) (any, error)

var routes = map[string]handler{}

func reg(name string, h handler) { routes[name] = h }

// Args is the decoded JSON body of an API call.
type Args map[string]any

func (a Args) S(k string) string {
	switch v := a[k].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

func (a Args) B(k string) bool {
	switch v := a[k].(type) {
	case bool:
		return v
	case string:
		return v == "1" || v == "true" || v == "on"
	case float64:
		return v != 0
	}
	return false
}

func (a Args) I(k string) int { n, _ := strconv.Atoi(a.S(k)); return n }

// Into decodes a nested object argument into a struct.
func (a Args) Into(k string, v any) error {
	b, err := json.Marshal(a[k])
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func hostOK(r *http.Request) bool {
	h := r.Host
	p := strconv.Itoa(Port())
	return h == "127.0.0.1:"+p || h == "localhost:"+p || h == "[::1]:"+p
}

func authed(r *http.Request) bool {
	c, err := r.Cookie("zm_token")
	if err != nil || len(c.Value) < 32 {
		return false
	}
	tok := Token()
	return len(tok) >= 32 && subtle.ConstantTimeCompare([]byte(c.Value), []byte(tok)) == 1
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func Handler() http.Handler {
	registerAll()
	mux := http.NewServeMux()
	sub, _ := fs.Sub(uiFS, "ui")
	static := http.FileServer(http.FS(sub))
	mux.HandleFunc("/app-icon/", serveAppIcon)
	mux.HandleFunc("/appearance-font/", serveCustomFont)

	mux.HandleFunc("/byetube.pac", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ns-proxy-autoconfig")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = io.WriteString(w, byetube.PAC())
	})
	mux.HandleFunc("/skin/", func(w http.ResponseWriter, r *http.Request) {
		if !authed(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		skinHandler(w, r)
	})
	mux.HandleFunc("/startup-background", func(w http.ResponseWriter, r *http.Request) {
		if !authed(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		app.AppearanceMu.Lock()
		defer app.AppearanceMu.Unlock()
		serveStartupImage(w, r)
	})
	mux.HandleFunc("/appearance-background", func(w http.ResponseWriter, r *http.Request) {
		if !authed(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		app.AppearanceMu.Lock()
		mediaExt := app.S().ThemePalette.Media
		mime, ok := map[string]string{"png": "image/png", "jpg": "image/jpeg", "gif": "image/gif", "webp": "image/webp", "mp4": "video/mp4", "webm": "video/webm"}[mediaExt]
		// Copy the bounded file before serving a potentially slow range request.
		// Status polling and appearance writes also need AppearanceMu.
		var data []byte
		if ok {
			data, _ = regularFile(app.P("state", "appearance", "background."+mediaExt))
		}
		app.AppearanceMu.Unlock()
		if len(data) > 0 {
			w.Header().Set("Content-Type", mime)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeContent(w, r, "background."+mediaExt, time.Time{}, bytes.NewReader(data))
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		t := r.URL.Query().Get("t")
		tok := Token()
		if len(tok) < 32 || subtle.ConstantTimeCompare([]byte(t), []byte(tok)) != 1 {
			// A wrong t in an already-authenticated browser is a stale
			// or fabricated link (an unelevated caller's PanelURL cannot
			// read the token file), not an attack: the valid cookie
			// wins and the user lands on the panel instead of the
			// dead-end error page (1.3.7).
			if authed(r) {
				next := r.URL.Query().Get("next")
				if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n") {
					next = "/"
				}
				http.Redirect(w, r, next, http.StatusFound)
				return
			}
			http.Error(w, "Неверный токен. Откройте панель ярлыком Zapret Manager.", http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "zm_token", Value: t, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 86400 * 365})
		next := r.URL.Query().Get("next")
		if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n") {
			next = "/"
		}
		http.Redirect(w, r, next, http.StatusFound)
	})
	mux.HandleFunc("/api/console_access_query", serveConsoleAccess)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("X-ZM") != "1" {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST + X-ZM"})
			return
		}
		if !authed(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "нет доступа — откройте панель ярлыком Zapret Manager", "auth": "1"})
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/api/")
		h, ok := routes[name]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "неизвестная команда " + name})
			return
		}
		args := Args{}
		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request too large"})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request body"})
			return
		}
		if len(body) > 0 {
			if err := json.Unmarshal(body, &args); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "неверный JSON"})
				return
			}
		}
		ctx := r.Context()
		unlock := lockRoute(name)
		res, err := safeCall(ctx, h, args)
		unlock()
		if err != nil {
			app.Logf("api %s: %v", name, err)
			var conflict *AppearanceConflict
			if errors.As(err, &conflict) {
				writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "conflict": appearanceMap(conflict.Current)})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"error": err.Error()})
			return
		}
		noteEvent(name, args, res) // events journal for the dashboard card (П11)
		if res == nil {
			res = map[string]bool{"ok": true}
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !authed(r) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><title>Zapret Manager</title><body style="font:15px system-ui;padding:40px;background:#0d1117;color:#e6edf3">
<h2>Zapret Manager</h2><p>Откройте панель ярлыком «Zapret Manager» на рабочем столе или командой <code>ZapretManager.exe open</code> — она передаст ключ доступа.</p>`)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			serveIndex(w)
			return
		}
		static.ServeHTTP(w, r)
	})
	return guard(mux)
}

// Polling/read routes stay parallel; every other route is serialized
// per name so a double submit or two tabs cannot run the same mutation
// concurrently (Web side of the Web/IPC conflict risk; IPC commands
// have their own actionMu and shared subsystem locks below).
var routeMu sync.Map // name -> *sync.Mutex

func lockRoute(name string) func() {
	switch name {
	case "status", "log_tail", "job_status", "jobs_running", "events", "monitor_snapshot":
		return func() {}
	}
	if strings.HasSuffix(name, "_status") || strings.HasSuffix(name, "_get") {
		return func() {}
	}
	m, _ := routeMu.LoadOrStore(name, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// guard blocks DNS-rebinding (foreign Host), recovers panics from any
// handler (not only API calls) and adds security headers.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				app.Logf("http panic %s: %v", r.URL.Path, rec)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		if !hostOK(r) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func safeCall(ctx context.Context, h handler, a Args) (res any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("внутренняя ошибка: %v", r)
		}
	}()
	return h(ctx, a)
}

// Serve listens on 127.0.0.1:<port> until ctx is cancelled.
func Serve(ctx context.Context) error {
	byetube.PACURL = func() string { return BaseURL() + "/byetube.pac" }
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", Port()))
	if err != nil {
		return fmt.Errorf("порт %d занят: %v", Port(), err)
	}
	srv := &http.Server{Handler: Handler(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 5 * time.Minute,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := srv.Shutdown(c); err != nil {
			app.Logf("panel shutdown grace expired, forcing close: %v", err)
			_ = srv.Close()
		}
	}()
	app.Logf("panel on %s", BaseURL())
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// serveIndex renders index.html with the saved theme already applied (no flash of the wrong skin).
func serveIndex(w http.ResponseWriter) {
	b, err := uiFS.ReadFile("ui/index.html")
	if err != nil {
		http.Error(w, "ui missing", http.StatusInternalServerError)
		return
	}
	s := app.S()
	id := app.NormalizeAppIcon(s.AppIcon)
	attr := indexThemeAttr(s.Theme) + ` data-app-icon="` + id + `"`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	html := strings.Replace(string(b), `<html lang="ru">`, `<html lang="ru"`+attr+`>`, 1)
	icon := "/app-icon/" + id + ".png"
	if id == app.DefaultAppIcon {
		icon += "?accent=%23e99b80"
	}
	html = strings.Replace(html, `id="startup-icon" src="/app-icon/classic.png?accent=%23e99b80"`, `id="startup-icon" src="`+icon+`"`, 1)
	html = strings.Replace(html, `id="appFavicon" rel="icon" href="`, `id="appFavicon" rel="icon" href="`+icon+`" data-fallback="`, 1)
	if currentStartupImageExtension() != "" {
		html = strings.Replace(html, "<!-- startup-wallpaper -->", `<img class="startup-wallpaper" alt="" src="/startup-background">`, 1)
	}
	_, _ = w.Write([]byte(html))
}

// Include an explicit marker for auto as well as light/dark. The browser
// bootstrap must not infer the persisted preference from localStorage.
func indexThemeAttr(t string) string {
	switch t {
	case "light", "dark", "auto":
		return ` data-theme="` + t + `"`
	case "ultrakill":
		return ` data-theme="dark" data-skin="ultrakill"`
	default:
		return ` data-theme="dark"`
	}
}
