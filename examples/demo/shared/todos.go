package shared

import (
	"context"
	"strings"

	"goui/ui"
)

type todoFilter string

const (
	filterAll    todoFilter = "all"
	filterActive todoFilter = "active"
	filterDone   todoFilter = "done"
)

func TodosPage(c *ui.Ctx, props TodosProps) ui.Node {
	items, updateItems := ui.UseStateFunc(c, props.Items)
	draft, setDraft := ui.UseState(c, "")
	filter, setFilter := ui.UseState(c, filterAll)
	errMsg, setErrMsg := ui.UseState(c, "")
	busy, setBusy := ui.UseState(c, false)

	visible := ui.UseMemo(c, func() []Todo {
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

	addTodo := func() {
		title := strings.TrimSpace(draft)
		if title == "" || busy {
			return
		}
		setBusy(true)
		setErrMsg("")
		go func() {
			created, err := CreateTodoRPC.Call(context.Background(), CreateTodoReq{Title: title})
			setBusy(false)
			if err != nil {
				setErrMsg(err.Error())
				return
			}
			updateItems(func(prev []Todo) []Todo {
				return append(append([]Todo(nil), prev...), created)
			})
			setDraft("")
		}()
	}

	toggleTodo := func(id string) {
		go func() {
			updated, err := ToggleTodoRPC.Call(context.Background(), ToggleTodoReq{ID: id})
			if err != nil {
				setErrMsg(err.Error())
				return
			}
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
		}()
	}

	deleteTodo := func(id string) {
		go func() {
			_, err := DeleteTodoRPC.Call(context.Background(), DeleteTodoReq{ID: id})
			if err != nil {
				setErrMsg(err.Error())
				return
			}
			updateItems(func(prev []Todo) []Todo {
				next := make([]Todo, 0, len(prev))
				for _, t := range prev {
					if t.ID != id {
						next = append(next, t)
					}
				}
				return next
			})
		}()
	}

	filterBtn := func(f todoFilter, label string) ui.Node {
		return ui.Button(
			ui.Class("chip"),
			ui.IfItem(filter == f, ui.Class("active")),
			ui.OnClick(func() { setFilter(f) }),
			ui.Text(label),
		)
	}

	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Text("Todos")),
		ui.Form(ui.Class("row"), ui.OnSubmit(addTodo),
			ui.Input(
				ui.Class("input"),
				ui.Type("text"),
				ui.Placeholder("What needs doing?"),
				ui.Value(draft),
				ui.OnInput(setDraft),
			),
			ui.Button(
				ui.Class("btn primary"),
				ui.Type("submit"),
				ui.Disabled(busy || strings.TrimSpace(draft) == ""),
				ui.Text("Add"),
			),
		),
		ui.If(errMsg != "", ui.P(ui.Class("error"), ui.Text(errMsg))),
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
						ui.Label(ui.Class("todo-label"),
							ui.Input(
								ui.Type("checkbox"),
								ui.Checked(t.Done),
								ui.OnCheck(func(_ bool) { toggleTodo(t.ID) }),
							),
							ui.Span(
								ui.IfItem(t.Done, ui.Class("done")),
								ui.Text(t.Title),
							),
						),
						ui.Button(
							ui.Class("btn ghost small"),
							ui.OnClick(func() { deleteTodo(t.ID) }),
							ui.Text("Delete"),
						),
					)
				}),
			),
		),
	)
}
