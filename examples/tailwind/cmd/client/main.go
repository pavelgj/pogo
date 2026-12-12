//go:build js && wasm

package main

import (
	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/examples/tailwind/shared"
)

func main() {
	client := app.NewClient(nil)
	client.Register(shared.Routes...)
	client.Hydrate("#app")
}
