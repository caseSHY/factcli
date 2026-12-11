// Command facts is the deterministic fact synchronization CLI.
package main

import (
	"os"

	"facts/internal/cli"
)

// version is injected at release build time with
// -ldflags "-X main.version=0.0.1.a".
var version = "0.0.1.a"

func main() {
	os.Exit(cli.Run(os.Args[1:], version, os.Stdout, os.Stderr))
}
