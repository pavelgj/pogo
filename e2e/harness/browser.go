package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// Timeouts for browser waits. Generous because TinyGo bundles and CI machines are slow
// to compile and hydrate; passing tests never wait this long.
const (
	waitTimeout   = 20 * time.Second
	actionTimeout = 20 * time.Second
	pollInterval  = 50 * time.Millisecond
)

// One headless Chrome per test process, started on first use. Every Page gets its own
// incognito-like browser context, so cookies and storage never leak between tests.
var browser struct {
	once   sync.Once
	ctx    context.Context
	cancel func()
	err    error
}

func browserContext(t testing.TB) context.Context {
	t.Helper()
	browser.once.Do(func() {
		opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.WindowSize(1280, 900))
		if bin := os.Getenv("CHROME_BIN"); bin != "" {
			opts = append(opts, chromedp.ExecPath(bin))
		}
		// Ubuntu 24.04 runners block the unprivileged user namespaces Chrome's sandbox
		// needs. The pages under test are our own, so dropping it in CI is fine.
		if os.Getenv("CI") != "" {
			opts = append(opts, chromedp.NoSandbox)
		}
		allocCtx, cancelAlloc := chromedp.NewExecAllocator(context.Background(), opts...)
		ctx, cancelBrowser := chromedp.NewContext(allocCtx)
		browser.cancel = func() { cancelBrowser(); cancelAlloc() }
		// The first Run starts Chrome and must not carry a timeout (it would bound the
		// browser's lifetime), so it runs on the long-lived context.
		if err := chromedp.Do(ctx); err != nil {
			browser.err = fmt.Errorf("starting Chrome (set CHROME_BIN to override the binary): %w", err)
			return
		}
		browser.ctx = ctx
	})
	if browser.err != nil {
		t.Fatal(browser.err)
	}
	return browser.ctx
}

func closeBrowser() {
	if browser.cancel != nil {
		browser.cancel()
	}
}

// Page is a browser tab in a fresh browser context.
type Page struct {
	t    testing.TB
	ctx  context.Context
	base string // origin for relative paths, e.g. http://127.0.0.1:41234

	mu      sync.Mutex
	errs    []string // uncaught exceptions and console.error calls
	allowed []string
}

// Open loads path from the app in a new page and waits for hydration. At the end of
// the test it fails on any uncaught exception or console.error (see AllowErrors).
func (a *App) Open(t testing.TB, path string) *Page {
	t.Helper()
	return OpenURL(t, a.URL, path)
}

// OpenURL is Open for any server, e.g. a DevServer.
func OpenURL(t testing.TB, base, path string) *Page {
	t.Helper()
	p := NewPage(t, base)
	p.Goto(path)
	return p
}

// NewPage opens a blank page whose relative paths resolve against base.
func NewPage(t testing.TB, base string) *Page {
	t.Helper()
	SkipIfShort(t)
	ctx, cancel := chromedp.NewContext(browserContext(t), chromedp.WithNewBrowserContext())
	p := &Page{t: t, ctx: ctx, base: strings.TrimSuffix(base, "/")}
	if err := chromedp.Listen(ctx, p.onEvent); err != nil {
		cancel()
		t.Fatalf("opening page: %v", err)
	}
	t.Cleanup(func() {
		if !t.Failed() {
			p.NoPageErrors(t)
		}
		cancel()
	})
	return p
}

func (p *Page) onEvent(ev any) {
	// Runs on chromedp's read loop: record and return, never call back into Chrome.
	var msg string
	switch ev := ev.(type) {
	case *runtime.EventExceptionThrown:
		d := ev.ExceptionDetails
		msg = "uncaught: " + d.Text
		if d.Exception != nil && d.Exception.Description != "" {
			msg += " " + d.Exception.Description
		}
	case *runtime.EventConsoleAPICalled:
		if ev.Type != runtime.ConsoleAPICalledTypeError {
			return
		}
		parts := make([]string, 0, len(ev.Args))
		for _, arg := range ev.Args {
			parts = append(parts, remoteText(arg))
		}
		msg = "console.error: " + strings.Join(parts, " ")
	default:
		return
	}
	p.mu.Lock()
	p.errs = append(p.errs, msg)
	p.mu.Unlock()
}

