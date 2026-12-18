package main

import (
	"log"

	"github.com/aravinth2094/goginx/app"
)

// version is set by goreleaser through -ldflags.
var version = "dev"

func main() {
	app.Version = version
	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
}
