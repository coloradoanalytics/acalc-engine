package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const eventInterval = 500 * time.Millisecond

func jsonResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func errorResponse(w http.ResponseWriter, status int, d *Diagnostic) {
	if d.Code == "job_capacity" {
		w.Header().Set("Retry-After", "1")
	}
	jsonResponse(w, status, object{"error": d})
}
func remoteOf(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return "unknown"
	}
	return host
}

type clientIdentity struct{ Name, Remote string }
type clientKey struct{}

func (a *App) authorize(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r.WithContext(context.WithValue(r.Context(), clientKey{}, clientIdentity{"local QGIS", remoteOf(r)})))
	}
}
func (a *App) API() http.Handler {
	m := http.NewServeMux()
	client := func(pattern string, h http.HandlerFunc) { m.HandleFunc(pattern, a.authorize(h)) }
	m.HandleFunc("GET /healthz", a.health)
	client("GET /v1/engines", a.engineList)
	client("GET /v1/capabilities", a.capabilities)
	client("GET /v1/engines/{engine}/capabilities", a.capabilities)
	client("POST /v1/calculations", a.create)
	client("POST /v1/engines/{engine}/calculations", a.create)
	client("GET /v1/calculations/{id}", a.jobStatus)
	client("DELETE /v1/calculations/{id}", a.cancelJob)
	client("GET /v1/calculations/{id}/results", a.results)
	client("GET /v1/calculations/{id}/artifacts/{name}", a.artifact)
	client("GET /v1/calculations/{id}/events", a.events)
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		errorResponse(w, 404, diag("not_found", "Unknown API route."))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header["Origin"]; ok {
			errorResponse(w, 403, diag("browser_origin_rejected", "Browser-origin access is unavailable."))
			return
		}
		m.ServeHTTP(w, r)
	})
}
func (a *App) health(w http.ResponseWriter, r *http.Request) {
	if a.Jobs.Stopping() {
		errorResponse(w, 503, diag("shutting_down", "Service is shutting down."))
		return
	}
	s := a.Settings.Get()
	engines := []object{}
	for _, e := range a.Engines() {
		st := e.Status()
		engines = append(engines, object{"name": e.Name, "state": st.State, "version": st.Hello["version"]})
	}
	body := object{"status": "ok", "service": "acalc-engine", "version": Version, "key_required": false, "role": "calculation", "accepts_farm_work": false, "edition": "community", "default_engine": s.DefaultEngine, "engines": engines}
	if e := a.Engine(s.DefaultEngine); e != nil {
		h := e.Status().Hello
		for _, key := range []string{"method", "atmosphere"} {
			if v, ok := h[key]; ok {
				body[key] = v
			}
		}
	}
	jsonResponse(w, 200, body)
}
func (a *App) engineList(w http.ResponseWriter, r *http.Request) {
	list := []object{}
	def := a.Settings.Get().DefaultEngine
	engines := a.Engines()
	a.warmEngineList(r.Context(), engines)
	for _, e := range engines {
		s := e.Status()
		h := s.Hello
		list = append(list, object{"name": e.Name, "default": e.Name == def, "enabled": e.Spec().Enabled, "state": s.State, "message": s.Message, "engine": h["engine"], "title": h["title"], "method": h["method"], "atmosphere": h["atmosphere"], "version": h["version"], "build_revision": h["build_revision"], "workers": h["workers"], "links": object{"capabilities": "/v1/engines/" + e.Name + "/capabilities", "calculations": "/v1/engines/" + e.Name + "/calculations"}})
	}
	jsonResponse(w, 200, object{"engines": list})
}

