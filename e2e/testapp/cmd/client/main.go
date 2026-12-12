//go:build js && wasm

package main

import (
	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/e2e/testapp/shared"
	"github.com/pavelgj/pogo/rpc"
)

func main() {
	client := app.NewClient(shared.Layout)
	client.SetNotFoundView(shared.NotFoundPage)
	client.SetErrorView(shared.ErrorPage)
	client.RegisterAppData(shared.SessionData)
	client.RegisterAppData(shared.FlagsData)
	client.RegisterAppData(shared.PrefsData)
	// Sent with RPCs and client-side route data fetches.
	rpc.SetHeaderProvider(func() map[string]string {
		return map[string]string{"X-Client-Token": shared.ClientToken()}
	})
	client.Register(shared.Routes...)
	client.Hydrate("#app")
}
