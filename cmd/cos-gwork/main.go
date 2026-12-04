package main

import (
	"os"

	gwork "github.com/obra/personal-agent-tooling/internal/gwork"
)

func main() {
	os.Exit(gwork.NewTool().Run(nil, os.Args[1:]...))
}