func (a *App) warmEngineList(ctx context.Context, engines []*Engine) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(a.ctx, cancel)
	defer stop()
	workers := make(chan struct{}, 4)
	var pending sync.WaitGroup
	defer pending.Wait()
	for _, e := range engines {
		if !e.Spec().Enabled {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case workers <- struct{}{}:
		}
		pending.Add(1)
		go func(e *Engine) {
			defer pending.Done()
			defer func() { <-workers }()
			_ = e.Warm(ctx)
		}(e)
	}
}
func (a *App) requestEngine(r *http.Request) *Engine {
	name := r.PathValue("engine")
	if name == "" {
		name = a.Settings.Get().DefaultEngine
	}
	return a.Engine(name)
}
func unknownEngine(w http.ResponseWriter) {
	errorResponse(w, 404, diag("not_found", "No such engine is configured."))
}
func (a *App) capabilities(w http.ResponseWriter, r *http.Request) {
	e := a.requestEngine(r)
	if e == nil {
		unknownEngine(w)
		return
	}
	if d := e.Warm(r.Context()); d != nil {
		errorResponse(w, 503, d)
		return
	}
	v, ok := e.Status().Capabilities.(map[string]any)
	if !ok {
		errorResponse(w, 500, diag("internal_error", "The engine gave no capabilities."))
		return
	}
	l := a.Settings.Get().Limits
	v["transport"] = object{"max_request_bytes": l.MaxRequestBytes, "max_retained_jobs": l.MaxRetainedJobs, "max_active_jobs": l.MaxActiveJobs, "event_interval_ms": 500, "job_persistence": "memory_only", "event_replay": false, "artifacts": "retained and evicted with their job", "service": "acalc-engine", "service_version": Version, "engine": e.Name}
	jsonResponse(w, 200, v)
}
func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	b, err := io.ReadAll(r.Body)
	if err != nil {
		errorResponse(w, 413, diag("request_too_large", "Request exceeds max_request_bytes."))
		return nil, false
	}
	return b, true
}
func (a *App) create(w http.ResponseWriter, r *http.Request) {
	if !strings.EqualFold(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]), "application/json") {
		errorResponse(w, 415, diag("content_type", "Content-Type: application/json is required."))
		return
	}
	if a.Jobs.Stopping() {
		errorResponse(w, 503, diag("shutting_down", "Service is shutting down."))
		return
	}
	s := a.Settings.Get()
	body, ok := readBody(w, r, s.Limits.MaxRequestBytes)
	if !ok {
		return
	}
	e := a.requestEngine(r)
	if e == nil {
		unknownEngine(w)
		return
	}
	release, d := a.Jobs.Reserve(s.Limits)
	if d != nil {
		errorResponse(w, 503, d)
		return
	}
	accepted := false
	defer func() {
		if !accepted {
			a.Jobs.Reject()
			release()
		}
	}()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(a.ctx, cancel)
	defer stop()
	if d = e.Warm(ctx); d != nil {
		errorResponse(w, 503, d)
		return
	}
	id := newID()
	c, d := e.Call(ctx, object{"op": "calculate", "artifact_base": "/v1/calculations/" + id + "/artifacts/"}, body)
	if d != nil {
		errorResponse(w, 503, d)
		return
	}
	owned := false
	defer func() {
		if !owned {
			c.Close()
		}
	}()
	client := r.Context().Value(clientKey{}).(clientIdentity)
	record := Record{ID: id, Kind: "calculation", Engine: e.Name, Client: client.Name, Remote: client.Remote, ReceivedAt: now(), State: "running", Mode: "local", RequestBytes: uint64(len(body))}
	first := c.Next(ctx)
	if str(first.Header["event"]) != "accepted" {
		d = first.Err()
		if d == nil {
			d = diag("internal_error", "The engine did not accept the request.")
		}
		status := 422
		switch d.Code {
		case "invalid_json":
			status = 400
		case "internal_error":
			status = 500
		case "engine_stopped", "engine_unavailable":
			status = 503
		}
		record.ID = "rejected-" + id
		a.History.Rejected(record, d)
		errorResponse(w, status, d)
		return
	}
	job := NewJob(id, e.Name, first.Header["progress"])
	a.Jobs.Insert(job)
	accepted = true
	owned = true
	a.History.Accepted(record)
	started := time.Now()
	a.drivers.Add(1)
	go func() {
		defer a.drivers.Done()
		defer c.Close()
		var out *Outcome
		var d *Diagnostic
		out, d = follow(job, c, nil)
		release()
		job.Finish(out, d)
		snapshot := job.Snapshot()
		a.History.Finished(id, func(rec *Record) {
			rec.State = str(snapshot["state"])
			secs := time.Since(started).Seconds()
			rec.Seconds = &secs
			if out := job.Result(); out != nil && len(out.Result) > 0 {
				n := uint64(len(out.Result))
				rec.ResultBytes = &n
			}
			if v, ok := snapshot["error"]; ok {
				b, _ := json.Marshal(v)
				_ = json.Unmarshal(b, &rec.Error)
			}
		})
	}()
	w.Header().Set("Location", job.Base)
	jsonResponse(w, 202, job.Snapshot())
}
func (a *App) findJob(w http.ResponseWriter, r *http.Request) *Job {
	j := a.Jobs.Find(r.PathValue("id"))
	if j == nil {
		errorResponse(w, 404, diag("not_found", "Calculation is unknown, evicted or from a previous service instance."))
	}
	return j
}
func (a *App) jobStatus(w http.ResponseWriter, r *http.Request) {
	if j := a.findJob(w, r); j != nil {
		jsonResponse(w, 200, j.Snapshot())
	}
}
func (a *App) cancelJob(w http.ResponseWriter, r *http.Request) {
	if j := a.findJob(w, r); j != nil {
		jsonResponse(w, 200, j.Cancel("Calculation cancelled by client."))
	}
}
func unavailableResult(w http.ResponseWriter) {
	errorResponse(w, 409, diag("results_unavailable", "Results are available only for completed calculations."))
}
func (a *App) results(w http.ResponseWriter, r *http.Request) {
	j := a.findJob(w, r)
	if j == nil {
		return
	}
	out := j.Result()
	if out == nil {
		unavailableResult(w)
		return
	}
	w.Header().Set("Content-Type", out.MediaType)
	_, _ = w.Write(out.Result)
}
func (a *App) artifact(w http.ResponseWriter, r *http.Request) {
	j := a.findJob(w, r)
	if j == nil {
		return
	}
	out := j.Result()
	if out == nil {
		unavailableResult(w)
		return
	}
	name := r.PathValue("name")
	for _, a := range out.Artifacts {
		if a.Name == name {
			w.Header().Set("Content-Type", a.MediaType)
			safe := strings.NewReplacer("\"", "_", "\\", "_", "\r", "_", "\n", "_").Replace(name)
			w.Header().Set("Content-Disposition", "attachment; filename=\""+safe+"\"")
			_, _ = w.Write(a.Bytes)
			return
		}
	}
	errorResponse(w, 404, diag("not_found", "This calculation has no artifact with that name."))
}
func (a *App) events(w http.ResponseWriter, r *http.Request) {
	j := a.findJob(w, r)
	if j == nil {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	ticker := time.NewTicker(eventInterval)
	defer ticker.Stop()
	for {
		s := j.Snapshot()
		state := str(s["state"])
		event := "progress"
		if terminal(state) {
			event = state
		}
		b, _ := json.Marshal(s)
		_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", uintOf(s["sequence"]), event, b); err != nil {
			return
		}
		if controller.Flush() != nil {
			return
		}
		if terminal(state) {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-j.done:
		case <-ticker.C:
		}
	}
}
