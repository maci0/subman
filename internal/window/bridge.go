// Package window is the macOS window without cgo: AppKit and WKWebView called
// through purego. Linux, Windows, and a macOS build with cgo use Wails.
//
// The bridge and the page are plain Go and build everywhere, so their checks
// are tested without a Mac.
package window

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"unicode"
)

// The page's origin. A message from any other origin is dropped.
const (
	pageScheme = "subman"
	pageHost   = "app"
	pageURL    = pageScheme + "://" + pageHost + "/"
)

// maxMessage bounds one message from the page. The largest real one is an
// account form.
const maxMessage = 1 << 20

//go:embed bridge.js
var bridgeJS string

// message is what bridge.js posts: a call, or a link to open.
type message struct {
	ID     uint64            `json:"id"`
	Method string            `json:"method"`
	Args   []json.RawMessage `json:"args"`
	Open   string            `json:"open"`
}

// bridge runs the methods the page may call. A method that is not listed does
// not exist for the page, exported or not.
type bridge struct {
	methods map[string]reflect.Value
	script  string
}

var errorType = reflect.TypeFor[error]()

// newBridge binds the named methods of target. Each returns nothing, a value,
// an error, or a value and an error.
func newBridge(target any, names []string) (*bridge, error) {
	b := &bridge{methods: make(map[string]reflect.Value, len(names))}
	v := reflect.ValueOf(target)
	for _, name := range names {
		m := v.MethodByName(name)
		if !m.IsValid() {
			return nil, fmt.Errorf("%T has no method %s", target, name)
		}
		t := m.Type()
		if t.IsVariadic() || t.NumOut() > 2 || t.NumOut() == 2 && t.Out(1) != errorType {
			return nil, fmt.Errorf("%s has a signature the page cannot call", name)
		}
		b.methods[name] = m
	}
	list, err := json.Marshal(names)
	if err != nil {
		return nil, err
	}
	b.script = strings.Replace(bridgeJS, "__METHODS__", string(list), 1)
	return b, nil
}

// parseMessage reads one message the page posted.
func parseMessage(body string) (message, error) {
	var m message
	if len(body) > maxMessage {
		return m, errors.New("message over the size limit")
	}
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		return m, fmt.Errorf("message is not valid: %w", err)
	}
	if (m.Method == "") == (m.Open == "") {
		return m, errors.New("message is neither a call nor a link")
	}
	return m, nil
}

// call runs m and returns the JavaScript that settles its promise.
func (b *bridge) call(m message) string {
	result, err := b.invoke(m)
	var out []byte
	if err == nil {
		out, err = json.Marshal(result)
	}
	if err != nil {
		text, _ := json.Marshal(err.Error()) // a string always encodes
		return fmt.Sprintf("__subman.reply(%d,%s,null)", m.ID, text)
	}
	return fmt.Sprintf("__subman.reply(%d,null,%s)", m.ID, out)
}

func (b *bridge) invoke(m message) (result any, err error) {
	fn, ok := b.methods[m.Method]
	if !ok {
		return nil, fmt.Errorf("no method %q", m.Method)
	}
	t := fn.Type()
	if len(m.Args) != t.NumIn() {
		return nil, fmt.Errorf("%s takes %d arguments, got %d", m.Method, t.NumIn(), len(m.Args))
	}
	in := make([]reflect.Value, t.NumIn())
	for i := range in {
		arg := reflect.New(t.In(i))
		if err := json.Unmarshal(m.Args[i], arg.Interface()); err != nil {
			return nil, fmt.Errorf("%s argument %d: %w", m.Method, i+1, err)
		}
		in[i] = arg.Elem()
	}
	// A panic in one call must not end the window.
	defer func() {
		if r := recover(); r != nil {
			result, err = nil, fmt.Errorf("%s failed: %v", m.Method, r)
		}
	}()
	out := fn.Call(in)
	if n := len(out); n > 0 && t.Out(n-1) == errorType {
		if e, _ := out[n-1].Interface().(error); e != nil {
			return nil, e
		}
		out = out[:n-1]
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out[0].Interface(), nil
}

// emitScript is the JavaScript that delivers an event to the page.
func emitScript(event string, data any) (string, error) {
	args, err := json.Marshal([]any{event, data})
	if err != nil {
		return "", err
	}
	return "__subman.emit(..." + string(args) + ")", nil
}

// externalURL checks a link before the browser gets it: http or https with a
// host, and nothing that could be another scheme or a local file.
func externalURL(raw string) (string, error) {
	if strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return "", errors.New("link holds a space or a control character")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("link is not a valid URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" {
		return "", errors.New("link is not http or https")
	}
	return u.String(), nil
}
