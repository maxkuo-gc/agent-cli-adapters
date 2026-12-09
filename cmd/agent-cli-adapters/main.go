// Command agent-cli-adapters answers Floci's cli backend with a local AI CLI.
package main

import (
	"os"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/cli"
)

// version is set at build time with -ldflags "-X main.version=1.2.3".
var version = "dev"

func main() { os.Exit(cli.Run(version, os.Args[1:])) }
