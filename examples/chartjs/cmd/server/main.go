package main

import (
	"context"
	"log"
	"net/http"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/examples/chartjs/shared"
)

func main() {
	srv := app.NewServer(app.ServerConfig{
		Routes:      shared.Routes,
		Stylesheets: []string{"/public/styles.css"},
	})

	// Chart.js itself is loaded by the chart component (jsi.UseScript), so the document
	// needs no extra <script> tag.
	srv.HandleRoute(shared.VotesRoute, func(ctx context.Context, r *http.Request) (shared.VotesProps, error) {
		return shared.VotesProps{
			Labels: []string{"Red", "Blue", "Yellow", "Green", "Purple", "Orange"},
			Votes:  []float64{12, 19, 3, 5, 2, 3},
		}, nil
	})

	log.Fatal(srv.ListenAndServe())
}
