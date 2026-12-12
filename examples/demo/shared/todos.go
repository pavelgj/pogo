package shared

import (
	"strings"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
)

type todoFilter string

const (
	filterAll    todoFilter = "all"
	filterActive todoFilter = "active"
	filterDone   todoFilter = "done"
)

func parseFilter(raw string) todoFilter {
	switch todoFilter(raw) {
	case filterActive:
		return filterActive
	case filterDone:
		return filterDone
	default:
		return filterAll
	}
}

func TodosPage(c *ui.Ctx, props TodosProps) ui.Node {
	router := app.UseRouter(c)
	items, updateItems := c.UseStateFunc(props.Items)
	draft, setDraft := c.UseState("")
	filter, setFilter := c.UseState(parseFilter(router.Query.Get("filter")))
	inputRef := c.UseDOMRef()

	create := rpc.UseMutation(c, CreateTodoRPC)
	toggle := rpc.UseMutation(c, ToggleTodoRPC)
	remove := rpc.UseMutation(c, DeleteTodoRPC)

	visible := c.UseMemo(func() []Todo {
		out := make([]Todo, 0, len(items))
		for _, t := range items {
			if filter == filterActive && t.Done {
				continue
			}
			if filter == filterDone && !t.Done {
				continue
			}
			out = append(out, t)
		}
		return out
	}, items, filter)

	var activeErr error
	switch {
	case create.Err != nil:
		activeErr = create.Err
	case toggle.Err != nil:
		activeErr = toggle.Err
	case remove.Err != nil:
		activeErr = remove.Err
	}

	addTodo := func() {
		title := strings.TrimSpace(draft)
		if title == "" || create.Pending {
			return
		}
		create.Run(CreateTodoReq{Title: title}, func(created Todo) {
			updateItems(func(prev []Todo) []Todo {
				return append(append([]Todo(nil), prev...), created)
			})
			setDraft("")
			inputRef.Focus()
		})
	}

	toggleTodo := func(id string) {
		toggle.Run(ToggleTodoReq{ID: id}, func(updated Todo) {
			updateItems(func(prev []Todo) []Todo {
				next := make([]Todo, len(prev))
				for i, t := range prev {
					if t.ID == updated.ID {
						next[i] = updated
					} else {
						next[i] = t
					}
				}
				return next
			})
		})
	}

	deleteTodo := func(id string) {
		remove.Run(DeleteTodoReq{ID: id}, func(_ DeleteTodoResp) {
			updateItems(func(prev []Todo) []Todo {
				next := make([]Todo, 0, len(prev))
				for _, t := range prev {
					if t.ID != id {
						next = append(next, t)
					}
				}
				return next
			})
		})
	}

	selectFilter := func(f todoFilter) {
		setFilter(f)
		// Keep the filter in the URL for reloads and sharing. Shallow skips the
		// loader: the list is already here, only the query changes.
		q := router.Query.With("filter", string(f))
		if f == filterAll {
			q = router.Query.Without("filter")
		}
		router.Replace(q.String(), app.Shallow())
	}

	filterBtn := func(f todoFilter, label string) ui.Node {
		return ui.Button(
			ui.Class("chip"),
			ui.Data("testid", "filter-"+string(f)),
			ui.IfItem(filter == f, ui.Class("active")),
			ui.OnClick(func() { selectFilter(f) }),
			ui.Text(label),
		)
	}

	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Text("Todos")),
		ui.Form(ui.Class("row"), ui.OnSubmit(addTodo),
			ui.Input(
				ui.Class("input"),
				ui.Data("testid", "todo-input"),
				ui.Type("text"),
				ui.Placeholder("What needs doing?"),
				ui.Value(draft),
				ui.AttachRef(inputRef),
				ui.OnInput(setDraft),
			),
			ui.Button(
				ui.Class("btn primary"),
				ui.Data("testid", "todo-add"),
				ui.Type("submit"),
				ui.Disabled(create.Pending || strings.TrimSpace(draft) == ""),
				ui.Text("Add"),
			),
		),
		ui.If(activeErr != nil, ui.P(ui.Class("error"), ui.Text(errText(activeErr)))),
		ui.Div(ui.Class("row"),
			filterBtn(filterAll, "All"),
			filterBtn(filterActive, "Active"),
			filterBtn(filterDone, "Done"),
			ui.Span(ui.Class("muted"), ui.Textf("%d shown", len(visible))),
		),
		ui.If(len(visible) == 0,
			ui.P(ui.Class("muted"), ui.Text("No matching todos.")),
		),
		ui.If(len(visible) > 0,
			ui.Ul(ui.Class("todo-list"),
				ui.Map(visible, func(t Todo, _ int) ui.Node {
					return ui.Li(ui.Key(t.ID), ui.Class("todo-item"),
						ui.Div(ui.Class("todo-label"),
							ui.Input(
								ui.Type("checkbox"),
								ui.Data("testid", "toggle-"+t.ID),
								ui.Checked(t.Done),
								ui.OnCheck(func(_ bool) { toggleTodo(t.ID) }),
							),
							app.Link("/todos/"+t.ID,
								ui.Class("todo-link"),
								ui.IfItem(t.Done, ui.Class("done")),
								ui.Text(t.Title),
							),
						),
						ui.Button(
							ui.Class("btn ghost small"),
							ui.Data("testid", "delete-"+t.ID),
							ui.OnClick(func() { deleteTodo(t.ID) }),
							ui.Text("Delete"),
						),
					)
				}),
			),
		),
	)
}

func TodoDetailPage(c *ui.Ctx, props TodoDetailProps) ui.Node {
	router := app.UseRouter(c)
	item, setItem := c.UseState(props.Item)
	toggle := rpc.UseMutation(c, ToggleTodoRPC)

	status := "Active"
	if item.Done {
		status = "Completed"
	}

	return ui.Section(ui.Class("stack"),
		app.Link("/todos", ui.Class("muted"), ui.Text("<- Back to Todos")),
		ui.H1(ui.Text(item.Title)),
		ui.Div(ui.Class("card"),
			ui.P(ui.Textf("ID: %s", item.ID)),
			ui.P(ui.Textf("Status: %s", status)),
			ui.Div(ui.Class("row"),
				ui.Button(
					ui.Class("btn primary"),
					ui.Disabled(toggle.Pending),
					ui.OnClick(func() {
						toggle.Run(ToggleTodoReq{ID: item.ID}, setItem)
					}),
					ui.Text("Toggle Status"),
				),
				ui.Button(
					ui.Class("btn ghost"),
					ui.OnClick(func() {
						if router.Reload != nil {
							router.Reload()
						}
					}),
					ui.Text("Reload from Server"),
				),
			),
		),
	)
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
