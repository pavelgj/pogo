// Command server is the testapp's server: loaders, RPCs, app data, a custom document
// and a session middleware. The e2e suite builds it with `pogo build` and drives it in
// Chrome.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/e2e/testapp/shared"
	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/wire"
)

type sessionKey struct{}

// session is what the middleware extracts from each request.
type session struct {
	user        string
	clientToken string
}

func sessionFrom(ctx context.Context) session {
	s, _ := ctx.Value(sessionKey{}).(session)
	return s
}

// withSession runs for every request (pages, data fetches, RPCs and assets).
func withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := session{clientToken: r.Header.Get("X-Client-Token")}
		if c, err := r.Cookie(shared.SessionCookie); err == nil {
			s.user = c.Value
		}
		w.Header().Set("X-Middleware", "on")
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, s)))
	})
}

func document(c *ui.Ctx, d app.DocumentParts) ui.Node {
	// HTMLAttrs and BodyAttrs carry app.UseRootAttr / app.UseBodyAttr values
	// (the theme), so a custom document must spread them.
	return ui.Html(ui.Lang("en"), d.HTMLAttrs,
		ui.Head(d.Head,
			ui.Link(ui.Rel("icon"), ui.Type("image/svg+xml"), ui.Href(d.Asset("/public/logo.svg"))),
			ui.Script(ui.UnsafeHTML(`window.__docBoot = "ready";`)),
		),
		ui.Body(ui.Class("testapp-body"), d.BodyAttrs, d.App, d.Scripts),
	)
}