func remoteText(o *runtime.RemoteObject) string {
	if len(o.Value) > 0 {
		var s string
		if json.Unmarshal(o.Value, &s) == nil {
			return s
		}
		return string(o.Value)
	}
	if o.Description != "" {
		return o.Description
	}
	return string(o.Type)
}

// AllowErrors ignores page errors containing any of substrs, for tests that provoke
// them on purpose.
func (p *Page) AllowErrors(substrs ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.allowed = append(p.allowed, substrs...)
}

// PageErrors returns the uncaught exceptions and console.error messages so far, minus
// allowed ones.
func (p *Page) PageErrors() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
outer:
	for _, e := range p.errs {
		for _, a := range p.allowed {
			if strings.Contains(e, a) {
				continue outer
			}
		}
		out = append(out, e)
	}
	return out
}

// ClearPageErrors forgets errors recorded so far.
func (p *Page) ClearPageErrors() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.errs = nil
}

// NoPageErrors fails the test if the page reported errors. Pages check this at cleanup
// too; call it directly to pin an error to a step.
func (p *Page) NoPageErrors(t testing.TB) {
	t.Helper()
	if errs := p.PageErrors(); len(errs) > 0 {
		t.Errorf("page reported %d error(s):\n  %s", len(errs), strings.Join(errs, "\n  "))
	}
}

func (p *Page) url(path string) string {
	if strings.Contains(path, "://") {
		return path
	}
	return p.base + path
}

func (p *Page) do(what string, actions ...chromedp.Action[chromedp.Void]) {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(p.ctx, actionTimeout)
	defer cancel()
	if err := chromedp.Do(ctx, actions...); err != nil {
		p.t.Fatalf("%s: %v", what, err)
	}
}

// Goto navigates to path (a full page load) and waits for hydration.
func (p *Page) Goto(path string) {
	p.t.Helper()
	p.GotoRaw(path)
	p.WaitHydrated()
}

// GotoRaw navigates and waits for the load event only, for pages that may not hydrate.
func (p *Page) GotoRaw(path string) {
	p.t.Helper()
	p.do("navigate to "+path, chromedp.Navigate(p.url(path)))
}

// SetTimezone overrides the page's time zone (an IANA name such as "Asia/Tokyo").
// Call it before Goto: wasm runtimes read the zone once at startup.
func (p *Page) SetTimezone(tz string) {
	p.t.Helper()
	p.do("set timezone "+tz, chromedp.Func(func(ctx context.Context, tgt *chromedp.Target) error {
		_, err := cdp.Call(ctx, tgt, emulation.SetTimezoneOverride, emulation.SetTimezoneOverrideParams{TimezoneID: tz})
		return err
	}))
}

// Reload reloads the page and waits for hydration.
func (p *Page) Reload() {
	p.t.Helper()
	p.do("reload", chromedp.Reload())
	p.WaitHydrated()
}

// Back goes back in history. It uses history.back() because a CDP history navigation
// waits for a load event that SPA (pushState) entries never fire.
func (p *Page) Back() {
	p.t.Helper()
	p.Eval[any]("history.back()")
}

// hydratedJS detects a hydrated pogo app. pogo has no public "hydrated" signal, so this
// relies on an internal detail: hydration stamps a numeric __pogo_id on every element
// with a delegated event handler. Every page under test has at least one (layouts
// render app.Link).
const hydratedJS = `[...document.querySelectorAll('#app *')].some(e => typeof e.__pogo_id === 'number')`

// WaitHydrated waits until the WASM client has hydrated the page.
func (p *Page) WaitHydrated() {
	p.t.Helper()
	p.WaitEval(hydratedJS)
}

// Hydrated reports whether the page is hydrated right now.
func (p *Page) Hydrated() bool {
	p.t.Helper()
	return p.Eval[bool](hydratedJS)
}

