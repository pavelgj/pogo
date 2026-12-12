package app

import (
	"slices"
	"strings"

	"github.com/pavelgj/pogo/internal/qs"
)

// Query is a parsed URL query, as in RouterState.Query. With and Without
// return modified copies, so the router's own map is never mutated:
//
//	router.Replace(router.Query.With("sort", "mem").Without("page").String(), app.Shallow())
type Query map[string][]string

// Get returns the first value for key, or "".
func (q Query) Get(key string) string {
	if vs := q[key]; len(vs) > 0 {
		return vs[0]
	}
	return ""
}

// With returns a copy of q with key set to values (replacing existing ones).
// With no values the key is removed, so optional filters can be passed through:
//
//	q.With("search", search...) // where search is []string{} or []string{"x"}
func (q Query) With(key string, values ...string) Query {
	out := q.clone()
	if len(values) == 0 {
		delete(out, key)
	} else {
		out[key] = slices.Clone(values)
	}
	return out
}

// Without returns a copy of q without keys.
func (q Query) Without(keys ...string) Query {
	out := q.clone()
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

// String encodes q as "?k=v&..." with keys sorted (stable URLs), or "" when q
// is empty, so the result can be passed straight to Navigate or Replace.
// Encoding matches net/url's Values.Encode.
func (q Query) String() string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		for _, v := range q[k] {
			if b.Len() == 0 {
				b.WriteByte('?')
			} else {
				b.WriteByte('&')
			}
			b.WriteString(qs.Escape(k))
			b.WriteByte('=')
			b.WriteString(qs.Escape(v))
		}
	}
	return b.String()
}

func (q Query) clone() Query {
	out := make(Query, len(q)+1)
	for k, vs := range q {
		out[k] = slices.Clone(vs)
	}
	return out
}

// NavOption customizes RouterState.Navigate and Replace.
type NavOption func(*navOptions)

type navOptions struct {
	shallow bool
}

// Shallow makes a navigation that only changes the query string skip the
// loader: the URL, RouterState.RawQuery and Query update and the page
// re-renders with its current props, with no /_pogo/data fetch and no Loading
// flip. Use it for UI state kept in the URL (sort order, tabs, filters) that
// the page handles itself:
//
//	router.Replace("?sort=mem", app.Shallow())
//
// If the path changes, or another navigation is in flight, it falls back to a
// normal navigation. Going back or forward to a shallow entry runs the loader.
func Shallow() NavOption {
	return func(o *navOptions) { o.shallow = true }
}

func collectNavOptions(opts []NavOption) navOptions {
	var o navOptions
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	return o
}
