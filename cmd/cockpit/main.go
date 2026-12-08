package main

import (
	"context"
	"os"

	"github.com/ebdonato/cockpit-board/internal/launcher"
)

var version = "0.1.0"

func main() {
	code := launcher.Run(context.Background(), os.Args[1:], launcher.Deps{
		Version: version,
	})
	if code != 0 {
		os.Exit(code)
	}
}
