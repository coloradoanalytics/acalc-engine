package engine

import (
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The production UI is built by make build and needs no Node runtime.
//
//go:embed all:ui/build*
var uiFiles embed.FS

func adminJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (a *App) uiPassword() string {
	if a.Config.AdminPassword != "" {
		return a.Config.AdminPassword
	}
	if ip := net.ParseIP(a.Config.AdminHost); ip != nil && !ip.IsLoopback() {
		return "acalc"
	}
	return ""
}
func (a *App) uiSignature(value string) string {
	mac := hmac.New(sha256.New, []byte(a.uiSecret))
	_, _ = mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}
func (a *App) uiAuthorized(r *http.Request) bool {
	password := a.uiPassword()
	if password == "" {
		return true
	}
	// Preserve existing automation that uses HTTP Basic; the UI asks only for a password.
	if _, p, ok := r.BasicAuth(); ok && same(p, password) {
		return true
	}
	cookie, err := r.Cookie("acalc_session")
	if err != nil {
		return false
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 2 {
		return false
	}
	expires, err := strconv.ParseInt(parts[0], 10, 64)
	return err == nil && time.Now().Unix() < expires && same(parts[1], a.uiSignature("session:"+parts[0]+":"+password))
}

func (a *App) Admin() http.Handler {
	assets, _ := fs.Sub(uiFiles, "ui/build")
	files := http.FileServer(http.FS(assets))
	// Bound password guessing without retaining an unbounded map of client addresses.
	var loginMu sync.Mutex
	var attempts int
	var window time.Time
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if r.Method != "GET" && r.Method != "HEAD" && r.Method != "POST" {
			http.Error(w, "Method not allowed.", 405)
			return
		}
		authenticated := a.uiAuthorized(r)
		path := r.URL.Path
		if path == "/ui/session" && r.Method == "GET" {
			body := object{"authenticated": authenticated, "password_required": a.uiPassword() != ""}
			if authenticated {
				body["token"] = a.FormToken
			} else {
				body["login_token"] = a.uiSignature("login")
			}
			adminJSON(w, 200, body)
			return
		}
		if r.Method == "POST" {
			r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
			if err := r.ParseForm(); err != nil {
				http.Error(w, "Invalid form.", 400)
				return
			}
			if path == "/ui/login" {
				if !same(r.PostForm.Get("token"), a.uiSignature("login")) {
					http.Error(w, "Reload the login page and try again.", 403)
					return
				}
				loginMu.Lock()
				if time.Since(window) >= time.Minute {
					attempts = 0
					window = time.Now()
				}
				attempts++
				limited := attempts > 20
				loginMu.Unlock()
				if limited {
					w.Header().Set("Retry-After", "60")
					http.Error(w, "Too many attempts. Try again in a minute.", 429)
					return
				}
				if !same(r.PostForm.Get("password"), a.uiPassword()) {
					http.Error(w, "Incorrect password.", 401)
					return
				}
				expiry := strconv.FormatInt(time.Now().Add(12*time.Hour).Unix(), 10)
				http.SetCookie(w, &http.Cookie{Name: "acalc_session", Value: expiry + "." + a.uiSignature("session:"+expiry+":"+a.uiPassword()), Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: 12 * 60 * 60})
				adminJSON(w, 200, object{"token": a.FormToken})
				return
			}
		}
		// Only the application shell/assets and login bootstrap are public. No service
		// state or mutation can be read without a session when listening on a network.
		if r.Method == "POST" || strings.HasPrefix(path, "/ui/") {
			if !authenticated {
				http.Error(w, "Sign in to continue.", 401)
				return
			}
		}
		if r.Method == "POST" {
			if !same(r.PostForm.Get("token"), a.FormToken) {
				http.Error(w, "This form is out of date. Reload and try again.", 403)
				return
			}
			if path == "/ui/logout" {
				http.SetCookie(w, &http.Cookie{Name: "acalc_session", Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
				adminJSON(w, 200, object{"notice": "Signed out."})
				return
			}
			if strings.HasPrefix(path, "/ui/actions/") {
				r.URL.Path = strings.TrimPrefix(path, "/ui/actions")
			}
			a.adminPost(w, r)
			return
		}
		switch path {
		case "/ui/state":
			adminJSON(w, 200, a.uiState())
			return
		case "/ui/events":
			if r.Method != "GET" {
				http.Error(w, "Method not allowed.", 405)
				return
			}
			a.uiEvents(w, r)
			return
		}
		if strings.HasPrefix(path, "/ui/") {
			http.NotFound(w, r)
			return
		}
		if path == "/favicon.svg" || strings.HasPrefix(path, "/_app/") {
			files.ServeHTTP(w, r)
			return
		}
		parts := strings.Split(strings.Trim(path, "/"), "/")
		valid := path == "/" || path == "/engines" || path == "/requests" || (len(parts) == 2 && parts[0] == "requests")
		if !valid {
			http.NotFound(w, r)
			return
		}
		shell, err := fs.ReadFile(assets, "index.html")
		if err != nil {
			http.Error(w, "Build the interface with make build, then restart acalc-engine.", 503)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method != "HEAD" {
			_, _ = w.Write(shell)
		}
	})
}

func (a *App) uiState() object {
	engines := []object{}
	for _, e := range a.Engines() {
		engines = append(engines, object{"spec": e.Spec(), "status": e.Status(), "log": e.Log(), "found": e.found()})
	}
	jobs := []object{}
	active := 0
	for _, j := range a.Jobs.List() {
		snap := j.Snapshot()
		if !terminal(str(snap["state"])) {
			active++
		}
		jobs = append(jobs, snap)
	}
	return object{
		"version": Version, "edition": "community", "started_at": a.StartedAt, "updated_at": now(), "stopping": a.Jobs.Stopping(),
		"connection": object{"api_host": a.Config.APIHost, "api_port": a.Config.APIPort, "admin_host": a.Config.AdminHost, "admin_port": a.Config.AdminPort, "remote": false, "keys_required": false, "password_required": a.uiPassword() != "", "config_file": a.Config.Source, "settings_file": a.Settings.path, "addresses": a.uiAddresses()},
		"engines":    engines, "jobs": jobs, "active": active, "history": a.History.List(), "counters": a.History.Counters(),
	}
}
func (a *App) uiAddresses() []string {
	out := []string{}
	host := net.ParseIP(a.Config.APIHost)
	if host == nil {
		return out
	}
	if !host.IsUnspecified() {
		return append(out, "http://"+net.JoinHostPort(host.String(), strconv.Itoa(a.Config.APIPort)))
	}
	addresses, _ := net.InterfaceAddrs()
	for _, address := range addresses {
		ip, _, err := net.ParseCIDR(address.String())
		if err != nil || ip.IsLoopback() || !ip.IsGlobalUnicast() || ((host.To4() != nil) != (ip.To4() != nil)) {
			continue
		}
		out = append(out, "http://"+net.JoinHostPort(ip.String(), strconv.Itoa(a.Config.APIPort)))
	}
	return out
}
func (a *App) uiEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unavailable.", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if !a.uiAuthorized(r) {
			return
		}
		// A slow/disconnected browser must not hold a writer forever.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(10 * time.Second))
		data, err := json.Marshal(a.uiState())
		if err != nil {
			return
		}
		if _, err := fmt.Fprintf(w, "event: state\ndata: %s\n\n", data); err != nil {
			return
		}
		flusher.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-a.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
