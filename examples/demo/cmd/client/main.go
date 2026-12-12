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
	client.Register(shared.Routes...)

	client.Hydrate("#app")
}