// Click clicks the first element matching the CSS selector with real mouse events,
// after waiting for it to be visible.
func (p *Page) Click(sel string) {
	p.t.Helper()
	p.do("click "+sel, chromedp.Click(chromedp.CSS(sel), chromedp.NodeVisible))
}

// Type focuses the element and types text as key presses.
func (p *Page) Type(sel, text string) {
	p.t.Helper()
	p.do("type into "+sel, chromedp.Focus(chromedp.CSS(sel), chromedp.NodeVisible), chromedp.KeyEvent(text))
}

// Press sends real key presses to whatever has focus, e.g. p.Press(kb.Escape)
// or p.Press("k", chromedp.ModifierMeta). Unlike a synthetic dispatchEvent,
// they trigger browser defaults such as Escape closing a modal <dialog>.
//
// Unlike chromedp.KeyEvent, the text rides on the keyDown (as Puppeteer does)
// instead of a separate char event, so preventDefault on keydown suppresses
// the text input as it would for a real key press.
func (p *Page) Press(keys string, mods ...chromedp.Modifier) {
	p.t.Helper()
	var mask int64
	for _, m := range mods {
		mask |= int64(m)
	}
	p.do("press "+keys, chromedp.Func(func(ctx context.Context, tgt *chromedp.Target) error {
		for _, r := range keys {
			var down, up *input.DispatchKeyEventParams
			text, unmodified := "", ""
			for _, ev := range kb.Encode(r) {
				ev.Modifiers |= mask
				switch ev.Type {
				case kb.KeyDown:
					down = ev
				case kb.KeyUp:
					up = ev
				case kb.KeyChar:
					text, unmodified = ev.Text, ev.UnmodifiedText
				}
			}
			// Like a real keyboard, Ctrl, Alt or Meta chords produce no text.
			if text != "" && mask&^int64(chromedp.ModifierShift) == 0 {
				down.Text, down.UnmodifiedText = text, unmodified
			} else {
				down.Type = input.DispatchKeyEventTypeRawKeyDown
			}
			for _, ev := range []*input.DispatchKeyEventParams{down, up} {
				if _, err := cdp.Call(ctx, tgt, input.DispatchKeyEvent, *ev); err != nil {
					return err
				}
			}
		}
		return nil
	}))
}

// Fill replaces an input's value and fires input, like a paste.
func (p *Page) Fill(sel, value string) {
	p.t.Helper()
	p.setValue(sel, value, "input")
}

// Select picks an option of a <select> by value and fires change.
func (p *Page) Select(sel, value string) {
	p.t.Helper()
	p.setValue(sel, value, "change")
}

func (p *Page) setValue(sel, value, event string) {
	p.t.Helper()
	p.WaitExists(sel)
	p.Eval[any](fmt.Sprintf(`(() => {
		const el = document.querySelector(%s);
		el.value = %s;
		el.dispatchEvent(new Event(%q, { bubbles: true }));
	})()`, jsString(sel), jsString(value), event))
}

// Exists reports whether an element matches sel right now.
func (p *Page) Exists(sel string) bool {
	p.t.Helper()
	return p.Eval[bool](fmt.Sprintf(`document.querySelector(%s) !== null`, jsString(sel)))
}

// Count returns the number of elements matching sel.
func (p *Page) Count(sel string) int {
	p.t.Helper()
	return p.Eval[int](fmt.Sprintf(`document.querySelectorAll(%s).length`, jsString(sel)))
}

// WaitExists waits for an element matching sel.
func (p *Page) WaitExists(sel string) {
	p.t.Helper()
	p.WaitEval(fmt.Sprintf(`document.querySelector(%s) !== null`, jsString(sel)))
}

// WaitGone waits until nothing matches sel.
func (p *Page) WaitGone(sel string) {
	p.t.Helper()
	p.WaitEval(fmt.Sprintf(`document.querySelector(%s) === null`, jsString(sel)))
}

// Text returns the trimmed textContent of the first match; it fails if none matches.
func (p *Page) Text(sel string) string {
	p.t.Helper()
	s, err := p.text(sel)
	if err != nil {
		p.t.Fatal(err)
	}
	return s
}

