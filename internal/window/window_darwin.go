//go:build !cgo

package window

import (
	"errors"
	"fmt"
	"image/color"
	"io/fs"
	"os"
	"runtime"
	"strconv"
	"structs"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// AppKit runs on the process's first thread. An init function runs there, and
// the lock keeps main on it.
func init() {
	runtime.LockOSThread()
}

// Options describes the one window.
type Options struct {
	Title               string
	Width, Height       float64
	MinWidth, MinHeight float64
	// Background fills the window until the page has loaded.
	Background color.RGBA
	// Assets holds index.html at its root.
	Assets fs.FS
	// Target's Methods are what the page may call.
	Target  any
	Methods []string
}

// Window is the open window. Its methods are safe on any goroutine.
type Window struct {
	opts   Options
	bridge *bridge

	app, win, web, delegate objc.ID

	// openURL hands a checked link to the browser. The test replaces it.
	openURL func(string)

	mu    sync.Mutex
	queue []func()
}

// AppKit constants, named as in Apple's headers.
const (
	nsWindowStyleMask              = 1 | 2 | 4 | 8 // titled, closable, miniaturizable, resizable
	nsBackingStoreBuffered         = 2
	nsActivationPolicyRegular      = 0
	nsModalResponseOK              = 1
	nsShift                   uint = 1 << 17
	nsControl                 uint = 1 << 18
	nsOption                  uint = 1 << 19
	nsCommand                 uint = 1 << 20

	wkInjectAtDocumentStart = 0
	wkNavigationLink        = 0
	wkPolicyCancel          = 0
	wkPolicyAllow           = 1
)

type nsSize struct {
	_             structs.HostLayout
	Width, Height float64
}

type nsRect struct {
	_                   structs.HostLayout
	X, Y, Width, Height float64
}

func sel(name string) objc.SEL { return objc.RegisterName(name) }

func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

func nsString(s string) objc.ID {
	return class("NSString").Send(sel("stringWithUTF8String:"), s)
}

func goString(id objc.ID) string {
	if id == 0 {
		return ""
	}
	return objc.Send[string](id, sel("UTF8String"))
}

// New builds the window. It must run on the main goroutine, and Run after it.
func New(opts Options) (*Window, error) {
	b, err := newBridge(opts.Target, opts.Methods)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"Cocoa", "WebKit"} {
		file := "/System/Library/Frameworks/" + name + ".framework/" + name
		if _, err := purego.Dlopen(file, purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
			return nil, fmt.Errorf("load %s: %w", name, err)
		}
	}
	w := &Window{opts: opts, bridge: b}
	w.openURL = func(link string) {
		u := class("NSURL").Send(sel("URLWithString:"), nsString(link))
		if u != 0 {
			class("NSWorkspace").Send(sel("sharedWorkspace")).Send(sel("openURL:"), u)
		}
	}
	if err := w.registerDelegate(); err != nil {
		return nil, err
	}
	pool := class("NSAutoreleasePool").Send(sel("new"))
	defer pool.Send(sel("drain"))

	w.app = class("NSApplication").Send(sel("sharedApplication"))
	w.app.Send(sel("setActivationPolicy:"), nsActivationPolicyRegular)
	w.app.Send(sel("setDelegate:"), w.delegate)
	w.app.Send(sel("setMainMenu:"), mainMenu())
	w.build()
	return w, nil
}

// Run shows the window and returns only when AppKit's loop stops. Quitting
// ends the process.
func (w *Window) Run() {
	w.win.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
	w.win.Send(sel("makeFirstResponder:"), w.web)
	w.app.Send(sel("run"))
}

