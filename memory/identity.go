// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package memory

import (
	"context"
	"net/http"
	"strings"
)

// Who writes a memory entry.
//
// The store is shared by every agent of an installation: Baron, Belochka, the
// owner themself and an external connector (Colleague in ChatGPT). A record
// has to say whose experience it is, or an agent reads someone else's event and
// tells it as its own ("я был в Сокольниках").
//
// The name is never taken from the text of a memory or from an argument when
// the connection already knows the caller: the HTTP door (/mcp) reads the
// X-Agent header that the host puts there (anytext-gui resolves an OAuth token
// into the signed agent name, local agents name themselves in their config).
// A caller without a header may pass the author argument of the tool — local
// callers are trusted as the owner anyway. Without either, the author is
// "owner": the person at this machine.

// AuthorKey is the context key that carries the caller's name.
type authorKey struct{}

// DefaultAuthor is written when nothing names the caller.
const DefaultAuthor = "owner"

// WithAuthor puts the caller's name into the context.
func WithAuthor(ctx context.Context, author string) context.Context {
	return context.WithValue(ctx, authorKey{}, cleanAuthor(author))
}

// AuthorFromContext returns the caller name from the context, "" when unknown.
func AuthorFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	name, _ := ctx.Value(authorKey{}).(string)
	return name
}

// AuthorOrDefault is the author to write into a record: the context name, or
// "owner" when the caller is unnamed.
func AuthorOrDefault(ctx context.Context) string {
	if name := AuthorFromContext(ctx); name != "" {
		return name
	}
	return DefaultAuthor
}

// cleanAuthor keeps the name short and single-line: it goes into stored JSON.
func cleanAuthor(s string) string {
	s = strings.TrimSpace(s)
	for _, r := range s {
		if r < 0x20 {
			return ""
		}
	}
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

// WithAuthorHeader is the HTTP middleware of the memory door: the X-Agent
// header becomes the author in the request context. The header is written by
// the host of the installation (anytext-gui) or by a local client; the door
// listens on loopback only.
func WithAuthorHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name := cleanAuthor(r.Header.Get("X-Agent")); name != "" {
			r = r.WithContext(WithAuthor(r.Context(), name))
		}
		next.ServeHTTP(w, r)
	})
}