func (p *Page) text(sel string) (string, error) {
	ctx, cancel := context.WithTimeout(p.ctx, actionTimeout)
	defer cancel()
	v, err := chromedp.Run(ctx, chromedp.Evaluate[*string](fmt.Sprintf(
		`document.querySelector(%s)?.textContent.trim() ?? null`, jsString(sel))))
	if err != nil {
		return "", err
	}
	if v == nil {
		return "", fmt.Errorf("no element matches %s", sel)
	}
	return *v, nil
}

// WaitText waits until the trimmed text of sel equals want.
func (p *Page) WaitText(sel, want string) {
	p.t.Helper()
	p.waitText(sel, want, func(got string) bool { return got == want })
}

// WaitTextContains waits until the text of sel contains substr.
func (p *Page) WaitTextContains(sel, substr string) {
	p.t.Helper()
	p.waitText(sel, substr, func(got string) bool { return strings.Contains(got, substr) })
}

func (p *Page) waitText(sel, want string, ok func(string) bool) {
	p.t.Helper()
	var got string
	var err error
	deadline := time.Now().Add(waitTimeout)
	for time.Now().Before(deadline) {
		if got, err = p.text(sel); err == nil && ok(got) {
			return
		}
		time.Sleep(pollInterval)
	}
	if err != nil {
		p.t.Fatalf("waiting for %s to read %q: %v%s", sel, want, err, p.errorSuffix())
	}
	p.t.Fatalf("waiting for %s to read %q; last text: %q%s", sel, want, got, p.errorSuffix())
}

// Path returns location.pathname + location.search.
func (p *Page) Path() string {
	p.t.Helper()
	return p.Eval[string](`location.pathname + location.search`)
}

// WaitPath waits until Path() equals want.
func (p *Page) WaitPath(want string) {
	p.t.Helper()
	p.WaitEval(fmt.Sprintf(`location.pathname + location.search === %s`, jsString(want)))
}

// Eval evaluates a JS expression (awaiting a returned promise) and decodes the result
// into T; it fails the test on exceptions or a mismatched type.
func (p *Page) Eval[T any](js string) T {
	p.t.Helper()
	v, err := evalAs[T](p.ctx, js)
	if err != nil {
		p.t.Fatalf("eval %s: %v%s", js, err, p.errorSuffix())
	}
	return v
}

func evalAs[T any](parent context.Context, js string) (T, error) {
	ctx, cancel := context.WithTimeout(parent, actionTimeout)
	defer cancel()
	return chromedp.Run(ctx, chromedp.Evaluate[T](js, chromedp.EvalAwaitPromise))
}

// MustEval fails the test unless the JS expression is truthy right now. A
// returned promise is awaited first (a bare promise would always be truthy).
func (p *Page) MustEval(js string) {
	p.t.Helper()
	if !p.Eval[bool](fmt.Sprintf(`Promise.resolve((%s)).then(v => !!v)`, js)) {
		p.t.Fatalf("expected true: %s%s", js, p.errorSuffix())
	}
}

// WaitEval polls the JS expression until it is truthy. Exceptions count as false, so
// expressions may touch elements that don't exist yet.
func (p *Page) WaitEval(js string) {
	p.t.Helper()
	expr := fmt.Sprintf(`(() => { try { return !!(%s); } catch { return false; } })()`, js)
	deadline := time.Now().Add(waitTimeout)
	var lastErr error
	for time.Now().Before(deadline) {
		ok, err := evalAs[bool](p.ctx, expr)
		if err == nil && ok {
			return
		}
		lastErr = err
		time.Sleep(pollInterval)
	}
	if lastErr != nil {
		p.t.Fatalf("timed out waiting for %s: %v%s", js, lastErr, p.errorSuffix())
	}
	p.t.Fatalf("timed out waiting for %s%s", js, p.errorSuffix())
}

// errorSuffix appends recorded page errors to a failure message; they usually explain it.
func (p *Page) errorSuffix() string {
	if errs := p.PageErrors(); len(errs) > 0 {
		return "\npage errors:\n  " + strings.Join(errs, "\n  ")
	}
	return ""
}

// jsString quotes s as a JS string literal.
func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
