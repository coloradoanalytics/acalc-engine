package engine

import (
	"bufio"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
)

const historyKeep = 1000

type Record struct {
	ID           string      `json:"id"`
	Kind         string      `json:"kind"`
	Engine       string      `json:"engine"`
	Client       string      `json:"client"`
	Remote       string      `json:"remote"`
	ReceivedAt   string      `json:"received_at"`
	FinishedAt   *string     `json:"finished_at"`
	State        string      `json:"state"`
	Mode         string      `json:"mode"`
	RequestBytes uint64      `json:"request_bytes"`
	ResultBytes  *uint64     `json:"result_bytes"`
	Seconds      *float64    `json:"seconds"`
	Error        *Diagnostic `json:"error"`
}
type Counters struct{ Accepted, Rejected uint64 }
type History struct {
	mu       sync.Mutex
	path     string
	records  []Record
	counters Counters
}

func OpenHistory(dir string) *History {
	h := &History{}
	if dir == "" {
		return h
	}
	h.path = filepath.Join(dir, "requests.jsonl")
	f, err := os.Open(h.path)
	if err != nil {
		return h
	}
	defer f.Close()
	r := bufio.NewScanner(f)
	r.Buffer(make([]byte, 4096), 16<<20)
	for r.Scan() {
		var rec Record
		if json.Unmarshal(r.Bytes(), &rec) == nil {
			h.push(rec)
		}
	}
	return h
}
func (h *History) push(r Record) {
	h.records = append([]Record{r}, h.records...)
	if len(h.records) > historyKeep {
		h.records = h.records[:historyKeep]
	}
}
func (h *History) persist(r Record) {
	if h.path == "" {
		return
	}
	b, err := json.Marshal(r)
	if err == nil {
		var f *os.File
		f, err = os.OpenFile(h.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err == nil {
			_, err = f.Write(append(b, '\n'))
			if e := f.Close(); err == nil {
				err = e
			}
		}
	}
	if err != nil {
		log.Printf("request log: %v", err)
	}
}
func (h *History) Accepted(r Record) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.counters.Accepted++
	h.push(r)
}
func (h *History) Rejected(r Record, d *Diagnostic) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.counters.Rejected++
	r.Kind = "rejected"
	r.State = "rejected"
	t := now()
	r.FinishedAt = &t
	r.Error = d
	h.persist(r)
	h.push(r)
}
func (h *History) Finished(id string, change func(*Record)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.records {
		r := &h.records[i]
		if r.ID == id && r.Kind == "calculation" {
			change(r)
			t := now()
			r.FinishedAt = &t
			h.persist(*r)
			return
		}
	}
}
func (h *History) Counters() Counters { h.mu.Lock(); defer h.mu.Unlock(); return h.counters }
func (h *History) List() []Record     { h.mu.Lock(); defer h.mu.Unlock(); return clone(h.records) }
func (h *History) Get(id string) *Record {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.records {
		if r.ID == id {
			v := clone(r)
			return &v
		}
	}
	return nil
}
