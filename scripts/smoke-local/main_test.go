package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	for _, tc := range []struct {
		name    string
		goodMCP bool
	}{{"crud", true}, {"missing Base tool", false}} {
		t.Run(tc.name, func(t *testing.T) {
			const records = "/v1/base/collections/notes/records"
			var title string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/healthz", "/v1/base/health", "/v1/kms/health", "/v1/workflow/health":
					io.WriteString(w, `{"status":"ok"}`)
				case "/v1/openapi.json":
					io.WriteString(w, `{"openapi":"3.1.0","paths":{"/v1/base/health":{}}}`)
				case "/mcp":
					if r.Method != http.MethodPost {
						t.Error("MCP did not receive POST")
					}
					http.Redirect(w, r, "/v1/mcp", http.StatusPermanentRedirect)
				case "/v1/mcp":
					body, _ := io.ReadAll(r.Body)
					if r.Method != http.MethodPost || !strings.Contains(string(body), "tools/list") {
						t.Error("MCP redirect lost POST or body")
					}
					name := "describe"
					if tc.goodMCP {
						name = "base"
					}
					io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"`+name+`"}]}}`)
				case records, records + "/record":
					if r.Header.Get("Authorization") != "Bearer local-test" {
						t.Error("missing Base token")
					}
					switch r.Method {
					case http.MethodPost:
						title = "cloud smoke"
					case http.MethodPatch:
						title = "cloud smoke updated"
					case http.MethodDelete:
						title = ""
						w.WriteHeader(http.StatusNoContent)
						return
					}
					if title == "" {
						w.WriteHeader(http.StatusNotFound)
						return
					}
					io.WriteString(w, `{"id":"record","title":"`+title+`"}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			err := run(server.URL, "notes", "local-test")
			if tc.goodMCP && err != nil {
				t.Fatal(err)
			}
			if !tc.goodMCP && (err == nil || !strings.Contains(err.Error(), "Base tool missing")) {
				t.Fatalf("expected missing Base tool, got %v", err)
			}
		})
	}
}
