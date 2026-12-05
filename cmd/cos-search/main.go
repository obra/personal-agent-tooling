package main

import (
	"os"

	search "github.com/obra/personal-agent-tooling/internal/search"
)

func main() {
	os.Exit(search.NewTool().Run(nil, os.Args[1:]...))
}
