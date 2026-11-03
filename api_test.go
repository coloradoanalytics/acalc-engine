package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/coan/acalc/engine/internal/mock"
	"github.com/coan/acalc/engine/internal/protocol"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if dir := os.Getenv("ACALC_INVENTORY_PID_DIR"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, strconv.Itoa(os.Getpid())), nil, 0600)
	}
	if len(os.Args) > 1 && os.Args[1] == "--inventory-no-worker" {
		if len(os.Args) != 2 {
			os.Exit(2)
		}
		if mock.Run(nil, os.Stdin, os.Stdout, os.Stderr) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	if os.Getenv("ACALC_INVENTORY_FIXTURE") == "1" && (strings.HasPrefix(filepath.Base(os.Args[0]), "engine-iso-") || strings.HasPrefix(filepath.Base(os.Args[0]), "engine-room-")) {
		version := "4.5.6"
		if strings.Contains(filepath.Base(os.Args[0]), "2.0.0") {
			version = "7.8.9"
		}
		args := append([]string{"--engine-version", version}, os.Args[1:]...)
		if mock.Run(args, os.Stdin, os.Stdout, os.Stderr) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "--mock-engine" {
		if err := mock.Run(os.Args[2:], os.Stdin, os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	log.SetOutput(io.Discard)
	os.Exit(m.Run())
}
func mockSpec(args ...string) EngineSpec {
	path := os.Getenv("ACALC_TEST_MOCK")
	if path == "" {
		path = os.Args[0]
		args = append([]string{"--mock-engine"}, args...)
	}
	n := 2
	return EngineSpec{Name: "mock", Path: path, Args: args, Threads: &n, Enabled: true}
}
func testApp(t *testing.T, change func(*Settings)) (*App, *httptest.Server) {
	t.Helper()
	s := DefaultSettings()
	s.Engines = []EngineSpec{mockSpec()}
	if change != nil {
		change(&s)
	}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	a := NewApp(Config{APIHost: "127.0.0.1", AdminHost: "127.0.0.1"}, MemoryStore(s), OpenHistory(""))
	server := httptest.NewServer(a.API())
	t.Cleanup(func() { a.Close(); server.Close() })
	return a, server
}
func request(t *testing.T, server *httptest.Server, method, path string, body []byte, headers map[string]string) (int, http.Header, []byte) {
	t.Helper()
	r, err := http.NewRequest(method, server.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, res.Header, b
}
func decode(t *testing.T, b []byte) object {
	t.Helper()
	var v object
	if err := protocol.Decode(b, &v); err != nil {
		t.Fatalf("decode %q: %v", b, err)
	}
	return v
}
func get(t *testing.T, s *httptest.Server, path string) (int, object) {
	t.Helper()
	status, _, b := request(t, s, "GET", path, nil, nil)
	return status, decode(t, b)
}
func submit(t *testing.T, s *httptest.Server, v any) (int, object) {
	t.Helper()
	b, _ := json.Marshal(v)
	status, _, out := request(t, s, "POST", "/v1/engines/mock/calculations", b, map[string]string{"Content-Type": "application/json"})
	return status, decode(t, out)
}
func values(n int) object {
	v := make([]int, n)
	for i := range v {
		v[i] = i + 1
	}
	return object{"values": v}
}
func waitJob(t *testing.T, s *httptest.Server, accepted object) object {
	t.Helper()
	path := str(obj(accepted["links"])["status"])
	if path == "" {
		t.Fatalf("no job link: %v", accepted)
	}
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		status, v := get(t, s, path)
		if status != 200 {
			t.Fatalf("poll %d: %v", status, v)
		}
		if terminal(str(v["state"])) {
			return v
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("job did not finish")
	return nil
}
func calculate(t *testing.T, s *httptest.Server, v any) (object, object) {
	t.Helper()
	status, accepted := submit(t, s, v)
	if status != 202 {
		t.Fatalf("submit %d: %v", status, accepted)
	}
	done := waitJob(t, s, accepted)
	if done["state"] != "completed" {
		t.Fatalf("calculation: %v", done)
	}
	status, result := get(t, s, str(obj(done["links"])["results"]))
	if status != 200 {
		t.Fatal(result)
	}
	return done, result
}
func eventually(t *testing.T, f func() bool) {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition did not become true")
}
func TestCalculationLifecycle(t *testing.T) {
	a, s := testApp(t, nil)
	done, result := calculate(t, s, object{"values": []float64{1, 2, 3.5}, "artifact": true})
	if floatOf(result["sum"]) != 6.5 || done["engine"] != "mock" || floatOf(obj(done["progress"])["percent"]) != 100 {
		t.Fatal(done, result)
	}
	artifacts := done["artifacts"].([]any)
	href := str(obj(artifacts[0])["href"])
	if result["artifact"] != href {
		t.Fatal("artifact links differ")
	}
	status, h, b := request(t, s, "GET", href, nil, nil)
	if status != 200 || h.Get("Content-Type") != "text/plain" || string(b) != "[1.0, 2.0, 3.5]" {
		t.Fatalf("artifact %d %v %s", status, h, b)
	}
	base := str(obj(done["links"])["status"])
	_, h, b = request(t, s, "GET", base+"/events", nil, nil)
	if !strings.HasPrefix(h.Get("Content-Type"), "text/event-stream") || !strings.Contains(string(b), "event: completed") || strings.Count(string(b), "event:") != 1 {
		t.Fatalf("events %s", b)
	}
	_, _, b = request(t, s, "DELETE", base, nil, nil)
	if string(marshal(done)) != string(marshal(decode(t, b))) {
		t.Fatal("completed cancellation changed snapshot")
	}
	_, caps := get(t, s, "/v1/engines/mock/capabilities")
	if obj(caps["transport"])["service"] != "acalc-engine" {
		t.Fatal(caps)
	}
	_, health := get(t, s, "/healthz")
	if health["key_required"] != false || health["role"] != "calculation" {
		t.Fatal(health)
	}
	_, list := get(t, s, "/v1/engines")
	if obj(list["engines"].([]any)[0])["state"] != "ready" {
		t.Fatal(list)
	}
	eventually(t, func() bool { return a.History.List()[0].State == "completed" })
}
func marshal(v any) []byte { b, _ := json.Marshal(v); return b }
func TestInvalidSubmissions(t *testing.T) {
	a, s := testApp(t, func(s *Settings) { s.Limits.MaxRequestBytes = 200 })
	cases := []struct {
		path, body, media string
		status            int
		code              string
	}{{"/v1/engines/mock/calculations", "{nope", "application/json", 400, "invalid_json"}, {"/v1/engines/mock/calculations", `{"x":1}`, "application/json", 422, "invalid_input"}, {"/v1/engines/mock/calculations", "{}", "text/plain", 415, "content_type"}, {"/v1/engines/mock/calculations", strings.Repeat(" ", 201), "application/json", 413, "request_too_large"}, {"/v1/engines/none/calculations", "{}", "application/json", 404, "not_found"}}
	for _, c := range cases {
		status, _, b := request(t, s, "POST", c.path, []byte(c.body), map[string]string{"Content-Type": c.media})
		if status != c.status || obj(decode(t, b)["error"])["code"] != c.code {
			t.Fatalf("%d %s", status, b)
		}
	}
	if len(a.Jobs.List()) != 0 || a.History.Counters().Rejected != 2 {
		t.Fatal("invalid submissions created jobs")
	}
	for _, origin := range []string{"null", "", "https://example.com"} {
		status, _, _ := request(t, s, "GET", "/healthz", nil, map[string]string{"Origin": origin})
		if status != 403 {
			t.Fatal("browser origin", status)
		}
	}
}
func TestRemovedAdminWorkflows(t *testing.T) {
	a, _ := testApp(t, nil)
	admin := httptest.NewServer(a.Admin())
	defer admin.Close()
	for _, path := range []string{"/connect", "/settings", "/engines/mock"} {
		status, _, _ := request(t, admin, "GET", path, nil, nil)
		if status != 404 {
			t.Fatalf("removed page %s returned %d", path, status)
		}
	}
	for _, path := range []string{"/engines", "/engines/mock", "/settings", "/engines/mock/delete"} {
		status, _, _ := request(t, admin, "POST", "/ui/actions"+path, []byte("token="+a.FormToken), map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Accept": "application/json"})
		if status != 404 {
			t.Fatalf("removed workflow %s returned %d", path, status)
		}
	}
}

func TestCommunityHasNoFarmOrKeyRoutes(t *testing.T) {
	_, server := testApp(t, nil)
	for _, path := range []string{"/v1/farm/node", "/v1/farm/runs/abc/cancel"} {
		status, _, _ := request(t, server, "GET", path, nil, nil)
		if status != 404 {
			t.Fatalf("farm route %s: %d", path, status)
		}
	}
	status, _ := get(t, server, "/v1/engines")
	if status != 200 {
		t.Fatal("local API refused request")
	}
}
func TestCancellationAndCapacity(t *testing.T) {
	_, s := testApp(t, func(s *Settings) { s.Limits.MaxActiveJobs = 1 })
	slow := values(100)
	slow["delay_ms"] = 20
	status, accepted := submit(t, s, slow)
	if status != 202 {
		t.Fatal(accepted)
	}
	status, h, _ := request(t, s, "POST", "/v1/engines/mock/calculations", marshal(slow), map[string]string{"Content-Type": "application/json"})
	if status != 503 || h.Get("Retry-After") != "1" {
		t.Fatal(status, h)
	}
	path := str(obj(accepted["links"])["status"])
	_, _, b := request(t, s, "DELETE", path, nil, nil)
	if obj(decode(t, b)["progress"])["phase"] != "cancelling" {
		t.Fatal(string(b))
	}
	done := waitJob(t, s, accepted)
	if done["state"] != "cancelled" || obj(done["error"])["message"] != "Calculation cancelled by client." {
		t.Fatal(done)
	}
	status, _ = get(t, s, path+"/results")
	if status != 409 {
		t.Fatal(status)
	}
	calculate(t, s, values(1))
}
func TestCrashAndRestart(t *testing.T) {
	a, s := testApp(t, nil)
	status, accepted := submit(t, s, object{"values": []int{1}, "crash": true})
	if status != 202 {
		t.Fatal(status, accepted)
	}
	done := waitJob(t, s, accepted)
	if done["state"] != "failed" || obj(done["error"])["code"] != "engine_stopped" {
		t.Fatal(done)
	}
	eventually(t, func() bool { return a.Engine("mock").Status().State == "failed" })
	_, result := calculate(t, s, values(4))
	if floatOf(result["sum"]) != 10 || a.Engine("mock").Status().Starts != 2 {
		t.Fatal(result)
	}
	eventually(t, func() bool {
		return strings.Contains(strings.Join(a.Engine("mock").Log(), "\n"), "mock engine started")
	})
}
func TestConcurrentCallsAndShutdown(t *testing.T) {
	a, s := testApp(t, nil)
	slow := values(100)
	slow["delay_ms"] = 10
	_, accepted := submit(t, s, slow)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e := a.Engine("mock")
			f, d := e.Request(context.Background(), object{"op": "hello"}, nil)
			if d != nil || uintOf(obj(f.Header["ok"])["protocol"]) != 1 {
				t.Error("concurrent hello", d)
			}
		}()
	}
	wg.Wait()
	a.Shutdown()
	done := waitJob(t, s, accepted)
	if done["state"] != "cancelled" {
		t.Fatal(done)
	}
	status, _ := submit(t, s, values(1))
	if status != 503 {
		t.Fatal(status)
	}
	status, _ = get(t, s, "/healthz")
	if status != 503 {
		t.Fatal(status)
	}
}
func TestLiveEventsAndDisconnect(t *testing.T) {
	_, s := testApp(t, nil)
	v := values(20)
	v["delay_ms"] = 10
	_, accepted := submit(t, s, v)
	path := str(obj(accepted["links"])["events"])
	res, err := http.Get(s.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	if _, err = res.Body.Read(buf); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	done := waitJob(t, s, accepted)
	if done["state"] != "completed" {
		t.Fatal(done)
	}
	v["delay_ms"] = 2
	_, accepted = submit(t, s, v)
	_, _, b := request(t, s, "GET", str(obj(accepted["links"])["events"]), nil, nil)
	if !strings.Contains(string(b), "event: progress") || !strings.Contains(string(b), "event: completed") {
		t.Fatalf("stream %s", b)
	}
}
