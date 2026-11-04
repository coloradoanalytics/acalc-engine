package engine

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"github.com/coan/acalc/engine/internal/protocol"
	"time"
)

const Version = "0.1.4"

type object = map[string]any
type Diagnostic = protocol.Diagnostic
type Frame = protocol.Frame

var diag = protocol.Error
var obj = protocol.Obj
var str = protocol.String
var uintOf = protocol.Uint
var floatOf = protocol.Float

func clone[T any](v T) T { return protocol.Clone(v) }
func now() string        { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }
func secret(prefix string) string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b)
}
func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func hash(b []byte) string  { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
