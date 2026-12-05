package main

import (
	"os"

	vault "github.com/obra/personal-agent-tooling/internal/vault"
)

func main() {
	os.Exit(vault.NewTool().Run(nil, os.Args[1:]...))
}
