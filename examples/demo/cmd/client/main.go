//go:build js && wasm

package main

import (
	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/examples/demo/shared"
)

func main() {
	client := app.NewClient(shared.Layout)
	client.SetNotFoundView(shared.NotFoundPage)
	client.RegisterAppData(shared.SiteData)
	client.Register(shared.HomeRoute)
	client.Register(shared.TodosRoute)
	client.Register(shared.TodoDetailRoute)
	client.Register(shared.AboutRoute)

	client.Hydrate("#app")
}
