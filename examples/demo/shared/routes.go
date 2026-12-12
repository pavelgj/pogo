package shared

import (
	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/rpc"
)

// Domain types shared directly between Go server and Go WASM client.

type Todo struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

type HomeProps struct {
	InitialCount int    `json:"initialCount"`
	ServerTime   string `json:"serverTime"`
}

type TodosProps struct {
	Items []Todo `json:"items"`
}

type TodoDetailProps struct {
	Item Todo `json:"item"`
}

type AboutProps struct {
	GoVersion string `json:"goVersion"`
}

// SiteInfo is global app data: loaded on every SSR request and client navigation and
// readable from Layout or any page via app.UseAppData, without threading it through props.
type SiteInfo struct {
	OpenTodos int `json:"openTodos"`
}

var SiteData = app.DefineAppData[SiteInfo]("site")

// Page routes shared between SSR server and client-side router.
var (
	HomeRoute  = app.DefineRoute("/", "Home - pogo", HomePage)
	TodosRoute = app.DefineRoute("/todos", "Todos - pogo", TodosPage)

	TodoDetailRoute = app.DefineRoute("/todos/:id", "Todo - pogo", TodoDetailPage).
			WithHead(func(p TodoDetailProps) app.Head {
			return app.Head{
				Title:       p.Item.Title + " - pogo",
				Description: "Details for todo #" + p.Item.ID,
				// og:* keys render as <meta property=...>; others as <meta name=...>.
				Meta: map[string]string{"og:title": p.Item.Title},
			}
		})

	AboutRoute = app.DefineRoute("/about", "About - pogo", AboutPage)

	// Prop-less page: the server registers it with a nil loader.
	InteropRoute = app.DefineRoute("/interop", "JS interop - pogo", InteropPage)
)

// Routes is the single list both sides register from: the client router via
// client.Register(Routes...) and the server via ServerConfig.Routes, which panics at
// startup if any listed route lacks a srv.HandleRoute.
var Routes = app.Routes(HomeRoute, TodosRoute, TodoDetailRoute, AboutRoute, InteropRoute)

// Typed RPC endpoints shared between server handlers and client fetch calls.
type CreateTodoReq struct {
	Title string `json:"title"`
}

type ToggleTodoReq struct {
	ID string `json:"id"`
}

type DeleteTodoReq struct {
	ID string `json:"id"`
}

type DeleteTodoResp struct {
	Deleted bool `json:"deleted"`
}

var (
	CreateTodoRPC = rpc.Define[CreateTodoReq, Todo]("POST", "/api/todos")
	ToggleTodoRPC = rpc.Define[ToggleTodoReq, Todo]("POST", "/api/todos/toggle")
	DeleteTodoRPC = rpc.Define[DeleteTodoReq, DeleteTodoResp]("POST", "/api/todos/delete")
)
