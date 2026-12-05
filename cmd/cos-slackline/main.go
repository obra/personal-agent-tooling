package main

import (
	"os"

	slackline "github.com/obra/personal-agent-tooling/internal/slackline"
)

func main() {
	os.Exit(slackline.NewTool().Run(nil, os.Args[1:]...))
}
