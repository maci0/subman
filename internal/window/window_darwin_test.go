//go:build !cgo

package window

import (
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ebitengine/purego/objc"
)

// The tests share one real window. AppKit needs the main thread, so TestMain
// runs the window there and the tests on another goroutine.

const testPage = `<!doctype html><title>test</title>
<input id="from" value="copied text"><input id="to">
<a id="link" href="https://example.com/clicked">link</a>
<iframe src="/frame.html"></iframe>
<script src="/test.js"></script>`

// The frame has the page's own origin, so only the main-frame check stops it.
const testFrame = `<script>
webkit.messageHandlers.subman.postMessage('{"id":1,"method":"Evil","args":[]}');
</script>`

const testScript = `
const api = window.go.app.App;
const settle = (p) => p.then((v) => ["ok", v], (e) => ["error", e instanceof Error, e.message]);
window.runtime.EventsOn("ping", (v) => api.Report("event", JSON.stringify(v)));
(async () => {
  await api.Report("echo", JSON.stringify(await settle(api.Echo("héllo ☃", 2))));
  await api.Report("fail", JSON.stringify(await settle(api.Fail())));
  await api.Report("missing", String(api.Unlisted));
  await api.Report("ready", location.origin);
})();
`

type testTarget struct{ reports chan [2]string }

func (*testTarget) Echo(s string, n int) (string, error) { return strings.Repeat(s, n), nil }
func (*testTarget) Fail() error                          { return fmt.Errorf("told so") }
func (*testTarget) Unlisted()                            {}
func (t *testTarget) Evil()                              { t.reports <- [2]string{"evil", ""} }
func (t *testTarget) Report(key, value string)           { t.reports <- [2]string{key, value} }

var (
	shown  *Window
	page   = &testTarget{reports: make(chan [2]string, 32)}
	opened = make(chan string, 8)
)

