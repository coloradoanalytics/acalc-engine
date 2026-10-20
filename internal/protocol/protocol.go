// Package protocol implements engine protocol 1. Payloads are opaque bytes.
package protocol

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
)

const Version = 1
const MaxHeader = 64 << 20

type Object = map[string]any

type Diagnostic struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func (d *Diagnostic) Error() string          { return d.Code + ": " + d.Message }
func Error(code, message string) *Diagnostic { return &Diagnostic{Code: code, Message: message} }
func Decode(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return fmt.Errorf("trailing JSON data")
	}
	return nil
}
func Obj(v any) Object {
	if o, ok := v.(map[string]any); ok && o != nil {
		return o
	}
	return Object{}
}
func String(v any) string { s, _ := v.(string); return s }
func Uint(v any) uint64 {
	switch n := v.(type) {
	case json.Number:
		x, _ := strconv.ParseUint(string(n), 10, 64)
		return x
	case uint64:
		return n
	case int:
		if n >= 0 {
			return uint64(n)
		}
	case float64:
		if n >= 0 {
			return uint64(n)
		}
	}
	return 0
}
func Float(v any) float64 {
	switch n := v.(type) {
	case json.Number:
		f, _ := n.Float64()
		return f
	case float64:
		return n
	case int:
		return float64(n)
	case uint64:
		return float64(n)
	}
	return 0
}
func Clone[T any](v T) T {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var out T
	if err = Decode(b, &out); err != nil {
		panic(err)
	}
	return out
}

type Frame struct {
	Header  Object
	Payload []byte
}

func (f Frame) Final() bool { _, ok := f.Header["ok"]; _, e := f.Header["error"]; return ok || e }
func (f Frame) Err() *Diagnostic {
	v, exists := f.Header["error"]
	if !exists {
		return nil
	}
	b, _ := json.Marshal(v)
	var d Diagnostic
	if json.Unmarshal(b, &d) != nil || d.Code == "" {
		return Error("internal_error", "Unreadable engine error")
	}
	return &d
}
func ErrorFrame(d *Diagnostic) Frame { return Frame{Header: Object{"error": d}} }
func Read(r *bufio.Reader) (Frame, error) {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		line = append(line, part...)
		if len(line) > MaxHeader {
			return Frame{}, fmt.Errorf("frame header too long")
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return Frame{}, err
		}
		if len(bytes.TrimSpace(line)) == 0 {
			line = nil
			continue
		}
		break
	}
	var h Object
	if err := Decode(line, &h); err != nil || h == nil {
		return Frame{}, fmt.Errorf("invalid frame header: %v", err)
	}
	var size uint64
	if n, ok := h["size"]; ok {
		number, ok := n.(json.Number)
		if !ok {
			return Frame{}, fmt.Errorf("invalid frame size")
		}
		var err error
		size, err = strconv.ParseUint(string(number), 10, 64)
		if err != nil || size > uint64(^uint(0)>>1) {
			return Frame{}, fmt.Errorf("invalid frame size")
		}
	}
	// Grow with received data instead of allocating an untrusted declared size.
	var payload bytes.Buffer
	if size > 0 {
		if _, err := io.CopyN(&payload, r, int64(size)); err != nil {
			return Frame{}, err
		}
	}
	return Frame{h, payload.Bytes()}, nil
}
func Write(w io.Writer, f Frame) error {
	h := make(Object, len(f.Header)+1)
	for k, v := range f.Header {
		if k != "size" {
			h[k] = v
		}
	}
	if len(f.Payload) > 0 {
		h["size"] = len(f.Payload)
	}
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err = writeAll(w, b); err != nil {
		return err
	}
	return writeAll(w, f.Payload)
}
func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}
