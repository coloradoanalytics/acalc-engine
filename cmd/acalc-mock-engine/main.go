package main

import (
	"fmt"
	"github.com/coan/acalc/engine/internal/mock"
	"os"
)

func main() {
	if err := mock.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
