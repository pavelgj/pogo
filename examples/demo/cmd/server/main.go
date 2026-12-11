package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"goui/app"
	"goui/examples/demo/shared"
	"goui/rpc"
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

func (s *todoStore) Add(title string) (shared.Todo, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return shared.Todo{}, errors.New("title is required")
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
	return shared.Todo{}, errors.New("todo not found")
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

func main() {
	store := newTodoStore()

	srv := app.NewServer(app.ServerConfig{
		Layout:      shared.Layout,
		Stylesheets: []string{"/public/styles.css"},
	})

	// SSR page routes + server data loaders.
	app.HandleRoute(srv, shared.HomeRoute, func(ctx context.Context, r *http.Request) (shared.HomeProps, error) {
		return shared.HomeProps{
			InitialCount: 3,
			ServerTime:   time.Now().Format(time.TimeOnly),
		}, nil
	})

	app.HandleRoute(srv, shared.TodosRoute, func(ctx context.Context, r *http.Request) (shared.TodosProps, error) {
		return shared.TodosProps{Items: store.List()}, nil
	})

	app.HandleRoute(srv, shared.AboutRoute, func(ctx context.Context, r *http.Request) (shared.AboutProps, error) {
		return shared.AboutProps{GoVersion: runtime.Version()}, nil
	})

	// Typed JSON RPC endpoints.
	rpc.Handle(srv.Mux(), shared.CreateTodoRPC, func(ctx context.Context, req shared.CreateTodoReq) (shared.Todo, error) {
		return store.Add(req.Title)
	})

	rpc.Handle(srv.Mux(), shared.ToggleTodoRPC, func(ctx context.Context, req shared.ToggleTodoReq) (shared.Todo, error) {
		return store.Toggle(req.ID)
	})

	rpc.Handle(srv.Mux(), shared.DeleteTodoRPC, func(ctx context.Context, req shared.DeleteTodoReq) (shared.DeleteTodoResp, error) {
		return shared.DeleteTodoResp{Deleted: store.Delete(req.ID)}, nil
	})

	log.Fatal(srv.ListenAndServe())
}
