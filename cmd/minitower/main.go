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
