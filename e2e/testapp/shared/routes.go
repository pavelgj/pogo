// Package shared is the testapp's UI: routes, pages and RPC definitions used by both
// the server and the WASM client. The e2e suite drives it in Chrome, so elements the
// tests touch carry data-testid attributes.
package shared

import (
	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/wire"
)

// Session is per-request app data: who is signed in, plus the X-Client-Token header
// the client sent (set by rpc.SetHeaderProvider), echoed back so tests can see it.
type Session struct {
	User        string `json:"user"`
	ClientToken string `json:"clientToken"`
}

// Flags is a second app data spec, to show that several compose.
type Flags struct {
	Beta bool `json:"beta"`
}

// Prefs is client-mutable app data: the server loads it from a cookie, and the
// theme toggle updates it in place with app.UseSetAppData after saving.
type Prefs struct {
	Theme string `json:"theme"` // "dark" or "light"
}

var (
	SessionData = app.DefineAppData[Session]("session")
	FlagsData   = app.DefineAppData[Flags]("flags")
	PrefsData   = app.DefineAppData[Prefs]("prefs")
)

type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type HomeProps struct {
	Greeting string `json:"greeting"`
	// ScriptBreaker would end the inline props <script> if SSR didn't escape it.
	ScriptBreaker string `json:"scriptBreaker"`
	Items         []Item `json:"items"`
	// RenderedAtMs is the server's clock, shown in the browser's zone by LocalTime.
	RenderedAtMs int64 `json:"renderedAtMs"`
}

type ItemProps struct {
	ID string `json:"id"` // the decoded :id param, as the server saw it
}

type LoginProps struct {
	Next string `json:"next"`
}

type AccountProps struct {
	Secret      string `json:"secret"`
	ClientToken string `json:"clientToken"` // as seen by the route loader
}

// Payload exercises wire edge cases on both SSR props and an RPC round trip.
type Payload struct {
	Text     string          `json:"text"`
	Bytes    []byte          `json:"bytes"`
	Raw      wire.RawMessage `json:"raw"`
	NilSlice []string        `json:"nilSlice"`
	Empty    []string        `json:"empty"`
	Labels   map[string]int  `json:"labels"`
	Large    int64           `json:"large"`
	Note     *string         `json:"note,omitempty"`
	Secret   string          `json:"-"`
}

type LabProps struct {
	Initial Payload `json:"initial"`
	// Preview seeds the preview-theme select from ?preview=.
	Preview string `json:"preview"`
	// CancelledLoads counts ?slowMs= loads whose navigation was superseded.
	CancelledLoads int `json:"cancelledLoads"`
}

// Route titles are bare; Layout's UseTitleTemplate appends " - testapp".
var (
	HomeRoute = app.DefineRoute("/", "Home", HomePage).
			WithHead(func(p HomeProps) app.Head {
			return app.Head{
				Title:       "Home",
				Description: "Hello, " + p.Greeting,
				Meta:        map[string]string{"og:title": "testapp home"},
			}
		})
	FormsRoute    = app.DefineRoute("/forms", "Forms", FormsPage)
	BoundaryRoute = app.DefineRoute("/boundary", "Error boundary", BoundaryPage)
	ItemRoute     = app.DefineRoute("/items/:id", "Item", ItemPage).
			WithHead(func(p ItemProps) app.Head { return app.Head{Title: "Item " + p.ID} })
	BoomRoute    = app.DefineRoute("/boom", "Boom", BoomPage)
	LoginRoute   = app.DefineRoute("/login", "Sign in", LoginPage)
	AccountRoute = app.DefineRoute("/account", "Account", AccountPage)
	LabRoute     = app.DefineRoute("/lab", "Lab", LabPage)
	InteropRoute = app.DefineRoute("/interop", "Interop", InteropPage)
	AboutRoute   = app.DefineRoute("/about", "About", AboutPage)
)

var Routes = app.Routes(
	HomeRoute, FormsRoute, BoundaryRoute, ItemRoute, BoomRoute,
	LoginRoute, AccountRoute, LabRoute, InteropRoute, AboutRoute, LiveRoute,
	StreamRoute,
)

type LoginReq struct {
	User string `json:"user"`
}

type LogoutReq struct{}

type LogoutResp struct {
	OK bool `json:"ok"`
}

var (
	LoginRPC  = rpc.Define[LoginReq, Session]("POST", "/api/login")
	LogoutRPC = rpc.Define[LogoutReq, LogoutResp]("POST", "/api/logout")
	EchoRPC   = rpc.Define[Payload, Payload]("POST", "/api/echo")
	// SavePrefsRPC persists prefs in PrefsCookie and returns what was stored.
	SavePrefsRPC = rpc.Define[Prefs, Prefs]("POST", "/api/prefs")
)

// SessionCookie is the session cookie name. The value is the user name; a real app
// would store an opaque session ID.
const SessionCookie = "testapp_session"

// PrefsCookie holds Prefs.Theme.
const PrefsCookie = "testapp_theme"

// clientToken is what the client sends as X-Client-Token (see cmd/client).
var clientToken = "initial-token"

func ClientToken() string       { return clientToken }
func SetClientToken(tok string) { clientToken = tok }
