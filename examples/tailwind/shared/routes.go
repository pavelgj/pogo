package shared

import "github.com/pavelgj/pogo/app"

type Plan struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Price    int      `json:"price"`
	Features []string `json:"features"`
}

type HomeProps struct {
	Plans []Plan `json:"plans"`
}

var HomeRoute = app.DefineRoute("/", "pogo + Tailwind", HomePage)

var Routes = app.Routes(HomeRoute)
