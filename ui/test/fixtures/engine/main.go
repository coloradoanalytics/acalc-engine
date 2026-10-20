// This protocol fixture is built with two different hello versions by UI tests.
package main

import (
	"github.com/coan/acalc/engine/internal/mock"
	"os"
)

var version = "1.2.3"

func main() {
	args := append([]string{"--engine-version", version}, os.Args[1:]...)
	if mock.Run(args, os.Stdin, os.Stdout, os.Stderr) != nil {
		os.Exit(1)
	}
}
