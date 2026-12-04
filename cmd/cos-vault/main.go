package main

import (
	"os"

	vault "github.com/obra/cos-kit/internal/vault"
)

func main() {
	os.Exit(vault.NewTool().Run(nil, os.Args[1:]...))
}