func TestMain(m *testing.M) {
	w, err := New(Options{
		Title: "subman test", Width: 1280, Height: 840, MinWidth: 960, MinHeight: 640,
		Background: color.RGBA{R: 11, G: 11, B: 12, A: 255},
		Assets: fstest.MapFS{
			"index.html": {Data: []byte(testPage)},
			"frame.html": {Data: []byte(testFrame)},
			"test.js":    {Data: []byte(testScript)},
		},
		Target:  page,
		Methods: []string{"Echo", "Fail", "Report", "Evil"},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	w.openURL = func(link string) { opened <- link }
	shown = w
	go func() {
		if how := os.Getenv("SUBMAN_TEST_QUIT"); how != "" {
			quitAfterLoad(how)
			os.Exit(3) // still running
		}
		os.Exit(m.Run())
	}()
	w.Run()
	os.Exit(4)
}

// wait returns the page's next report for key.
func wait(t *testing.T, key string) string {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		select {
		case r := <-page.reports:
			if r[0] == "evil" {
				t.Fatal("a frame reached the bridge")
			}
			if r[0] == key {
				return r[1]
			}
		case <-deadline:
			t.Fatalf("the page never reported %s", key)
		}
	}
}

// onMain runs f on the main thread and returns its result.
func onMain[T any](f func() T) T {
	done := make(chan T, 1)
	shown.onMain(func() { done <- f() })
	return <-done
}

// eval evaluates script in the page and returns its value as text.
func eval(t *testing.T, script string) string {
	t.Helper()
	shown.eval(`window.go.app.App.Report("eval", String(` + script + `))`)
	return wait(t, "eval")
}

func TestWindow(t *testing.T) {
	if got := wait(t, "echo"); got != `["ok","héllo ☃héllo ☃"]` {
		t.Errorf("echo: %s", got)
	}
	if got := wait(t, "fail"); got != `["error",true,"told so"]` {
		t.Errorf("fail: %s", got)
	}
	if got := wait(t, "missing"); got != "undefined" {
		t.Errorf("an unlisted method is on the page: %s", got)
	}
	if got := wait(t, "ready"); got != "subman://app" {
		t.Errorf("origin: %s", got)
	}

	t.Run("event", func(t *testing.T) {
		shown.Emit("ping", map[string]int{"n": 7})
		if got := wait(t, "event"); got != `{"n":7}` {
			t.Errorf("event: %s", got)
		}
	})

	t.Run("frame is refused", func(t *testing.T) {
		// The frame posted while the page loaded; wait fails on its report.
		if got := eval(t, `document.querySelector("iframe").contentDocument.readyState`); got != "complete" {
			t.Errorf("the frame did not load, so nothing was tested: %s", got)
		}
	})

	t.Run("window", func(t *testing.T) {
		if got := onMain(func() nsSize { return objc.Send[nsSize](shown.win, sel("minSize")) }); got.Width != 960 || got.Height != 640 {
			t.Errorf("minimum size %vx%v", got.Width, got.Height)
		}
		if got := onMain(func() string { return goString(shown.win.Send(sel("title"))) }); got != "subman test" {
			t.Errorf("title %q", got)
		}
		if got := onMain(func() float64 {
			return objc.Send[float64](shown.win.Send(sel("backgroundColor")), sel("blueComponent"))
		}); got < 11.9/255 || got > 12.1/255 {
			t.Errorf("background blue %v", got)
		}
		// AppKit fits the window to a screen narrower than it asks for.
		screen := onMain(func() nsRect {
			return objc.Send[nsRect](shown.win.Send(sel("screen")), sel("visibleFrame"))
		})
		if got, want := eval(t, `innerWidth`), fmt.Sprint(min(1280, screen.Width)); got != want {
			t.Errorf("page is %s wide, want %s on a screen %v wide", got, want, screen.Width)
		}
	})

	t.Run("links", func(t *testing.T) {
		shown.eval(`document.getElementById("link").click()`)
		shown.eval(`runtime.BrowserOpenURL("file:///etc/passwd")`)
		shown.eval(`location.href = "https://example.com/script"`)
		shown.eval(`runtime.BrowserOpenURL("https://example.com/last")`)
		got := map[string]bool{}
		for range 2 {
			select {
			case link := <-opened:
				got[link] = true
			case <-time.After(20 * time.Second):
				t.Fatalf("links opened: %v", got)
			}
		}
		if !got["https://example.com/clicked"] || !got["https://example.com/last"] {
			t.Errorf("links opened: %v", got)
		}
		time.Sleep(500 * time.Millisecond) // a refused link would arrive late
		if len(opened) > 0 {
			t.Errorf("also opened %s", <-opened)
		}
		if got := eval(t, `location.href`); got != pageURL {
			t.Errorf("the window left its page for %s", got)
		}
	})

	t.Run("copy and paste shortcuts", func(t *testing.T) {
		if !onMain(func() bool { return objc.Send[bool](shown.win, sel("isKeyWindow")) }) {
			t.Fatal("the window is not the key window")
		}
		eval(t, `(document.getElementById("from").select(), 1)`)
		press(t, "c", nsCommand)
		eval(t, `(document.getElementById("to").focus(), 1)`)
		press(t, "v", nsCommand)
		deadline := time.Now().Add(10 * time.Second)
		for eval(t, `document.getElementById("to").value`) != "copied text" {
			if time.Now().After(deadline) {
				t.Fatal("the text was not pasted")
			}
			time.Sleep(100 * time.Millisecond)
		}
	})

	t.Run("file dialog", func(t *testing.T) {
		type answer struct {
			path string
			err  error
		}
		done := make(chan answer, 1)
		go func() {
			path, err := shown.OpenFile("Credential file", t.TempDir())
			done <- answer{path, err}
		}()
		deadline := time.Now().Add(20 * time.Second)
		for onMain(func() objc.ID { return shown.win.Send(sel("attachedSheet")) }) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("no dialog appeared")
			}
			time.Sleep(100 * time.Millisecond)
		}
		onMain(func() objc.ID { return shown.win.Send(sel("attachedSheet")).Send(sel("cancel:"), objc.ID(0)) })
		select {
		case a := <-done:
			if a.path != "" || a.err != nil {
				t.Errorf("cancelled dialog answered %q, %v", a.path, a.err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the dialog never answered")
		}
	})
}

// press sends a shortcut through the menu bar, as AppKit does for a real key.
func press(t *testing.T, key string, mods uint) {
	t.Helper()
	const keyDown = 10
	if !onMain(func() bool {
		type point struct{ X, Y float64 }
		event := class("NSEvent").Send(
			sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:"),
			keyDown, point{}, mods, float64(0), objc.Send[int](shown.win, sel("windowNumber")), objc.ID(0),
			nsString(key), nsString(key), false, uint16(0))
		return objc.Send[bool](shown.app.Send(sel("mainMenu")), sel("performKeyEquivalent:"), event)
	}) {
		t.Fatalf("no menu item took the shortcut %s", key)
	}
}

func quitAfterLoad(how string) {
	for r := range page.reports {
		if r[0] == "ready" {
			break
		}
	}
	shown.onMain(func() {
		if how == "close" {
			shown.win.Send(sel("performClose:"), objc.ID(0))
		} else {
			shown.app.Send(sel("terminate:"), objc.ID(0))
		}
	})
	time.Sleep(20 * time.Second)
}

// Closing the window and Quit both end the process cleanly.
func TestQuit(t *testing.T) {
	for _, how := range []string{"close", "quit"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(os.Args[0])
			cmd.Env = append(os.Environ(), "SUBMAN_TEST_QUIT="+how)
			cmd.WaitDelay = time.Minute
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}