func (w *Window) build() {
	o := w.opts
	frame := nsRect{Width: o.Width, Height: o.Height}
	w.win = class("NSWindow").Send(sel("alloc")).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		frame, nsWindowStyleMask, nsBackingStoreBuffered, false)
	// w holds the window, so closing it must not free it.
	w.win.Send(sel("setReleasedWhenClosed:"), false)
	w.win.Send(sel("setTitle:"), nsString(o.Title))
	w.win.Send(sel("setMinSize:"), nsSize{Width: o.MinWidth, Height: o.MinHeight})
	c := o.Background
	w.win.Send(sel("setBackgroundColor:"), class("NSColor").Send(sel("colorWithSRGBRed:green:blue:alpha:"),
		float64(c.R)/255, float64(c.G)/255, float64(c.B)/255, float64(c.A)/255))

	config := class("WKWebViewConfiguration").Send(sel("new"))
	defer config.Send(sel("release"))
	config.Send(sel("setURLSchemeHandler:forURLScheme:"), w.delegate, nsString(pageScheme))
	content := config.Send(sel("userContentController"))
	content.Send(sel("addScriptMessageHandler:name:"), w.delegate, nsString("subman"))
	script := class("WKUserScript").Send(sel("alloc")).Send(sel("initWithSource:injectionTime:forMainFrameOnly:"),
		nsString(w.bridge.script), wkInjectAtDocumentStart, true)
	defer script.Send(sel("release"))
	content.Send(sel("addUserScript:"), script)

	w.web = class("WKWebView").Send(sel("alloc")).Send(sel("initWithFrame:configuration:"), frame, config)
	w.web.Send(sel("setNavigationDelegate:"), w.delegate)
	w.web.Send(sel("setUIDelegate:"), w.delegate)
	w.win.Send(sel("setContentView:"), w.web)
	w.win.Send(sel("center"))

	page := class("NSURL").Send(sel("URLWithString:"), nsString(pageURL))
	w.web.Send(sel("loadRequest:"), class("NSURLRequest").Send(sel("requestWithURL:"), page))
}

// registerDelegate makes the one object AppKit and WebKit call back. All of
// its methods run on the main thread.
func (w *Window) registerDelegate() error {
	cls, err := objc.RegisterClass("SubmanWindowDelegate", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: sel("applicationDidFinishLaunching:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			w.app.Send(sel("activateIgnoringOtherApps:"), true)
		}},
		{Cmd: sel("applicationShouldTerminateAfterLastWindowClosed:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) bool {
			return true
		}},
		{Cmd: sel("applicationSupportsSecureRestorableState:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) bool {
			return true
		}},
		{Cmd: sel("submanDrain"), Fn: func(_ objc.ID, _ objc.SEL) { w.drain() }},
		{Cmd: sel("userContentController:didReceiveScriptMessage:"), Fn: func(_ objc.ID, _ objc.SEL, _, msg objc.ID) {
			w.receive(msg)
		}},
		{Cmd: sel("webView:startURLSchemeTask:"), Fn: func(_ objc.ID, _ objc.SEL, _, task objc.ID) {
			w.serve(task)
		}},
		// serve answers before it returns, so there is nothing to stop.
		{Cmd: sel("webView:stopURLSchemeTask:"), Fn: func(_ objc.ID, _ objc.SEL, _, _ objc.ID) {}},
		{Cmd: sel("webView:decidePolicyForNavigationAction:decisionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _, action, decide objc.ID) {
			policy := wkPolicyCancel
			if w.allowNavigation(action) {
				policy = wkPolicyAllow
			}
			callBlock(decide, uintptr(policy))
		}},
		// A link with target=_blank, or window.open: never a second window.
		{Cmd: sel("webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:"), Fn: func(_ objc.ID, _ objc.SEL, _, _, action, _ objc.ID) objc.ID {
			w.openLink(action)
			return 0
		}},
	})
	if err != nil {
		return err
	}
	w.delegate = objc.ID(cls).Send(sel("new"))
	return nil
}

// callBlock calls an Objective-C block that takes one integer. purego invokes
// only the blocks it made itself. The layout is fixed by the block ABI:
// https://clang.llvm.org/docs/Block-ABI-Apple.html
func callBlock(block objc.ID, arg uintptr) {
	type literal struct {
		_      structs.HostLayout
		isa    uintptr
		flags  [2]int32
		invoke uintptr
	}
	l := *(**literal)(unsafe.Pointer(&block))
	purego.SyscallN(l.invoke, uintptr(block), arg)
}

// ownOrigin reports whether a WKSecurityOrigin is the page's.
func ownOrigin(origin objc.ID) bool {
	return goString(origin.Send(sel("protocol"))) == pageScheme && goString(origin.Send(sel("host"))) == pageHost
}

