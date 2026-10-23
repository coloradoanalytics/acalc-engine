// This protocol fixture is built with two different hello versions by UI tests.
package main

import (
	"github.com/coan/acalc/engine/internal/mock"
	"os"
)

var version = "1.2.3"
var family = "iso"

func main() {
	args := []string{"--engine-version", version}
	if family == "room" {
		args = append(args, "--engine-title", "Room acoustics", "--engine-method", "engine-room geometric/1")
	}
	args = append(args, os.Args[1:]...)
	if mock.Run(args, os.Stdin, os.Stdout, os.Stderr) != nil {
		os.Exit(1)
	}
}
