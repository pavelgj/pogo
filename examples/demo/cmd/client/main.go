//go:build js && wasm

package main

import (
	"goui/app"
	"goui/examples/demo/shared"
)

func main() {
	client := app.NewClient(shared.Layout)
	app.RegisterClientRoute(client, shared.HomeRoute)
	app.RegisterClientRoute(client, shared.TodosRoute)
	app.RegisterClientRoute(client, shared.AboutRoute)

	client.Hydrate("#app")
}
