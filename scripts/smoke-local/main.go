// Command smoke-local checks a source-booted Cloud on a loopback listener.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func main() {
	address := flag.String("base", "http://127.0.0.1:8080", "loopback Cloud origin")
	collection := flag.String("collection", "", "disposable Base collection with a writable title field (enables CRUD)")
	flag.Parse()
	if err := run(*address, *collection, os.Getenv("SMOKE_BASE_TOKEN")); err != nil {
		fmt.Fprintln(os.Stderr, "smoke-local:", err)
		os.Exit(1)
	}
}

func run(address, collection, token string) error {
	origin, err := url.Parse(address)
	if err != nil || origin.Scheme != "http" || !net.ParseIP(origin.Hostname()).IsLoopback() ||
		origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" ||
		(origin.Path != "" && origin.Path != "/") {
		return errors.New("-base must be an HTTP origin with a loopback IP address")
	}
	if collection != "" && token == "" {
		return errors.New("-collection requires SMOKE_BASE_TOKEN")
	}

	client := &http.Client{
		Transport: &http.Transport{},
		Timeout:   25 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Host != origin.Host || req.URL.Scheme != origin.Scheme || len(via) > 1 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	request := func(method, path, body, bearer string) ([]byte, int, error) {
		req, err := http.NewRequest(method, strings.TrimSuffix(address, "/")+path, strings.NewReader(body))
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Accept", "application/json")
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, 0, err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		return data, resp.StatusCode, err
	}

	for _, path := range []string{"/healthz", "/v1/base/health", "/v1/kms/health", "/v1/workflow/health"} {
		var health struct{ Status string }
		body, status, err := request(http.MethodGet, path, "", "")
		if err != nil || status != http.StatusOK || json.Unmarshal(body, &health) != nil || health.Status != "ok" {
			return fmt.Errorf("GET %s: expected 200 and status ok (HTTP %d, status %q, error %v)", path, status, health.Status, err)
		}
		fmt.Println("PASS GET", path)
	}

	var surface struct {
		OpenAPI string
		Paths   map[string]json.RawMessage
	}
	body, status, err := request(http.MethodGet, "/v1/openapi.json", "", "")
	if err != nil || status != http.StatusOK || json.Unmarshal(body, &surface) != nil ||
		!strings.HasPrefix(surface.OpenAPI, "3.") || len(surface.Paths["/v1/base/health"]) == 0 {
		return fmt.Errorf("GET /v1/openapi.json: expected OpenAPI 3 with Base health (HTTP %d, error %v)", status, err)
	}
	fmt.Println("PASS GET /v1/openapi.json")

	var rpc struct {
		JSONRPC string
		ID      int
		Error   json.RawMessage
		Result  struct {
			Tools []struct{ Name string }
		}
	}
	body, status, err = request(http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`, "")
	if err != nil || status != http.StatusOK || json.Unmarshal(body, &rpc) != nil ||
		rpc.JSONRPC != "2.0" || rpc.ID != 1 || len(rpc.Error) != 0 {
		return fmt.Errorf("POST /mcp tools/list: expected successful JSON-RPC response (HTTP %d, error %v)", status, err)
	}
	for _, tool := range rpc.Result.Tools {
		if tool.Name == "base" {
			fmt.Println("PASS POST /mcp tools/list (base)")
			if collection == "" {
				fmt.Println("SKIP Base CRUD (supply -collection and SMOKE_BASE_TOKEN)")
				return nil
			}
			return crud(request, collection, token)
		}
	}
	return errors.New("POST /mcp tools/list: Base tool missing")
}

func crud(request func(string, string, string, string) ([]byte, int, error), collection, token string) (err error) {
	path := "/v1/base/collections/" + url.PathEscape(collection) + "/records"
	check := func(method, path, payload string, expected int) ([]byte, error) {
		data, status, err := request(method, path, payload, token)
		if err != nil || status != expected {
			return nil, fmt.Errorf("Base %s %s: expected HTTP %d (got %d, error %v)", method, path, expected, status, err)
		}
		return data, nil
	}
	type record struct{ ID, Title string }
	data, err := check(http.MethodPost, path, `{"title":"cloud smoke"}`, http.StatusOK)
	if err != nil {
		return err
	}
	var created record
	if err := json.Unmarshal(data, &created); err != nil || created.ID == "" {
		return errors.New("Base create did not return a record ID")
	}
	path += "/" + url.PathEscape(created.ID)
	deleted := false
	defer func() {
		if !deleted {
			_, cleanupErr := check(http.MethodDelete, path, "", http.StatusNoContent)
			err = errors.Join(err, cleanupErr)
		}
	}()
	if created.Title != "cloud smoke" {
		return errors.New("Base create returned the wrong title")
	}
	if _, err := check(http.MethodPatch, path, `{"title":"cloud smoke updated"}`, http.StatusOK); err != nil {
		return err
	}
	data, err = check(http.MethodGet, path, "", http.StatusOK)
	if err != nil {
		return err
	}
	var read record
	if err := json.Unmarshal(data, &read); err != nil || read.ID != created.ID || read.Title != "cloud smoke updated" {
		return errors.New("Base read did not return the updated record")
	}
	if _, err := check(http.MethodDelete, path, "", http.StatusNoContent); err != nil {
		return err
	}
	deleted = true
	if _, err := check(http.MethodGet, path, "", http.StatusNotFound); err != nil {
		return err
	}
	fmt.Println("PASS Base create, update, read and delete")
	return nil
}
