// Package mock provides the protocol fixture used by controller tests. Calculation
// semantics belong here, never in the processing-node implementation.
package mock

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/coan/acalc/engine/internal/protocol"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type object = map[string]any
type output struct {
	mu sync.Mutex
	w  io.Writer
}

func (o *output) send(h object, b []byte) {
	o.mu.Lock()
	defer o.mu.Unlock()
	_ = protocol.Write(o.w, protocol.Frame{Header: h, Payload: b})
}
func (o *output) error(id uint64, code, message string) {
	o.send(object{"id": id, "error": protocol.Error(code, message)}, nil)
}
func encode(v any) []byte { b, _ := json.Marshal(v); return b }
func progress(done, total int, phase string) object {
	percent := 0.
	if total > 0 {
		percent = min(99., 100*float64(done)/float64(total))
	}
	if phase == "completed" {
		percent = 100
	}
	return object{"percent": percent, "phase": phase, "done": done, "total": total}
}
func parse(id uint64, b []byte, o *output) (object, []float64, bool) {
	var v object
	if protocol.Decode(b, &v) != nil {
		o.error(id, "invalid_json", "The request is not JSON.")
		return nil, nil, false
	}
	a, ok := v["values"].([]any)
	if !ok {
		o.error(id, "invalid_input", "values must be an array of numbers.")
		return nil, nil, false
	}
	values := make([]float64, len(a))
	for i, n := range a {
		values[i] = protocol.Float(n)
	}
	return v, values, true
}
func pause(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

type session struct {
	values []float64
	sum    float64
	merged int
	base   string
}

func Run(args []string, in io.Reader, out, stderr io.Writer) error {
	fs := flag.NewFlagSet("acalc-mock-engine", flag.ContinueOnError)
	fs.SetOutput(stderr)
	threads := fs.Int("threads", 2, "Reported workers")
	build := fs.String("build", "mock-1", "Reported build revision")
	version := fs.String("engine-version", "0.1.0", "Reported engine version")
	title := fs.String("engine-title", "Test engine", "Reported calculation title")
	method := fs.String("engine-method", "sums", "Reported calculation method")
	atmosphere := fs.String("engine-atmosphere", "mock absorption", "Reported atmospheric method")
	helloDelay := fs.Int("hello-delay-ms", 0, "Handshake delay for discovery tests")
	itemDelay := fs.Int("item-delay-ms", 0, "Work-item delay")
	if err := fs.Parse(args); err != nil {
		return err
	}
	o := &output{w: out}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	defer stop()
	var mu sync.Mutex
	cancels := map[uint64]context.CancelFunc{}
	plans := map[string][]float64{}
	sessions := map[uint64]*session{}
	fmt.Fprintln(stderr, "mock engine started")
	r := bufio.NewReader(in)
	for {
		f, err := protocol.Read(r)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		h := f.Header
		id := protocol.Uint(h["id"])
		op := protocol.String(h["op"])
		switch op {
		case "hello":
			time.Sleep(time.Duration(*helloDelay) * time.Millisecond)
			o.send(object{"id": id, "ok": object{"protocol": 1, "engine": "acalc-mock-engine", "version": *version, "build_revision": *build, "workers": *threads, "divisible": true, "title": *title, "method": *method, "atmosphere": *atmosphere}}, nil)
		case "capabilities":
			o.send(object{"id": id, "ok": object{"engine": "mock", "implementation": object{"name": "mock", "version": *version}, "method": *method, "atmospheric_absorption": *atmosphere, "features": []string{"sum"}}}, nil)
		case "cancel":
			target := protocol.Uint(h["target"])
			mu.Lock()
			if cancel := cancels[target]; cancel != nil {
				cancel()
			}
			if sessions[target] != nil {
				delete(sessions, target)
				o.error(target, "cancelled", "Calculation cancelled")
			}
			mu.Unlock()
			o.send(object{"id": id, "ok": nil}, nil)
		case "calculate":
			v, values, ok := parse(id, f.Payload, o)
			if !ok {
				continue
			}
			callCtx, cancel := context.WithCancel(ctx)
			mu.Lock()
			cancels[id] = cancel
			mu.Unlock()
			base := protocol.String(h["artifact_base"])
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer cancel()
				defer func() { mu.Lock(); delete(cancels, id); mu.Unlock() }()
				o.send(object{"id": id, "event": "accepted", "progress": progress(0, len(values), "running")}, nil)
				sum := 0.
				for i, n := range values {
					if v["crash"] == true {
						os.Exit(3)
					}
					if !pause(callCtx, time.Duration(protocol.Uint(v["delay_ms"]))*time.Millisecond) {
						o.error(id, "cancelled", "Calculation cancelled")
						return
					}
					sum += n
					o.send(object{"id": id, "event": "progress", "progress": progress(i+1, len(values), "running")}, nil)
				}
				result := object{"sum": sum, "count": len(values)}
				if v["artifact"] == true {
					parts := make([]string, len(values))
					for i, n := range values {
						parts[i] = strconv.FormatFloat(n, 'f', -1, 64)
						if !strings.ContainsAny(parts[i], ".eE") {
							parts[i] += ".0"
						}
					}
					o.send(object{"id": id, "event": "artifact", "name": "values.txt", "media_type": "text/plain"}, []byte("["+strings.Join(parts, ", ")+"]"))
					result["artifact"] = base + "values.txt"
				}
				o.send(object{"id": id, "ok": object{"progress": progress(len(values), len(values), "completed"), "media_type": "application/json"}}, encode(result))
			}()
		case "plan", "merge":
			_, values, ok := parse(id, f.Payload, o)
			if !ok {
				continue
			}
			key := protocol.String(h["key"])
			mu.Lock()
			plans[key] = values
			if op == "merge" {
				sessions[id] = &session{values: values, base: protocol.String(h["artifact_base"])}
			}
			mu.Unlock()
			if op == "plan" {
				o.send(object{"id": id, "ok": object{"items": len(values)}}, nil)
			} else {
				o.send(object{"id": id, "event": "accepted", "progress": progress(0, len(values), "preparation")}, nil)
				o.send(object{"id": id, "event": "planned", "items": len(values)}, nil)
			}
		case "run_item":
			key := protocol.String(h["key"])
			mu.Lock()
			values, exists := plans[key]
			mu.Unlock()
			if !exists {
				o.error(id, "unknown_plan", "The plan is not prepared on this engine.")
				continue
			}
			item := protocol.Uint(h["item"])
			var input object
			factor := 1.
			if protocol.Decode(f.Payload, &input) == nil {
				if v, ok := input["factor"]; ok {
					factor = protocol.Float(v)
				}
			}
			callCtx, cancel := context.WithCancel(ctx)
			mu.Lock()
			cancels[id] = cancel
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer cancel()
				defer func() { mu.Lock(); delete(cancels, id); mu.Unlock() }()
				if !pause(callCtx, time.Duration(*itemDelay)*time.Millisecond) {
					o.error(id, "cancelled", "Item cancelled")
					return
				}
				if item >= uint64(len(values)) {
					o.error(id, "invalid_input", "No such item.")
					return
				}
				o.send(object{"id": id, "ok": object{"seconds": float64(*itemDelay) / 1000}}, encode(object{"value": values[item] * factor}))
			}()
		case "item_input", "item_output", "finish":
			sid := protocol.Uint(h["session"])
			mu.Lock()
			s := sessions[sid]
			if s == nil {
				mu.Unlock()
				o.error(id, "unknown_session", "No such merge session.")
				continue
			}
			switch op {
			case "item_input":
				o.send(object{"id": id, "ok": object{}}, []byte(`{"factor":1}`))
			case "item_output":
				var v object
				if protocol.Decode(f.Payload, &v) != nil || v["value"] == nil {
					o.error(id, "invalid_input", "Unreadable item output.")
				} else {
					s.sum += protocol.Float(v["value"])
					s.merged++
					o.send(object{"id": sid, "event": "progress", "progress": progress(s.merged, len(s.values), "propagation")}, nil)
					o.send(object{"id": id, "ok": nil}, nil)
				}
			case "finish":
				o.send(object{"id": id, "ok": nil}, nil)
				delete(sessions, sid)
				o.send(object{"id": sid, "ok": object{"progress": progress(len(s.values), len(s.values), "completed")}}, encode(object{"sum": s.sum, "count": len(s.values), "merged": s.merged, "base": s.base}))
			}
			mu.Unlock()
		default:
			o.error(id, "unknown_operation", fmt.Sprintf("Unknown operation %q", op))
		}
	}
}
