package shared

import (
	"context"
	"strings"
	"testing"

	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

func TestTodosPageWithMockedRPC(t *testing.T) {
	rpc.Mock(t, CreateTodoRPC, func(_ context.Context, req CreateTodoReq) (Todo, error) {
		return Todo{ID: "42", Title: req.Title, Done: false}, nil
	})
	rpc.Mock(t, ToggleTodoRPC, func(_ context.Context, req ToggleTodoReq) (Todo, error) {
		return Todo{ID: req.ID, Title: "First task", Done: true}, nil
	})
	rpc.Mock(t, DeleteTodoRPC, func(_ context.Context, req DeleteTodoReq) (DeleteTodoResp, error) {
		return DeleteTodoResp{Deleted: true}, nil
	})

	initial := TodosProps{
		Items: []Todo{
			{ID: "1", Title: "First task", Done: false},
		},
	}

	screen := uitest.Hydrate(ui.C(TodosPage, initial))

	// Add a new todo via controlled input + form submit + rpc.UseMutation.
	screen.ByTestID("todo-input").Input("Ship v0.1")
	screen.ByTag("form").Submit()

	if !strings.Contains(screen.Text(), "Ship v0.1") {
		t.Fatalf("expected added todo in DOM, got %q", screen.Text())
	}
	if !screen.ByTestID("todo-input").IsFocused() {
		t.Fatal("expected input ref to be re-focused after adding todo")
	}

	// Toggle item 1 to done, then filter to Done.
	screen.ByTestID("toggle-1").Check(true)
	screen.ByTestID("filter-done").Click()
	if !strings.Contains(screen.Text(), "First task") || strings.Contains(screen.Text(), "Ship v0.1") {
		t.Fatalf("expected only done task shown, got %q", screen.Text())
	}

	// Delete item 1.
	screen.ByTestID("delete-1").Click()
	if !strings.Contains(screen.Text(), "No matching todos.") {
		t.Fatalf("expected empty state after delete, got %q", screen.Text())
	}
}
