// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package memory

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
)

func TestWithAuthorHeader(t *testing.T) {
	var seen string
	h := WithAuthorHeader(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = AuthorFromContext(r.Context())
	}))
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	r.Header.Set("X-Agent", " colleague ")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if seen != "colleague" {
		t.Fatalf("author = %q, want colleague", seen)
	}

	seen = ""
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/mcp", nil))
	if seen != "" {
		t.Fatalf("author without header = %q, want empty", seen)
	}
}

func TestCleanAuthor(t *testing.T) {
	cases := map[string]string{
		"baron":                  "baron",
		" colleague ":            "colleague",
		"bad\nname":              "",
		strings.Repeat("a", 100): strings.Repeat("a", 64),
	}
	for in, want := range cases {
		if got := cleanAuthor(in); got != want {
			t.Errorf("cleanAuthor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMemorySaveAuthorFromContext(t *testing.T) {
	store := newTestStorage(t)
	tool := memorySaveTool(store)

	req := newToolRequest(map[string]interface{}{
		"key":  "memory/test/author-colleague",
		"text": "Colleague wrote this",
	})
	ctx := WithAuthor(context.Background(), "colleague")
	res, err := tool.Handler(ctx, req)
	if err != nil {
		t.Fatalf("Handler error = %v", err)
	}
	if text := res.Content[0].(mcp.TextContent).Text; !strings.Contains(text, "Author: colleague") {
		t.Fatalf("result = %q, want author line", text)
	}
	got, err := store.Get("memory/test/author-colleague")
	if err != nil || got.Author != "colleague" {
		t.Fatalf("stored author = %q (err %v), want colleague", got.Author, err)
	}
}

func TestMemorySaveAuthorArgumentAndDefault(t *testing.T) {
	store := newTestStorage(t)
	tool := memorySaveTool(store)

	// No context name: the argument names the caller (local agent).
	req := newToolRequest(map[string]interface{}{
		"key":    "memory/test/author-arg",
		"text":   "Baron wrote this",
		"author": "baron",
	})
	if _, err := tool.Handler(context.Background(), req); err != nil {
		t.Fatalf("Handler error = %v", err)
	}
	got, err := store.Get("memory/test/author-arg")
	if err != nil || got.Author != "baron" {
		t.Fatalf("stored author = %q (err %v), want baron", got.Author, err)
	}

	// Connection name wins over the argument.
	req = newToolRequest(map[string]interface{}{
		"key":    "memory/test/author-header-wins",
		"text":   "who wins",
		"author": "baron",
	})
	if _, err := tool.Handler(WithAuthor(context.Background(), "colleague"), req); err != nil {
		t.Fatalf("Handler error = %v", err)
	}
	got, _ = store.Get("memory/test/author-header-wins")
	if got.Author != "colleague" {
		t.Fatalf("stored author = %q, want colleague (connection wins)", got.Author)
	}

	// Nothing names the caller: the record belongs to the owner.
	req = newToolRequest(map[string]interface{}{
		"key":  "memory/test/author-default",
		"text": "unnamed caller",
	})
	if _, err := tool.Handler(context.Background(), req); err != nil {
		t.Fatalf("Handler error = %v", err)
	}
	got, _ = store.Get("memory/test/author-default")
	if got.Author != DefaultAuthor {
		t.Fatalf("stored author = %q, want %q", got.Author, DefaultAuthor)
	}
}

func TestExtractedFactsCarryAuthor(t *testing.T) {
	store := newTestStorage(t)
	facts := []ExtractedFact{{Content: "fact", Summary: "s"}}
	keys := store.saveExtractedFacts(facts, "colleague")
	if len(keys) != 1 {
		t.Fatalf("saved %d facts, want 1", len(keys))
	}
	got, err := store.Get(keys[0])
	if err != nil || got == nil || got.Author != "colleague" {
		t.Fatalf("stored author = %q (err %v), want colleague", got.Author, err)
	}
}
