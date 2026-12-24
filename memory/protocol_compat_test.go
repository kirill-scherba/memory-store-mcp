// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package memory

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProtocolCompatDropsModernHeaderWithoutMeta(t *testing.T) {
	var gotHeader, gotBody string
	h := WithProtocolCompat(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("MCP-Protocol-Version")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
	}))

	// The ChatGPT connector: modern header, legacy initialize body (no _meta).
	body := `{"jsonrpc":"2.0","id":"0","method":"initialize","params":{"protocolVersion":"2026-07-28"}}`
	r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	r.Header.Set("MCP-Protocol-Version", "2026-07-28")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if gotHeader != "" {
		t.Fatalf("header kept: %q, want dropped", gotHeader)
	}
	if gotBody != body {
		t.Fatalf("body changed: %q", gotBody)
	}

	// A real modern request carries _meta and must be left untouched.
	modern := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`
	r = httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(modern))
	r.Header.Set("MCP-Protocol-Version", "2026-07-28")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if gotHeader != "2026-07-28" {
		t.Fatalf("modern header = %q, want kept", gotHeader)
	}

	// A legacy version header is not our business either way.
	r = httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	r.Header.Set("MCP-Protocol-Version", "2025-06-18")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if gotHeader != "2025-06-18" {
		t.Fatalf("legacy header = %q, want kept", gotHeader)
	}
}

func TestBodyHasProtocolMeta(t *testing.T) {
	if bodyHasProtocolMeta([]byte(`{"jsonrpc":"2.0","params":{"protocolVersion":"2026-07-28"}}`)) {
		t.Fatal("legacy body reported as modern")
	}
	if !bodyHasProtocolMeta([]byte(`{"jsonrpc":"2.0","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`)) {
		t.Fatal("modern body not recognised")
	}
}