// receive handles one message from bridge.js. Any frame can post to the
// handler, so only the main frame showing subman's own page is heard.
func (w *Window) receive(msg objc.ID) {
	frame := msg.Send(sel("frameInfo"))
	if !objc.Send[bool](frame, sel("isMainFrame")) || !ownOrigin(frame.Send(sel("securityOrigin"))) {
		fmt.Fprintln(os.Stderr, "window: refused a message from another page")
		return
	}
	body := msg.Send(sel("body"))
	if !objc.Send[bool](body, sel("isKindOfClass:"), class("NSString")) {
		fmt.Fprintln(os.Stderr, "window: refused a message that is not text")
		return
	}
	m, err := parseMessage(goString(body))
	if err != nil {
		fmt.Fprintln(os.Stderr, "window:", err)
		return
	}
	if m.Open != "" {
		w.OpenURL(m.Open)
		return
	}
	go func() { w.eval(w.bridge.call(m)) }()
}

// allowNavigation keeps the window on subman's own page. A clicked link to
// anywhere else goes to the browser.
func (w *Window) allowNavigation(action objc.ID) bool {
	u := action.Send(sel("request")).Send(sel("URL"))
	if goString(u.Send(sel("scheme"))) == pageScheme && goString(u.Send(sel("host"))) == pageHost {
		return true
	}
	w.openLink(action)
	return false
}

// openLink opens the action's URL in the browser when it is a clicked link.
// Setting location, a form, or a redirect opens nothing.
func (w *Window) openLink(action objc.ID) {
	if objc.Send[int](action, sel("navigationType")) != wkNavigationLink {
		return
	}
	w.OpenURL(goString(action.Send(sel("request")).Send(sel("URL")).Send(sel("absoluteString"))))
}

// serve answers a request for the page or one of its files.
func (w *Window) serve(task objc.ID) {
	u := task.Send(sel("request")).Send(sel("URL"))
	body, contentType, status := pageFile(w.opts.Assets, goString(u.Send(sel("path"))))
	headers := class("NSMutableDictionary").Send(sel("dictionary"))
	for k, v := range map[string]string{
		"Content-Type":           contentType,
		"Content-Length":         strconv.Itoa(len(body)),
		"X-Content-Type-Options": "nosniff",
	} {
		headers.Send(sel("setObject:forKey:"), nsString(v), nsString(k))
	}
	res := class("NSHTTPURLResponse").Send(sel("alloc")).Send(sel("initWithURL:statusCode:HTTPVersion:headerFields:"),
		u, status, nsString("HTTP/1.1"), headers)
	defer res.Send(sel("release"))
	task.Send(sel("didReceiveResponse:"), res)
	if len(body) > 0 {
		task.Send(sel("didReceiveData:"), class("NSData").Send(sel("dataWithBytes:length:"), unsafe.Pointer(&body[0]), len(body)))
	}
	task.Send(sel("didFinish"))
}

// onMain runs f on the main thread, after what was queued before it.
func (w *Window) onMain(f func()) {
	w.mu.Lock()
	w.queue = append(w.queue, f)
	w.mu.Unlock()
	w.delegate.Send(sel("performSelectorOnMainThread:withObject:waitUntilDone:"), sel("submanDrain"), objc.ID(0), false)
}

func (w *Window) drain() {
	w.mu.Lock()
	queue := w.queue
	w.queue = nil
	w.mu.Unlock()
	for _, f := range queue {
		f()
	}
}

func (w *Window) eval(script string) {
	w.onMain(func() {
		w.web.Send(sel("evaluateJavaScript:completionHandler:"), nsString(script), objc.ID(0))
	})
}

// Emit delivers an event to the page's listeners.
func (w *Window) Emit(event string, data any) {
	script, err := emitScript(event, data)
	if err != nil {
		fmt.Fprintln(os.Stderr, "window:", err)
		return
	}
	w.eval(script)
}

// OpenURL opens an http or https link in the browser.
func (w *Window) OpenURL(raw string) {
	link, err := externalURL(raw)
	if err != nil {
		fmt.Fprintln(os.Stderr, "window:", err)
		return
	}
	w.onMain(func() { w.openURL(link) })
}

