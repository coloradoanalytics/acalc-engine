package protocol

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"testing"
)

func TestFrames(t *testing.T) {
	payload := []byte{'\n', 0, '{', 255}
	frames := []Frame{{Header: Object{"id": uint64(9007199254740993), "op": "hello"}}, {Header: Object{"id": 2, "ok": nil}, Payload: payload}}
	var b bytes.Buffer
	b.WriteString("\n \n")
	for _, f := range frames {
		if err := Write(&b, f); err != nil {
			t.Fatal(err)
		}
	}
	r := bufio.NewReader(&b)
	first, err := Read(r)
	if err != nil || Uint(first.Header["id"]) != 9007199254740993 {
		t.Fatalf("integer precision: %v %v", first, err)
	}
	f, err := Read(r)
	if err != nil || !f.Final() || f.Err() != nil || !bytes.Equal(f.Payload, payload) {
		t.Fatalf("round trip: %v %v", f, err)
	}
	if _, err = Read(r); err != io.EOF {
		t.Fatal(err)
	}
}
func TestInvalidFrames(t *testing.T) {
	for _, s := range []string{"[]\n", "null\n", "{} {}\n", `{"size":-1}` + "\n", `{"size":1.5}` + "\n", `{"size":"1"}` + "\n", `{"size":10}` + "\nabc", `{"size":18446744073709551615}` + "\n"} {
		if _, err := Read(bufio.NewReader(bytes.NewBufferString(s))); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}
func TestLargeHeaderAndDiagnostics(t *testing.T) {
	text := string(bytes.Repeat([]byte{'x'}, 128<<10))
	var b bytes.Buffer
	if err := Write(&b, Frame{Header: Object{"id": 1, "ok": Object{"description": text}}}); err != nil {
		t.Fatal(err)
	}
	f, err := Read(bufio.NewReader(&b))
	if err != nil || String(Obj(f.Header["ok"])["description"]) != text {
		t.Fatal("large header", err)
	}
	d := Error("invalid_input", "bad input")
	d.Field = "item"
	f = ErrorFrame(d)
	if f.Err().Field != "item" {
		t.Fatal(f.Err())
	}
	if Float(json.Number("1.5")) != 1.5 {
		t.Fatal("number")
	}
}
