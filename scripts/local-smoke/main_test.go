package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalSmoke(t *testing.T) {
	for _, failRead := range []bool{false, true} {
		t.Run(fmt.Sprintf("failRead=%t", failRead), func(t *testing.T) {
			var deletedCollection bool
			collection := ""
			title := ""
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				path := r.URL.Path
				const collections = "/v1/base/collections"
				if strings.HasPrefix(path, collections) && r.Header.Get("Authorization") != "Bearer fixture" {
					w.WriteHeader(401)
					return
				}
				switch {
				case path == "/healthz", path == "/v1/kms/health", path == "/v1/workflow/health":
					fmt.Fprint(w, `{"status":"ok"}`)
				case path == "/v1/openapi.json":
					fmt.Fprint(w, `{"openapi":"3.1.0","paths":{"/healthz":{}}}`)
				case path == "/mcp" && r.Method == "POST":
					fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"base"}]}}`)
				case path == collections && r.Method == "POST":
					var body struct{ Name string }
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
						w.WriteHeader(400)
						return
					}
					collection = collections + "/" + body.Name
				case path == collection && r.Method == "DELETE":
					deletedCollection = true
					w.WriteHeader(204)
				case path == collection+"/records" && r.Method == "POST":
					title = "original"
					fmt.Fprint(w, `{"id":"test-record","title":"original"}`)
				case path == collection+"/records/test-record":
					switch r.Method {
					case "GET":
						if title == "" {
							w.WriteHeader(404)
						} else if failRead {
							fmt.Fprint(w, `{"id":"test-record","title":"wrong"}`)
						} else {
							fmt.Fprintf(w, `{"id":"test-record","title":%q}`, title)
						}
					case "PATCH":
						title = "updated"
					case "DELETE":
						title = ""
						w.WriteHeader(204)
					default:
						w.WriteHeader(405)
					}
				default:
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			base, err := loopback(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			s := smoke{base: base, client: server.Client(), token: "fixture"}
			if err := s.run(); (err != nil) != failRead {
				t.Fatalf("run() = %v, want error: %t", err, failRead)
			}
			if !deletedCollection {
				t.Fatal("temporary collection was not removed")
			}
		})
	}
}
