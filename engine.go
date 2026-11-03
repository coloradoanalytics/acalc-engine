package engine

import (
	"bufio"
	"context"
	"fmt"
	"github.com/coan/acalc/engine/internal/protocol"
	"io"
	"log"
	"os/exec"
	"reflect"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// frameQueue decouples the pipe reader from each request. A slow consumer must
// never block replies to hello, cancellation, or another concurrent request.
type frameQueue struct {
	mu     sync.Mutex
	frames []Frame
	closed bool
	wake   chan struct{}
}

func newQueue() *frameQueue { return &frameQueue{wake: make(chan struct{}, 1)} }
func (q *frameQueue) push(f Frame) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false
	}
	q.frames = append(q.frames, f)
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return true
}
func (q *frameQueue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	select {
	case q.wake <- struct{}{}:
	default:
	}
}
func (q *frameQueue) next(ctx context.Context) (Frame, error) {
	for {
		q.mu.Lock()
		if len(q.frames) > 0 {
			f := q.frames[0]
			q.frames[0] = Frame{}
			q.frames = q.frames[1:]
			q.mu.Unlock()
			return f, nil
		}
		closed := q.closed
		q.mu.Unlock()
		if closed {
			return Frame{}, io.EOF
		}
		select {
		case <-ctx.Done():
			return Frame{}, ctx.Err()
		case <-q.wake:
		}
	}
}

type engineProcess struct {
	mu      sync.Mutex
	pending map[uint64]*frameQueue
	next    atomic.Uint64
	alive   atomic.Bool
	out     *frameQueue
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	once    sync.Once
	done    chan struct{}
}

func (p *engineProcess) close() {
	p.once.Do(func() {
		p.alive.Store(false)
		p.out.close()
		_ = p.stdin.Close()
		_ = p.cmd.Process.Kill()
		p.mu.Lock()
		for _, q := range p.pending {
			q.close()
		}
		p.pending = map[uint64]*frameQueue{}
		p.mu.Unlock()
	})
}
func (p *engineProcess) open(h object, b []byte) (*Call, *Diagnostic) {
	id := p.next.Add(1)
	h = clone(h)
	h["id"] = id
	q := newQueue()
	c := &Call{ID: id, p: p, q: q}
	p.mu.Lock()
	if !p.alive.Load() {
		p.mu.Unlock()
		return nil, diag("engine_stopped", "The engine stopped.")
	}
	p.pending[id] = q
	p.mu.Unlock()
	if !p.out.push(Frame{Header: h, Payload: b}) {
		c.Close()
		return nil, diag("engine_stopped", "The engine stopped.")
	}
	return c, nil
}

type Call struct {
	ID       uint64
	p        *engineProcess
	q        *frameQueue
	finished atomic.Bool
	closed   atomic.Bool
}

func (c *Call) Next(ctx context.Context) Frame {
	f, err := c.q.next(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return protocol.ErrorFrame(diag("cancelled", ctx.Err().Error()))
		}
		f = protocol.ErrorFrame(diag("engine_stopped", "The engine stopped before finishing this request."))
	}
	if f.Final() {
		c.finished.Store(true)
	}
	return f
}
func (c *Call) Cancel() {
	c.p.out.push(Frame{Header: object{"id": c.p.next.Add(1), "op": "cancel", "target": c.ID}})
}
func (c *Call) Close() {
	if c.closed.Swap(true) {
		return
	}
	c.p.mu.Lock()
	delete(c.p.pending, c.ID)
	c.p.mu.Unlock()
	if !c.finished.Load() {
		c.Cancel()
	}
	c.q.close()
}
func (c *Call) Finish(ctx context.Context) (Frame, *Diagnostic) {
	defer c.Close()
	for {
		f := c.Next(ctx)
		if f.Final() {
			return f, f.Err()
		}
	}
}

type EngineStatus struct {
	State        string
	Message      string
	Since        string
	Hello        object
	Capabilities any
	Starts       int
	PID          int
}
type Engine struct {
	Name      string
	mu        sync.Mutex
	startGate chan struct{}
	spec      EngineSpec
	process   *engineProcess
	status    EngineStatus
	failedAt  time.Time
	logs      []string
}

