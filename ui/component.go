package ui

import (
	"reflect"
	"sync/atomic"
)

var nextID atomic.Uint64

// fnTypeKey identifies a function component by its function pointer.
type fnTypeKey uintptr

// definedTypeKey identifies a component registered via Define without reflection.
type definedTypeKey uint64

type componentNode struct {
	typeKey any
	render  func(c *Ctx) Node
}

// C creates a stateful function component node with typed props.
// Each mounted component instance owns its own hook state and re-renders independently.
func C[P any](fn func(c *Ctx, props P) Node, props P) Node {
	return Node{
		kind: KindComponent,
		comp: &componentNode{
			typeKey: fnTypeKey(reflect.ValueOf(fn).Pointer()),
			render: func(c *Ctx) Node {
				return fn(c, props)
			},
		},
	}
}

// C0 creates a stateful function component node that takes no props.
func C0(fn func(c *Ctx) Node) Node {
	return Node{
		kind: KindComponent,
		comp: &componentNode{
			typeKey: fnTypeKey(reflect.ValueOf(fn).Pointer()),
			render:  fn,
		},
	}
}

// ComponentDef is a reflection-free component handle (useful for strict TinyGo builds
// or when you prefer calling def.Render(props) directly).
type ComponentDef[P any] struct {
	id   definedTypeKey
	name string
	fn   func(c *Ctx, props P) Node
}

// Define registers a component with a static numeric identity (zero reflection).
func Define[P any](name string, fn func(c *Ctx, props P) Node) ComponentDef[P] {
	return ComponentDef[P]{
		id:   definedTypeKey(nextID.Add(1)),
		name: name,
		fn:   fn,
	}
}

// Render instantiates a Node for this ComponentDef with props.
func (d ComponentDef[P]) Render(props P) Node {
	return Node{
		kind: KindComponent,
		comp: &componentNode{
			typeKey: d.id,
			render: func(c *Ctx) Node {
				return d.fn(c, props)
			},
		},
	}
}

type providerNode struct {
	id       uint64
	value    any
	children []Node
}

// Context passes typed values down the component tree without prop drilling.
type Context[T any] struct {
	id         uint64
	defaultVal T
}

// NewContext creates a typed Context with a fallback default value.
func NewContext[T any](defaultVal T) *Context[T] {
	return &Context[T]{
		id:         nextID.Add(1),
		defaultVal: defaultVal,
	}
}

// Provide makes value available to all descendant components via c.UseContext(ctx).
func (ctx *Context[T]) Provide(value T, children ...Node) Node {
	filtered := make([]Node, 0, len(children))
	for _, ch := range children {
		if ch.kind != KindEmpty {
			filtered = append(filtered, ch)
		}
	}
	return Node{
		kind: KindContextProvider,
		provider: &providerNode{
			id:       ctx.id,
			value:    value,
			children: filtered,
		},
	}
}