func main() {
	srv := app.NewServer(app.ServerConfig{
		Layout:       shared.Layout,
		Stylesheets:  []string{"/public/styles.css", "/public/generated.css"},
		NotFoundView: shared.NotFoundPage,
		ErrorView:    shared.ErrorPage,
		Routes:       shared.Routes,
		Document:     document,
	})
	srv.Use(withSession)

	srv.HandleAppData(shared.SessionData, func(ctx context.Context, r *http.Request) (shared.Session, error) {
		s := sessionFrom(ctx)
		return shared.Session{User: s.user, ClientToken: s.clientToken}, nil
	})
	srv.HandleAppData(shared.FlagsData, func(ctx context.Context, r *http.Request) (shared.Flags, error) {
		return shared.Flags{Beta: true}, nil
	})
	srv.HandleAppData(shared.PrefsData, func(ctx context.Context, r *http.Request) (shared.Prefs, error) {
		if c, err := r.Cookie(shared.PrefsCookie); err == nil && c.Value == "light" {
			return shared.Prefs{Theme: "light"}, nil
		}
		return shared.Prefs{Theme: "dark"}, nil
	})

	srv.HandleRoute(shared.HomeRoute, func(ctx context.Context, r *http.Request) (shared.HomeProps, error) {
		return shared.HomeProps{
			Greeting:      "pogo",
			ScriptBreaker: `</script><script>window.__xss = true</script>`,
			Items:         []shared.Item{{ID: "a", Name: "Alpha"}, {ID: "b", Name: "Bravo"}, {ID: "c", Name: "Charlie"}},
			RenderedAtMs:  time.Now().UnixMilli(),
		}, nil
	})
	srv.HandleRoute(shared.ItemRoute, func(ctx context.Context, r *http.Request) (shared.ItemProps, error) {
		id := app.Param(r, "id")
		if id == "missing" {
			return shared.ItemProps{}, app.NotFound()
		}
		return shared.ItemProps{ID: id}, nil
	})
	srv.HandleRoute(shared.BoomRoute, func(ctx context.Context, r *http.Request) (struct{}, error) {
		if r.URL.Query().Get("mode") == "panic" {
			// The server recovers panics into a masked 500, and client navigation
			// still renders the ErrorView in place.
			panic("loader bug: password=hunter2")
		}
		// Untyped errors are masked in prod, so the password never reaches the browser.
		return struct{}{}, errors.New("db password=hunter2")
	})
	srv.HandleRoute(shared.LoginRoute, func(ctx context.Context, r *http.Request) (shared.LoginProps, error) {
		return shared.LoginProps{Next: r.URL.Query().Get("next")}, nil
	})
	srv.HandleRoute(shared.AccountRoute, func(ctx context.Context, r *http.Request) (shared.AccountProps, error) {
		s := sessionFrom(ctx)
		if s.user == "" {
			return shared.AccountProps{}, app.Redirect("/login?next=/account")
		}
		return shared.AccountProps{Secret: "LAUNCH-42", ClientToken: s.clientToken}, nil
	})
	// /lab?slowMs=N delays the loader so tests can supersede the navigation;
	// labCancelled counts loads that saw the client abort.
	var labCancelled atomic.Int64
	srv.HandleRoute(shared.LabRoute, func(ctx context.Context, r *http.Request) (shared.LabProps, error) {
		q := r.URL.Query()
		if ms, _ := strconv.Atoi(q.Get("slowMs")); ms > 0 {
			select {
			case <-ctx.Done():
				labCancelled.Add(1)
				return shared.LabProps{}, ctx.Err()
			case <-time.After(time.Duration(min(ms, 5000)) * time.Millisecond):
			}
		}
		return shared.LabProps{
			Preview:        q.Get("preview"),
			CancelledLoads: int(labCancelled.Load()),
			Initial: shared.Payload{
				Text:     "héllo <b>",
				Bytes:    []byte{0, 1, 2, 255},
				Raw:      wire.RawMessage(`{"k":[1,2]}`),
				NilSlice: nil,
				Empty:    []string{},
				Labels:   map[string]int{"a": 1, "b": 2},
				Large:    shared.LargeInt,
				Secret:   "server-only",
			},
		}, nil
	})
	// /live: loaderRuns shows whether a navigation ran the loader, statsSeq counts
	// RPC calls so polling is observable.
	var loaderRuns, statsSeq atomic.Int64
	srv.HandleRoute(shared.LiveRoute, func(ctx context.Context, r *http.Request) (shared.LiveProps, error) {
		sort := r.URL.Query().Get("sort")
		if sort == "" {
			sort = "name"
		}
		return shared.LiveProps{
			Stats:      shared.Stats{Sort: sort, Seq: int(statsSeq.Add(1))},
			LoaderRuns: int(loaderRuns.Add(1)),
		}, nil
	})
	srv.HandleRPC(shared.StatsRPC, func(ctx context.Context, req shared.StatsReq) (shared.Stats, error) {
		return shared.Stats{Sort: req.Sort, Seq: int(statsSeq.Add(1))}, nil
	})
	// /stream: counts with a delay per chunk. Errors before the first chunk keep
	// their status; later ones arrive in-band. streamCancelled counts handlers
	// that saw their client go away.
	var streamCancelled atomic.Int64
	srv.HandleStream(shared.CountRPC, func(ctx context.Context, req shared.CountReq, send func(shared.CountChunk) error) (shared.CountResp, error) {
		if req.N <= 0 {
			return shared.CountResp{}, rpc.StatusError(http.StatusUnprocessableEntity, "n must be positive")
		}
		total := 0
		for i := 1; i <= req.N; i++ {
			if i == req.FailAt {
				return shared.CountResp{}, rpc.StatusError(http.StatusConflict, fmt.Sprintf("failed at %d", i))
			}
			select {
			case <-ctx.Done():
				streamCancelled.Add(1)
				return shared.CountResp{}, ctx.Err()
			case <-time.After(time.Duration(req.DelayMs) * time.Millisecond):
			}
			if err := send(shared.CountChunk{N: i}); err != nil {
				streamCancelled.Add(1)
				return shared.CountResp{}, err
			}
			total += i
		}
		return shared.CountResp{Total: total}, nil
	})
	srv.HandleRPC(shared.StreamStatusRPC, func(ctx context.Context, _ shared.StreamStatusReq) (shared.StreamStatus, error) {
		return shared.StreamStatus{Cancelled: int(streamCancelled.Load())}, nil
	})
	srv.HandleRoute(shared.StreamRoute, nil)
	srv.HandleRoute(shared.FormsRoute, nil)
	srv.HandleRoute(shared.BoundaryRoute, nil)
	srv.HandleRoute(shared.InteropRoute, nil)
	srv.HandleRoute(shared.AboutRoute, nil)

	srv.HandleRPC(shared.LoginRPC, func(ctx context.Context, req shared.LoginReq) (shared.Session, error) {
		if req.User == "" {
			return shared.Session{}, rpc.StatusError(http.StatusUnprocessableEntity, "user is required")
		}
		rpc.SetCookie(ctx, &http.Cookie{
			Name: shared.SessionCookie, Value: req.User, Path: "/",
			HttpOnly: true, SameSite: http.SameSiteLaxMode,
		})
		return shared.Session{User: req.User}, nil
	})
	srv.HandleRPC(shared.LogoutRPC, func(ctx context.Context, _ shared.LogoutReq) (shared.LogoutResp, error) {
		rpc.SetCookie(ctx, &http.Cookie{Name: shared.SessionCookie, Path: "/", MaxAge: -1, HttpOnly: true})
		return shared.LogoutResp{OK: true}, nil
	})
	srv.HandleRPC(shared.EchoRPC, func(ctx context.Context, req shared.Payload) (shared.Payload, error) {
		return req, nil
	})
	srv.HandleRPC(shared.SavePrefsRPC, func(ctx context.Context, req shared.Prefs) (shared.Prefs, error) {
		if req.Theme != "dark" && req.Theme != "light" {
			return shared.Prefs{}, rpc.StatusError(http.StatusUnprocessableEntity, "theme must be dark or light")
		}
		rpc.SetCookie(ctx, &http.Cookie{
			Name: shared.PrefsCookie, Value: req.Theme, Path: "/",
			SameSite: http.SameSiteLaxMode,
		})
		return req, nil
	})

	log.Fatal(srv.ListenAndServe())
}