func NewEngine(s EngineSpec) *Engine {
	state := "stopped"
	if !s.Enabled {
		state = "disabled"
	}
	e := &Engine{Name: s.Name, spec: clone(s), status: EngineStatus{State: state, Since: now()}, startGate: make(chan struct{}, 1)}
	e.startGate <- struct{}{}
	return e
}
func (e *Engine) Spec() EngineSpec { e.mu.Lock(); defer e.mu.Unlock(); return clone(e.spec) }
func (e *Engine) Status() EngineStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := clone(e.status)
	if s.State == "ready" && (e.process == nil || !e.process.alive.Load()) {
		s.State, s.Message, s.PID = "failed", "The engine process is not running.", 0
		s.Hello, s.Capabilities = nil, nil
	}
	return s
}
func (e *Engine) Log() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string{}, e.logs...)
}
func (e *Engine) setStatus(state, message string) {
	e.status.State = state
	e.status.Message = message
	e.status.Since = now()
	if state != "ready" {
		e.status.Hello, e.status.Capabilities = nil, nil
	}
	if state != "ready" && state != "starting" {
		e.status.PID = 0
	}
}
func (e *Engine) stopLocked(reason string) {
	p := e.process
	e.process = nil
	e.failedAt = time.Time{}
	state := "stopped"
	if !e.spec.Enabled {
		state = "disabled"
	}
	e.setStatus(state, reason)
	if p != nil {
		p.close()
	}
}
func (e *Engine) Stop(reason string) { e.mu.Lock(); defer e.mu.Unlock(); e.stopLocked(reason) }
func (e *Engine) Update(s EngineSpec) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !reflect.DeepEqual(e.spec, s) {
		e.spec = clone(s)
		e.stopLocked("settings changed; starts on the next request")
	}
}
func (e *Engine) found() bool {
	return e.Status().State == "ready" || programFound(e.Spec().Path, exeDir())
}
func (e *Engine) ensure(ctx context.Context) (*engineProcess, *Diagnostic) {
	select {
	case <-ctx.Done():
		return nil, diag("engine_unavailable", ctx.Err().Error())
	case <-e.startGate:
	}
	defer func() { e.startGate <- struct{}{} }()
	e.mu.Lock()
	if p := e.process; p != nil && p.alive.Load() && e.status.State == "ready" {
		e.mu.Unlock()
		return p, nil
	}
	if !e.spec.Enabled {
		e.mu.Unlock()
		return nil, diag("engine_unavailable", "The "+e.Name+" engine is disabled.")
	}
	if !e.failedAt.IsZero() && time.Since(e.failedAt) < 2*time.Second {
		msg := e.status.Message
		e.mu.Unlock()
		return nil, diag("engine_unavailable", msg)
	}
	if e.process != nil && !e.process.alive.Load() {
		e.process = nil
	}
	spec := clone(e.spec)
	e.setStatus("starting", "starting")
	e.mu.Unlock()
	p, err := e.start(spec)
	if err == nil {
		request := func(op string) (Frame, *Diagnostic) {
			c, d := p.open(object{"op": op}, nil)
			if d != nil {
				return Frame{}, d
			}
			timeout, cancel := context.WithTimeout(ctx, 60*time.Second)
			defer cancel()
			return c.Finish(timeout)
		}
		hello, d := request("hello")
		if d != nil {
			err = d
		} else if uintOf(obj(hello.Header["ok"])["protocol"]) != protocol.Version {
			err = fmt.Errorf("unsupported engine protocol %v", obj(hello.Header["ok"])["protocol"])
		}
		var caps Frame
		if err == nil {
			caps, d = request("capabilities")
			if d != nil {
				err = d
			}
		}
		e.mu.Lock()
		if err == nil && (e.process != p || !p.alive.Load() || !reflect.DeepEqual(e.spec, spec)) {
			err = fmt.Errorf("engine stopped during startup")
		}
		if err == nil {
			e.status.Hello = clone(obj(hello.Header["ok"]))
			e.status.Capabilities = clone(caps.Header["ok"])
			e.status.Starts++
			e.failedAt = time.Time{}
			e.setStatus("ready", fmt.Sprintf("%s %s, %v workers", str(e.status.Hello["engine"]), str(e.status.Hello["version"]), e.status.Hello["workers"]))
		}
		e.mu.Unlock()
	}
	if err != nil {
		if p != nil {
			p.close()
		}
		e.mu.Lock()
		if e.process == p {
			e.process = nil
			e.failedAt = time.Now()
			e.setStatus("failed", err.Error())
		}
		e.mu.Unlock()
		return nil, diag("engine_unavailable", "The "+e.Name+" engine failed to start: "+err.Error())
	}
	return p, nil
}
func (e *Engine) start(s EngineSpec) (*engineProcess, error) {
	args := append([]string{}, s.Args...)
	if s.Threads != nil {
		args = append(args, "--threads", strconv.Itoa(*s.Threads))
	}
	program, err := resolveProgram(s.Path)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(program, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		stdin.Close()
		stdout.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		stdin.Close()
		stdout.Close()
		stderr.Close()
		return nil, err
	}
	p := &engineProcess{pending: map[uint64]*frameQueue{}, out: newQueue(), cmd: cmd, stdin: stdin, done: make(chan struct{})}
	p.alive.Store(true)
	e.mu.Lock()
	if !reflect.DeepEqual(e.spec, s) || e.status.State != "starting" {
		e.mu.Unlock()
		p.close()
		_ = cmd.Wait()
		close(p.done)
		return p, fmt.Errorf("engine settings changed during startup")
	}
	e.process = p
	e.status.PID = cmd.Process.Pid
	e.mu.Unlock()
	go func() {
		w := bufio.NewWriterSize(stdin, 64<<10)
		defer p.close()
		for {
			f, err := p.out.next(context.Background())
			if err != nil {
				return
			}
			if protocol.Write(w, f) != nil || w.Flush() != nil {
				return
			}
		}
	}()
	readDone := make(chan struct{})
	logDone := make(chan struct{})
	go func() {
		defer close(readDone)
		defer p.close()
		r := bufio.NewReaderSize(stdout, 64<<10)
		for {
			f, err := protocol.Read(r)
			if err != nil {
				return
			}
			id := uintOf(f.Header["id"])
			p.mu.Lock()
			q := p.pending[id]
			if f.Final() {
				delete(p.pending, id)
			}
			p.mu.Unlock()
			if q != nil {
				q.push(f)
				if f.Final() {
					q.close()
				}
			}
		}
	}()
	go func() {
		defer close(logDone)
		r := bufio.NewScanner(stderr)
		r.Buffer(make([]byte, 4096), 1<<20)
		for r.Scan() {
			line := r.Text()
			log.Printf("[%s] %s", e.Name, line)
			e.mu.Lock()
			e.logs = append(e.logs, line)
			if len(e.logs) > 500 {
				e.logs = append([]string{}, e.logs[len(e.logs)-500:]...)
			}
			e.mu.Unlock()
		}
	}()
	go func() {
		<-readDone
		<-logDone
		err := cmd.Wait()
		p.close()
		e.mu.Lock()
		if e.process == p {
			e.process = nil
			e.setStatus("failed", fmt.Sprintf("exited (%v); starts again on the next request", err))
		}
		e.mu.Unlock()
		close(p.done)
	}()
	return p, nil
}
func (e *Engine) Warm(ctx context.Context) *Diagnostic { _, d := e.ensure(ctx); return d }
func (e *Engine) Call(ctx context.Context, h object, b []byte) (*Call, *Diagnostic) {
	p, d := e.ensure(ctx)
	if d != nil {
		return nil, d
	}
	return p.open(h, b)
}
func (e *Engine) Request(ctx context.Context, h object, b []byte) (Frame, *Diagnostic) {
	c, d := e.Call(ctx, h, b)
	if d != nil {
		return Frame{}, d
	}
	return c.Finish(ctx)
}
