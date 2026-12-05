package main

import (
	"os"

	fastmail "github.com/obra/personal-agent-tooling/internal/fastmail"
)

func main() {
	os.Exit(fastmail.NewTool().Run(nil, os.Args[1:]...))
}
