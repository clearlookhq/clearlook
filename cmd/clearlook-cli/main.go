// clearlook-cli: the command line without the server, for a developer's own computer. It is
// installed as `platform`, the same name and commands as the server binary, but it is pure Go, so
// it builds for Mac, Windows and Linux from one machine (the server needs cgo for its event store).
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/clearlookhq/clearlook/internal/cli"
)

// set at release: -ldflags "-X main.version=0.1.0 -X main.commit=<sha> -X main.built=<date>"
var (
	version = "0.1.0-dev"
	commit  = "unknown"
	built   = "unknown"
)

func main() {
	cmd, args := "help", os.Args[1:]
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "version", "--version", "-v":
		fmt.Printf("platform %s (command line only)\ncommit   %s\nbuilt    %s\ngo       %s %s/%s\n", version, commit, built, runtime.Version(), runtime.GOOS, runtime.GOARCH)
		return
	case "help", "--help", "-h":
		fmt.Print(cli.Usage)
		return
	case "serve", "setup-link", "health", "repair", "backup-key", "restore", "doctor":
		fmt.Fprintf(os.Stderr, "platform: %s runs a server, and this is the command line only. To run your own server: https://docs.clearlook.dev/self-hosting\n", cmd)
		os.Exit(2)
	}
	ok, err := cli.Run(cmd, args, version)
	switch {
	case !ok:
		fmt.Fprint(os.Stderr, cli.Usage)
		os.Exit(2)
	case cli.ErrFailed(err):
		os.Exit(1) // a check failed and already said why
	case errors.Is(err, flag.ErrHelp):
		os.Exit(2)
	case err != nil:
		fmt.Fprintln(os.Stderr, "platform:", err)
		os.Exit(1)
	}
}
