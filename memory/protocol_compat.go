// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package memory

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
)

// Protocol compatibility for clients that mix the two MCP eras.
//
// Protocol version 2026-07-28 made the protocol stateless: the version is stated in the
// MCP-Protocol-Version header AND in params._meta["io.modelcontextprotocol/protocolVersion"], and
// the server rejects a request carrying the modern header without the _meta field. The ChatGPT
// connector (openai-mcp/1.0.0) sends initialize with the legacy body (protocolVersion in params)
// while still stating the modern version in the header — the server answered
// 400 {"code":-32602,"message":"missing or invalid _meta field io.modelcontextprotocol/protocolVersion"}
// and the connector showed "tools unavailable" (24.12.2026: three calls, 134 bytes each).
//
// The door treats such a request as the legacy one it actually is: when a POST declares a modern
// version in the header but the body carries no _meta protocolVersion, the header is dropped and
// the legacy path runs (it negotiates 2025-11-25 and answers). A request that really speaks
// 2026-07-28 (with the _meta field) is left untouched and validated by the transport as before.
func WithProtocolCompat(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := strings.TrimSpace(r.Header.Get(mcp.HeaderProtocolVersion))
		if r.Method != http.MethodPost || !isModernVersion(header) || r.Body == nil {
			next.ServeHTTP(w, r)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if err != nil {
			http.Error(w, "read request body: "+err.Error(), http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if !bodyHasProtocolMeta(raw) {
			r.Header.Del(mcp.HeaderProtocolVersion)
		}
		next.ServeHTTP(w, r)
	})
}

// isModernVersion says whether the declared version belongs to the stateless era. The versions
// are ISO dates, so the string comparison is the date comparison.
func isModernVersion(v string) bool {
	return v != "" && v >= mcp.ProtocolVersion20260728
}

// bodyHasProtocolMeta reports whether a JSON-RPC request carries the protocol version in
// params._meta as the modern era requires. A batch or an unparsable body is left to the transport.
func bodyHasProtocolMeta(raw []byte) bool {
	var envelope struct {
		Params struct {
			Meta map[string]any `json:"_meta"`
		} `json:"params"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return true
	}
	_, ok := envelope.Params.Meta[mcp.MetaKeyProtocolVersion]
	return ok
}
