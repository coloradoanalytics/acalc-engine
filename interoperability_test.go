package engine

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"
)

// Optional black-box checks against another controller build. This can be the
// pre-migration Rust executable or the packaged Go executable.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}
func (b *lockedBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.b.String() }
func externalController(t *testing.T, settings Settings) *httptest.Server {
	t.Helper()
	path := os.Getenv("ACALC_TEST_CONTROLLER")
	if path == "" {
		t.Skip("set ACALC_TEST_CONTROLLER to a controller executable for interoperability checks")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), marshal(settings), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path, "--api-host", "127.0.0.1", "--api-port", "0", "--admin-host", "127.0.0.1", "--admin-port", "0", "--data-dir", dir)
	var logs lockedBuffer
	cmd.Stdout = &logs
	cmd.Stderr = &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	})
	pattern := regexp.MustCompile(`API on (http://[^ ]+)`)
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		if match := pattern.FindStringSubmatch(logs.String()); len(match) == 2 {
			return &httptest.Server{URL: match[1]}
		}
		select {
		case err := <-done:
			t.Fatalf("controller exited: %v\n%s", err, logs.String())
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("controller did not start: " + logs.String())
	return nil
}

// This fixture is intentionally engine-independent. The request file belongs to
// the engine being tested and is forwarded verbatim; the service never decodes it.
func TestExternalEngineOpaqueRoundTrip(t *testing.T) {
	path, requestPath := os.Getenv("ACALC_TEST_ENGINE"), os.Getenv("ACALC_TEST_REQUEST")
	if path == "" || requestPath == "" {
		t.Skip("set ACALC_TEST_ENGINE and ACALC_TEST_REQUEST for a real-engine smoke test")
	}
	body, err := os.ReadFile(requestPath)
	if err != nil {
		t.Fatal(err)
	}
	threads := 2
	spec := EngineSpec{Name: "external", Path: path, Threads: &threads, Enabled: true}
	// Keep real-provider checks disposable and bounded; this does not impose
	// output limits on the transport or provide durable retention.
	change := func(s *Settings) {
		s.Engines = []EngineSpec{spec}
		s.Limits = Limits{MaxActiveJobs: 1, MaxRetainedJobs: 2, MaxRequestBytes: 1 << 20}
	}
	_, server := testApp(t, change)
	status, _, b := request(t, server, "POST", "/v1/engines/external/calculations", body, map[string]string{"Content-Type": "application/json"})
	if status != 202 {
		t.Fatalf("submit: %d %s", status, b)
	}
	accepted := decode(t, b)
	done := waitJob(t, server, accepted)
	if done["state"] != "completed" {
		t.Fatal(done)
	}
	status, _, result := request(t, server, "GET", str(obj(done["links"])["results"]), nil, nil)
	if status != 200 {
		t.Fatal(status)
	}
	direct := NewEngine(spec)
	defer direct.Stop("test complete")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	call, d := direct.Call(ctx, object{"op": "calculate", "artifact_base": str(obj(done["links"])["status"]) + "/artifacts/"}, body)
	if d != nil {
		t.Fatal(d)
	}
	defer call.Close()
	artifacts := map[string][]byte{}
	var expected []byte
	for {
		f := call.Next(ctx)
		if str(f.Header["event"]) == "artifact" {
			artifacts[str(f.Header["name"])] = f.Payload
		}
		if f.Final() {
			if d = f.Err(); d != nil {
				t.Fatal(d)
			}
			expected = f.Payload
			break
		}
	}
	if !bytes.Equal(result, expected) {
		t.Fatal("controller changed the engine's result bytes")
	}
	for _, v := range done["artifacts"].([]any) {
		artifact := obj(v)
		status, _, b := request(t, server, "GET", str(artifact["href"]), nil, nil)
		if status != 200 || !bytes.Equal(b, artifacts[str(artifact["name"])]) {
			t.Fatal("controller changed artifact bytes")
		}
	}
}
