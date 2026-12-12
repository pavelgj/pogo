package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/examples/demo/shared"
	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
)

type todoStore struct {
	mu    sync.Mutex
	seq   int
	items []shared.Todo
}

func newTodoStore() *todoStore {
	return &todoStore{
		seq: 3,
		items: []shared.Todo{
			{ID: "1", Title: "Build VDOM and hooks in Go", Done: true},
			{ID: "2", Title: "Hydrate SSR HTML in WASM", Done: false},
			{ID: "3", Title: "Ship zero-JS dev & build tooling", Done: false},
		},
	}
}

func (s *todoStore) List() []shared.Todo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]shared.Todo, len(s.items))
	copy(out, s.items)
	return out
}

func (s *todoStore) Get(id string) (shared.Todo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.items {
		if t.ID == id {
			return t, true
		}
	}
	return shared.Todo{}, false
}

func (s *todoStore) Add(title string) (shared.Todo, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return shared.Todo{}, rpc.StatusError(http.StatusUnprocessableEntity, "title is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	t := shared.Todo{ID: fmt.Sprintf("%d", s.seq), Title: title}
	s.items = append(s.items, t)
	return t, nil
}

func (s *todoStore) Toggle(id string) (shared.Todo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			s.items[i].Done = !s.items[i].Done
			return s.items[i], nil
		}
	}
	return shared.Todo{}, rpc.StatusError(http.StatusNotFound, "todo not found")
}

func (s *todoStore) Delete(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			s.items = append(s.items[:i], s.items[i+1:]...)
			return true
		}
	}
	return false
}

// document customizes the HTML around the app. It is server-only, so it lives here
// rather than in shared/. d.Asset resolves the content-hashed URL in prod builds.
func document(c *ui.Ctx, d app.DocumentParts) ui.Node {
	return ui.Html(ui.Lang("en"), d.HTMLAttrs,
		ui.Head(d.Head,
			ui.Meta(ui.Name("theme-color"), ui.Attr("content", "#0f1115")),
			ui.Link(ui.Rel("icon"), ui.Type("image/svg+xml"), ui.Href(d.Asset("/public/favicon.svg"))),
		),
		ui.Body(d.BodyAttrs, d.App, d.Scripts),
	)
}

func main() {
	store := newTodoStore()

	srv := app.NewServer(app.ServerConfig{
		Layout:       shared.Layout,
		Stylesheets:  []string{"/public/styles.css"},
		NotFoundView: shared.NotFoundPage,
		Routes:       shared.Routes,
		Document:     document,
	})

	srv.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Powered-By", "pogo")
			next.ServeHTTP(w, r)
		})
	})

	// Global app data, refreshed on every page load and client navigation.
	srv.HandleAppData(shared.SiteData, func(ctx context.Context, r *http.Request) (shared.SiteInfo, error) {
		open := 0
		for _, t := range store.List() {
			if !t.Done {
				open++
			}
		}
		return shared.SiteInfo{OpenTodos: open}, nil
	})

	// SSR page routes + server data loaders.
	srv.HandleRoute(shared.HomeRoute, func(ctx context.Context, r *http.Request) (shared.HomeProps, error) {
		return shared.HomeProps{
			InitialCount: 3,
			ServerTime:   time.Now().Format(time.TimeOnly),
		}, nil
	})

	srv.HandleRoute(shared.TodosRoute, func(ctx context.Context, r *http.Request) (shared.TodosProps, error) {
		return shared.TodosProps{Items: store.List()}, nil
	})

	srv.HandleRoute(shared.TodoDetailRoute, func(ctx context.Context, r *http.Request) (shared.TodoDetailProps, error) {
		item, ok := store.Get(app.Param(r, "id"))
		if !ok {
			return shared.TodoDetailProps{}, app.NotFound()
		}
		return shared.TodoDetailProps{Item: item}, nil
	})

	srv.HandleRoute(shared.AboutRoute, func(ctx context.Context, r *http.Request) (shared.AboutProps, error) {
		return shared.AboutProps{GoVersion: runtime.Version()}, nil
	})

	srv.HandleRoute(shared.InteropRoute, nil)

	// Typed JSON RPC endpoints.
	srv.HandleRPC(shared.CreateTodoRPC, func(ctx context.Context, req shared.CreateTodoReq) (shared.Todo, error) {
		return store.Add(req.Title)
	})

	srv.HandleRPC(shared.ToggleTodoRPC, func(ctx context.Context, req shared.ToggleTodoReq) (shared.Todo, error) {
		return store.Toggle(req.ID)
	})

	srv.HandleRPC(shared.DeleteTodoRPC, func(ctx context.Context, req shared.DeleteTodoReq) (shared.DeleteTodoResp, error) {
		return shared.DeleteTodoResp{Deleted: store.Delete(req.ID)}, nil
	})

	log.Fatal(srv.ListenAndServe())
}
