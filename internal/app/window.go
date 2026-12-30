package app

// Window is what the app asks of the window that shows it. The CLI has none.
type Window interface {
	// OpenFile asks for one file, starting in dir unless it is empty. The
	// path is "" when the operator cancelled.
	OpenFile(title, dir string) (string, error)
	// Emit tells the page that event happened.
	Emit(event string, data any)
	// OpenURL opens a link in the browser.
	OpenURL(url string)
}

// Attach connects the window once it is open. It is not a method of App,
// because Wails offers every exported method to the page.
func Attach(a *App, w Window) {
	a.window.Store(&w)
}

// shown is the window Attach connected, or nil before that, which is every
// call from the CLI.
func (a *App) shown() Window {
	if w := a.window.Load(); w != nil {
		return *w
	}
	return nil
}

// WindowMethods are the methods the page calls, as frontend/src/api.ts
// declares them. The macOS window without cgo offers these and no others.
var WindowMethods = []string{
	"Overview", "Providers", "Import", "UpdateAccount", "Delete",
	"Poll", "PollOne", "Renew", "RunLadder", "TestAccount",
	"CheckUpdate", "SaveSettings",
	"BeginLogin", "BeginRelogin", "CancelLogin", "CompleteLogin", "CompleteRelogin",
	"PickCredential", "ReplaceCredential",
}