// OpenFile asks for one file, starting in dir unless it is empty, and waits
// for the answer: the path, or "" when the operator cancelled. It must not
// run on the main thread.
func (w *Window) OpenFile(title, dir string) (string, error) {
	type answer struct {
		path string
		err  error
	}
	done := make(chan answer, 1)
	w.onMain(func() {
		panel := class("NSOpenPanel").Send(sel("openPanel"))
		// A sheet has no title bar, so the title is also its message.
		panel.Send(sel("setTitle:"), nsString(title))
		panel.Send(sel("setMessage:"), nsString(title))
		panel.Send(sel("setShowsHiddenFiles:"), true)
		panel.Send(sel("setResolvesAliases:"), false)
		if dir != "" {
			panel.Send(sel("setDirectoryURL:"), class("NSURL").Send(sel("fileURLWithPath:isDirectory:"), nsString(dir), true))
		}
		block := objc.NewBlock(func(_ objc.Block, response int) {
			if response != nsModalResponseOK {
				done <- answer{}
				return
			}
			path := goString(panel.Send(sel("URL")).Send(sel("path")))
			if path == "" {
				done <- answer{err: errors.New("the chosen item is not a file on this Mac")}
				return
			}
			done <- answer{path: path}
		})
		panel.Send(sel("beginSheetModalForWindow:completionHandler:"), w.win, block)
		// The panel copied the block and keeps it until it has run.
		block.Release()
	})
	a := <-done
	return a.path, a.err
}

// mainMenu is the menu bar. AppKit takes the shortcuts from it: without an
// Edit menu, copy and paste do nothing in a web view. An item without a
// target goes to whatever has the focus.
func mainMenu() objc.ID {
	name := goString(class("NSProcessInfo").Send(sel("processInfo")).Send(sel("processName")))
	type item struct {
		title, action, key string
		mods               uint
	}
	bar := class("NSMenu").Send(sel("new"))
	for _, m := range []struct {
		title string
		items []item
	}{
		{name, []item{
			{"Hide " + name, "hide:", "h", nsCommand},
			{"Hide Others", "hideOtherApplications:", "h", nsCommand | nsOption},
			{"Show All", "unhideAllApplications:", "", 0},
			{},
			{"Quit " + name, "terminate:", "q", nsCommand},
		}},
		{"Edit", []item{
			{"Undo", "undo:", "z", nsCommand},
			{"Redo", "redo:", "z", nsCommand | nsShift},
			{},
			{"Cut", "cut:", "x", nsCommand},
			{"Copy", "copy:", "c", nsCommand},
			{"Paste", "paste:", "v", nsCommand},
			{"Paste and Match Style", "pasteAsPlainText:", "v", nsCommand | nsOption | nsShift},
			{"Delete", "delete:", "", 0},
			{"Select All", "selectAll:", "a", nsCommand},
			{},
			{"Start Speaking", "startSpeaking:", "", 0},
			{"Stop Speaking", "stopSpeaking:", "", 0},
		}},
		{"Window", []item{
			{"Minimize", "performMiniaturize:", "m", nsCommand},
			{"Zoom", "performZoom:", "", 0},
			{},
			{"Full Screen", "toggleFullScreen:", "f", nsCommand | nsControl},
		}},
	} {
		menu := class("NSMenu").Send(sel("alloc")).Send(sel("initWithTitle:"), nsString(m.title))
		for _, it := range m.items {
			if it.title == "" {
				menu.Send(sel("addItem:"), class("NSMenuItem").Send(sel("separatorItem")))
				continue
			}
			mi := menu.Send(sel("addItemWithTitle:action:keyEquivalent:"), nsString(it.title), sel(it.action), nsString(it.key))
			mi.Send(sel("setKeyEquivalentModifierMask:"), it.mods)
		}
		top := bar.Send(sel("addItemWithTitle:action:keyEquivalent:"), nsString(m.title), objc.SEL(0), nsString(""))
		top.Send(sel("setSubmenu:"), menu)
		menu.Send(sel("release"))
	}
	return bar
}
