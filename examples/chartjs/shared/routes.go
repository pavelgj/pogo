package shared

import "github.com/pavelgj/pogo/app"

// VotesProps is loaded on the server and hydrates the page.
type VotesProps struct {
	Labels []string  `json:"labels"`
	Votes  []float64 `json:"votes"`
}

var VotesRoute = app.DefineRoute("/", "pogo + Chart.js", VotesPage)

var Routes = app.Routes(VotesRoute)
