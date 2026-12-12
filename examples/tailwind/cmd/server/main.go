package main

import (
	"context"
	"log"
	"net/http"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/examples/tailwind/shared"
	"github.com/pavelgj/pogo/ui"
)

// The Play CDN compiles Tailwind in the browser and restyles on DOM changes, so it
// covers both SSR markup and client re-renders. Tailwind recommends it for
// prototyping only; production apps should use the CLI (see the README recipe).
const tailwindCDN = "https://cdn.jsdelivr.net/npm/@tailwindcss/browser@4"

// Custom theme tokens. With the CLI this block would live in the input CSS file.
const tailwindTheme = `@theme {
  --color-brand-500: #0ea5e9;
  --color-brand-600: #0284c7;
}`

func document(c *ui.Ctx, d app.DocumentParts) ui.Node {
	return ui.Html(ui.Lang("en"), d.HTMLAttrs,
		ui.Head(d.Head,
			ui.Script(ui.Src(tailwindCDN)),
			ui.El("style", ui.Type("text/tailwindcss"), ui.UnsafeHTML(tailwindTheme)),
		),
		ui.Body(ui.Class("min-h-screen bg-slate-50 text-slate-900 antialiased dark:bg-slate-950 dark:text-slate-100"),
			d.BodyAttrs,
			d.App,
			d.Scripts,
		),
	)
}

func main() {
	srv := app.NewServer(app.ServerConfig{
		Routes:   shared.Routes,
		Document: document,
	})

	srv.HandleRoute(shared.HomeRoute, func(ctx context.Context, r *http.Request) (shared.HomeProps, error) {
		return shared.HomeProps{Plans: []shared.Plan{
			{ID: "hobby", Name: "Hobby", Price: 0, Features: []string{"1 project", "Community support"}},
			{ID: "pro", Name: "Pro", Price: 12, Features: []string{"Unlimited projects", "Email support"}},
			{ID: "team", Name: "Team", Price: 49, Features: []string{"SSO", "Audit log", "Priority support"}},
		}}, nil
	})

	log.Fatal(srv.ListenAndServe())
}
