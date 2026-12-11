package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/maci0/subman/internal/model"
	"github.com/maci0/subman/internal/quota"
	"github.com/maci0/subman/internal/store"
)

// Hold the provider's responses until every account has sent a request.
func TestPollFetchesAccountsTogether(t *testing.T) {
	const accounts = 4
	root, err := store.Open(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range accounts {
		cred := fmt.Appendf(nil, `{"claudeAiOauth":{"accessToken":"tok%d"}}`, i)
		if _, err := root.Create(model.ImportRequest{Name: fmt.Sprintf("account %d", i), Provider: model.ProviderClaude}, cred); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var mu sync.Mutex
	arrived := make(map[string]bool)
	ready := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		token := r.Header.Get("Authorization")
		if !arrived[token] {
			arrived[token] = true
			if len(arrived) == accounts {
				close(ready)
			}
		}
		mu.Unlock()

		select {
		case <-ready:
		case <-ctx.Done():
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"five_hour":{"utilization":10,"resets_at":"2026-07-01T00:00:00Z"}}`))
	}))
	defer srv.Close()
	defer quota.TestingClaudeURL(srv.URL)()

	ov, err := New(root).Poll()
	if ctx.Err() != nil {
		t.Fatal("poll did not send a request for every account before waiting for responses")
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Accounts) != accounts {
		t.Fatalf("accounts: %d", len(ov.Accounts))
	}
	for _, v := range ov.Accounts {
		if v.Reading == nil || !v.Reading.OK {
			t.Fatalf("reading not stored: %+v", v.Reading)
		}
	}
}
