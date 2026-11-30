package main

import (
	"fmt"
	"os"

	"github.com/cheatsnake/minitower/internal/app"
)

// version is set at build time:
// go build -ldflags "-X main.version=v1.2.3".
var version = "dev"

func main() {
	for _, arg := range os.Args[1:] {
		if arg == "--version" || arg == "-v" {
			fmt.Println("minitower", version)
			return
		}
	}

	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "minitower:", err)
		os.Exit(1)
	}
}
