//go:build js && wasm

package main

import (
	"goui/app"
	"goui/examples/demo/shared"
)

func main() {
	client := app.NewClient(shared.Layout)
	client.Register(shared.HomeRoute)
	client.Register(shared.TodosRoute)
	client.Register(shared.AboutRoute)

	client.Hydrate("#app")
}
