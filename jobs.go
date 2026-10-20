package engine

import (
	"context"
	"fmt"
	"net/url"
	"reflect"
	"sync"
)

func terminal(s string) bool { return s == "completed" || s == "failed" || s == "cancelled" }

type Artifact struct {
	Name      string
	MediaType string
	Bytes     []byte
}
type Outcome struct {
	Result    []byte
	MediaType string
	Artifacts []Artifact
	Progress  object
}
type Job struct {
	ID, Engine, Base string
	mu               sync.Mutex
	snapshot         object
	result           *Outcome
	cancelMessage    string
	ctx              context.Context
	cancel           context.CancelFunc
	done             chan struct{}
}

func NewJob(id, engine string, progress any) *Job {
	t := now()
	base := "/v1/calculations/" + id
	ctx, cancel := context.WithCancel(context.Background())
	return &Job{ID: id, Engine: engine, Base: base, ctx: ctx, cancel: cancel, done: make(chan struct{}), snapshot: object{"id": id, "engine": engine, "state": "running", "sequence": uint64(1), "created_at": t, "updated_at": t, "progress": clone(obj(progress)), "links": object{"status": base, "events": base + "/events", "results": base + "/results"}}}
}
func (j *Job) Snapshot() object { j.mu.Lock(); defer j.mu.Unlock(); return clone(j.snapshot) }
func (j *Job) State() string    { j.mu.Lock(); defer j.mu.Unlock(); return str(j.snapshot["state"]) }
func (j *Job) publish() {
	j.snapshot["sequence"] = uintOf(j.snapshot["sequence"]) + 1
	j.snapshot["updated_at"] = now()
}
func (j *Job) Progress(p any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if str(j.snapshot["state"]) != "running" || j.ctx.Err() != nil || p == nil || reflect.DeepEqual(j.snapshot["progress"], p) {
		return
	}
	j.snapshot["progress"] = clone(obj(p))
	j.publish()
}
func (j *Job) Cancel(message string) object {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !terminal(str(j.snapshot["state"])) && j.ctx.Err() == nil {
		j.cancelMessage = message
		obj(j.snapshot["progress"])["phase"] = "cancelling"
		j.cancel()
		j.publish()
	}
	return clone(j.snapshot)
}
func (j *Job) Finish(out *Outcome, d *Diagnostic) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if terminal(str(j.snapshot["state"])) {
		return
	}
	if j.ctx.Err() != nil {
		d = diag("cancelled", j.cancelMessage)
	}
	if d != nil {
		state := "failed"
		if d.Code == "cancelled" {
			state = "cancelled"
		}
		j.snapshot["state"] = state
		obj(j.snapshot["progress"])["phase"] = state
		j.snapshot["error"] = d
	} else {
		j.result = out
		artifacts := []object{}
		for _, a := range out.Artifacts {
			artifacts = append(artifacts, object{"name": a.Name, "href": j.Base + "/artifacts/" + url.PathEscape(a.Name), "media_type": a.MediaType, "bytes": len(a.Bytes)})
		}
		j.snapshot["artifacts"] = artifacts
		if out.Progress != nil {
			j.snapshot["progress"] = clone(out.Progress)
		} else {
			obj(j.snapshot["progress"])["percent"] = 100
			obj(j.snapshot["progress"])["phase"] = "completed"
		}
		j.snapshot["state"] = "completed"
	}
	j.snapshot["finished_at"] = now()
	j.publish()
	close(j.done)
}
func (j *Job) Result() *Outcome { j.mu.Lock(); defer j.mu.Unlock(); return j.result }

type Jobs struct {
	mu              sync.Mutex
	jobs            map[string]*Job
	order           []string
	active, pending int
	stopping        bool
}

func NewJobs() *Jobs { return &Jobs{jobs: map[string]*Job{}} }
func (j *Jobs) Reserve(l Limits) (func(), *Diagnostic) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.stopping {
		return nil, diag("shutting_down", "Service is shutting down.")
	}
	if j.active >= l.MaxActiveJobs {
		return nil, diag("job_capacity", "All calculation slots are active. Retry after work finishes.")
	}
	for len(j.jobs)+j.pending >= l.MaxRetainedJobs {
		i := -1
		for n, id := range j.order {
			if terminal(j.jobs[id].State()) {
				i = n
				break
			}
		}
		if i < 0 {
			return nil, diag("job_capacity", "All retained calculation slots are active.")
		}
		delete(j.jobs, j.order[i])
		j.order = append(j.order[:i], j.order[i+1:]...)
	}
	j.active++
	j.pending++
	var once sync.Once
	return func() { once.Do(func() { j.mu.Lock(); j.active--; j.mu.Unlock() }) }, nil
}
func (j *Jobs) Insert(job *Job) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.pending--
	j.jobs[job.ID] = job
	j.order = append(j.order, job.ID)
	if j.stopping {
		job.Cancel("Service is shutting down.")
	}
}
func (j *Jobs) Reject()             { j.mu.Lock(); defer j.mu.Unlock(); j.pending-- }
func (j *Jobs) Find(id string) *Job { j.mu.Lock(); defer j.mu.Unlock(); return j.jobs[id] }
func (j *Jobs) List() []*Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]*Job, 0, len(j.order))
	for n := len(j.order) - 1; n >= 0; n-- {
		out = append(out, j.jobs[j.order[n]])
	}
	return out
}
func (j *Jobs) Stopping() bool { j.mu.Lock(); defer j.mu.Unlock(); return j.stopping }
func (j *Jobs) Shutdown() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.stopping = true
	for _, job := range j.jobs {
		job.Cancel("Service is shutting down.")
	}
}
func follow(job *Job, call *Call, artifacts []Artifact) (*Outcome, *Diagnostic) {
	cancelled := make(chan struct{})
	defer close(cancelled)
	go func() {
		select {
		case <-job.ctx.Done():
			call.Cancel()
		case <-cancelled:
		}
	}()
	for {
		f := call.Next(context.Background())
		switch str(f.Header["event"]) {
		case "progress":
			job.Progress(f.Header["progress"])
		case "artifact":
			name := str(f.Header["name"])
			if name == "" {
				name = "artifact"
			}
			media := str(f.Header["media_type"])
			if media == "" {
				media = "application/octet-stream"
			}
			artifacts = append(artifacts, Artifact{name, media, f.Payload})
		}
		if f.Final() {
			if d := f.Err(); d != nil {
				return nil, d
			}
			ok := obj(f.Header["ok"])
			media := str(ok["media_type"])
			if media == "" {
				media = "application/json"
			}
			p, _ := ok["progress"].(map[string]any)
			return &Outcome{f.Payload, media, artifacts, p}, nil
		}
	}
}
func (j *Job) String() string { return fmt.Sprintf("%s (%s)", j.ID, j.State()) }
