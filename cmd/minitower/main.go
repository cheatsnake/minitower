// Command minitower is a TUI tool that helps users secure their Linux
// servers. Phase 1 shows the interface skeleton with placeholder screens.
package main

import (
	"fmt"
	"os"

	"github.com/cheatsnake/minitower/internal/app"
)

func main() {
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "minitower:", err)
		os.Exit(1)
	}
}
