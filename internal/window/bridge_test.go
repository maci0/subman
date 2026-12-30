package window

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/fstest"
)

type form struct {
	Name string `json:"name"`
}

type target struct{ hidden int }

func (*target) Join(f form, n int) (string, error) { return strings.Repeat(f.Name, n), nil }
func (*target) Fail() (string, error)              { return "ignored", errors.New(`bad "quote" </script>`) }
func (*target) Drop(string) error                  { return nil }
func (*target) List() []int                        { return []int{1, 2} }
func (*target) Nothing()                           {}
func (*target) Panic() error                       { panic("boom") }
func (*target) Channel() any                       { return make(chan int) }
func (t *target) Hidden()                          { t.hidden++ }
func (*target) Odd() (int, int)                    { return 1, 2 }

func TestBridgeCall(t *testing.T) {
	b, err := newBridge(&target{}, []string{"Join", "Fail", "Drop", "List", "Nothing", "Panic", "Channel"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ body, want string }{
		{`{"id":1,"method":"Join","args":[{"name":"ab"},2]}`, `__subman.reply(1,null,"abab")`},
		{`{"id":2,"method":"Fail","args":[]}`, `__subman.reply(2,"bad \"quote\" \u003c/script\u003e",null)`},
		{`{"id":3,"method":"Drop","args":["x"]}`, `__subman.reply(3,null,null)`},
		{`{"id":4,"method":"List"}`, `__subman.reply(4,null,[1,2])`},
		{`{"id":5,"method":"Nothing","args":[]}`, `__subman.reply(5,null,null)`},
		{`{"id":6,"method":"Panic","args":[]}`, `__subman.reply(6,"Panic failed: boom",null)`},
		{`{"id":7,"method":"Hidden","args":[]}`, `__subman.reply(7,"no method \"Hidden\"",null)`},
		{`{"id":8,"method":"Drop","args":[]}`, `__subman.reply(8,"Drop takes 1 arguments, got 0",null)`},
	} {
		m, err := parseMessage(c.body)
		if err != nil {
			t.Fatal(c.body, err)
		}
		if got := b.call(m); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.body, got, c.want)
		}
	}
	for _, body := range []string{
		`{"id":9,"method":"Join","args":["not a form",2]}`,
		`{"id":9,"method":"Join","args":[{"name":"a"},1.5]}`,
		`{"id":9,"method":"Channel","args":[]}`,
	} {
		m, err := parseMessage(body)
		if err != nil {
			t.Fatal(err)
		}
		if got := b.call(m); !strings.HasPrefix(got, `__subman.reply(9,"`) || !strings.HasSuffix(got, `,null)`) {
			t.Errorf("%s was not refused: %s", body, got)
		}
	}
}

func TestNewBridgeRefusesBadMethods(t *testing.T) {
	for _, name := range []string{"Missing", "Odd"} {
		if _, err := newBridge(&target{}, []string{name}); err == nil {
			t.Errorf("%s was bound", name)
		}
	}
}

func TestParseMessageRefuses(t *testing.T) {
	for _, body := range []string{
		"", "null", "[]", "{", `{"id":1}`, `{"id":-1,"method":"A"}`,
		`{"method":"A","open":"https://example.com"}`,
		`{"method":"` + strings.Repeat("a", maxMessage) + `"}`,
	} {
		if _, err := parseMessage(body); err == nil {
			t.Errorf("accepted %.40q", body)
		}
	}
}

func FuzzMessage(f *testing.F) {
	f.Add(`{"id":1,"method":"Join","args":[{"name":"a"},1]}`)
	f.Add(`{"open":"https://example.com"}`)
	b, err := newBridge(&target{}, []string{"Drop", "Fail", "List"})
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, body string) {
		m, err := parseMessage(body)
		if err != nil || m.Open != "" {
			return
		}
		// Whatever the page sent, the reply is one call whose arguments are JSON.
		args, ok := strings.CutPrefix(b.call(m), "__subman.reply(")
		if !ok || !json.Valid([]byte("["+strings.TrimSuffix(args, ")")+"]")) {
			t.Fatalf("%q answered %q", body, args)
		}
	})
}

func TestEmitScript(t *testing.T) {
	got, err := emitScript("polled", "a\u2028</script>")
	if want := `__subman.emit(...["polled","a\u2028\u003c/script\u003e"])`; err != nil || got != want {
		t.Fatalf("%s, %v", got, err)
	}
}

func TestExternalURL(t *testing.T) {
	for _, ok := range []string{"https://claude.ai/oauth/authorize?a=b&c=d%20e#f", "http://localhost:1455/x"} {
		if got, err := externalURL(ok); err != nil || got != ok {
			t.Errorf("%s: %q, %v", ok, got, err)
		}
	}
	for _, bad := range []string{
		"", "/etc/passwd", "file:///etc/passwd", "javascript:alert(1)", "data:text/html,x", "subman://app/",
		"https:", "https:///x", "https://:80/", "https://a.example/\nx", "https://a.example/ x", " https://a.example",
		"x-apple.systempreferences:",
	} {
		if got, err := externalURL(bad); err == nil {
			t.Errorf("%q was allowed as %q", bad, got)
		}
	}
}

func TestPageFile(t *testing.T) {
	assets := fstest.MapFS{
		"index.html":    {Data: []byte("page")},
		"assets/a.js":   {Data: []byte("js")},
		"fonts/f.woff2": {Data: []byte("font")},
	}
	for _, c := range []struct {
		path, body, contentType string
		status                  int
	}{
		{"/", "page", "text/html; charset=utf-8", 200},
		{"", "page", "text/html; charset=utf-8", 200},
		{"/assets/a.js", "js", "text/javascript; charset=utf-8", 200},
		{"/fonts/f.woff2", "font", "font/woff2", 200},
		{"/../../index.html", "page", "text/html; charset=utf-8", 200},
		{"/assets", "", "text/plain; charset=utf-8", 404},
		{"/missing", "", "text/plain; charset=utf-8", 404},
	} {
		body, contentType, status := pageFile(assets, c.path)
		if string(body) != c.body || contentType != c.contentType || status != c.status {
			t.Errorf("%q: %q %q %d", c.path, body, contentType, status)
		}
	}
}
