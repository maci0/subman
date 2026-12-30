package app

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"testing"
)

// The page's own list of calls is the Bridge interface in api.ts. A method
// missing from WindowMethods fails only on a Mac, and an extra one offers the
// page more than it uses.
func TestWindowMethodsMatchThePage(t *testing.T) {
	src, err := os.ReadFile("../../frontend/src/api.ts")
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?s)interface Bridge \{(.*?)\n\}`).FindSubmatch(src)
	if block == nil {
		t.Fatal("api.ts has no Bridge interface")
	}
	var want []string
	for _, m := range regexp.MustCompile(`(?m)^  (\w+)\(`).FindAllSubmatch(block[1], -1) {
		want = append(want, string(m[1]))
	}
	got := slices.Sorted(slices.Values(WindowMethods))
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("WindowMethods %v\napi.ts        %v", got, want)
	}
	for _, name := range got {
		if !reflect.ValueOf(&App{}).MethodByName(name).IsValid() {
			t.Errorf("App has no method %s", name)
		}
	}
}
