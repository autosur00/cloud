// local-smoke exercises a loopback Cloud instance using only the Go standard library.
package main

import (
	"encoding/json"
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

type smoke struct {
	base   *url.URL
	client *http.Client
	token  string
}

func loopback(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err == nil && u.Scheme == "http" && u.User == nil && u.Path == "" &&
		u.RawQuery == "" && u.Fragment == "" {
		if ip := net.ParseIP(u.Hostname()); ip != nil && ip.IsLoopback() {
			return u, nil
		}
	}
	return nil, fmt.Errorf("expected an HTTP URL with a literal loopback address and no path")
}

func main() {
	address := flag.String("url", "http://127.0.0.1:8080", "Cloud loopback URL")
	flag.Parse()
	base, err := loopback(*address)
	token := strings.TrimSpace(os.Getenv("SMOKE_TOKEN"))
	if err == nil && token == "" {
		err = fmt.Errorf("SMOKE_TOKEN must contain a local IAM token with Base administration access")
	}
	if err == nil {
		s := smoke{base: base, token: token, client: &http.Client{
			Timeout:   30 * time.Second,
			Transport: &http.Transport{},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if req.URL.Scheme != base.Scheme || req.URL.Host != base.Host || len(via) > 3 {
					return http.ErrUseLastResponse
				}
				return nil
			},
		}}
		err = s.run()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "local smoke:", err)
		os.Exit(1)
	}
}

func (s smoke) request(method, path, body string, want int, into any) error {
	req, err := http.NewRequest(method, s.base.String()+path, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.HasPrefix(path, "/v1/base/collections") {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	res, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		return fmt.Errorf("%s %s: HTTP %d, want %d", method, path, res.StatusCode, want)
	}
	if into != nil {
		if err := json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(into); err != nil {
			return fmt.Errorf("%s %s: %w", method, path, err)
		}
	}
	return nil
}

func (s smoke) run() error {
	for _, path := range []string{"/healthz", "/v1/base/health", "/v1/kms/health", "/v1/workflow/health"} {
		var health struct{ Status string }
		if err := s.request("GET", path, "", 200, &health); err != nil {
			return err
		}
		if health.Status != "ok" {
			return fmt.Errorf("%s: health status %q, want ok", path, health.Status)
		}
		fmt.Println("PASS", path)
	}

	var spec struct {
		Version string                     `json:"openapi"`
		Paths   map[string]json.RawMessage `json:"paths"`
	}
	if err := s.request("GET", "/v1/openapi.json", "", 200, &spec); err != nil {
		return err
	}
	if _, hasBaseHealth := spec.Paths["/v1/base/health"]; !strings.HasPrefix(spec.Version, "3.") || !hasBaseHealth {
		return fmt.Errorf("/v1/openapi.json: expected an OpenAPI 3 document describing /v1/base/health")
	}
	fmt.Println("PASS /v1/openapi.json")

	var rpc struct {
		Version string          `json:"jsonrpc"`
		ID      int             `json:"id"`
		Error   json.RawMessage `json:"error"`
		Result  struct {
			Tools []struct{ Name string }
		}
	}
	if err := s.request("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, 200, &rpc); err != nil {
		return err
	}
	if rpc.Version != "2.0" || rpc.ID != 1 || len(rpc.Error) != 0 {
		return fmt.Errorf("/mcp tools/list: expected a successful JSON-RPC reply")
	}
	foundBase := false
	for _, tool := range rpc.Result.Tools {
		if tool.Name == "" {
			return fmt.Errorf("/mcp tools/list: tool without a name")
		}
		foundBase = foundBase || tool.Name == "base"
	}
	if !foundBase {
		return fmt.Errorf("/mcp tools/list: Base tool missing")
	}
	fmt.Println("PASS /mcp tools/list (base)")

	if err := s.baseCRUD(); err != nil {
		return err
	}
	fmt.Println("PASS /v1/base record CRUD")
	return nil
}

func (s smoke) baseCRUD() (err error) {
	const collections = "/v1/base/collections"
	name := fmt.Sprintf("local_smoke_%d", time.Now().UnixNano())
	// An IAM org admin can manage the schema, but its record requests still
	// have to satisfy the collection's access rules.
	const signedIn = `@request.auth.id != ""`
	body := fmt.Sprintf(`{
		"name": %q,
		"type": "base",
		"fields": [{"name":"title","type":"text","required":true}],
		"createRule": %[2]q,
		"viewRule": %[2]q,
		"updateRule": %[2]q,
		"deleteRule": %[2]q
	}`, name, signedIn)
	if err := s.request("POST", collections, body, 200, nil); err != nil {
		return err
	}
	collection := collections + "/" + name
	defer func() {
		if cleanupErr := s.request("DELETE", collection, "", 204, nil); cleanupErr != nil {
			if err == nil {
				err = cleanupErr
			} else {
				err = fmt.Errorf("%w (cleanup: %v)", err, cleanupErr)
			}
		}
	}()

	var record struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	records := collection + "/records"
	if err := s.request("POST", records, `{"title":"original"}`, 200, &record); err != nil {
		return err
	}
	id := record.ID
	if id == "" || record.Title != "original" {
		return fmt.Errorf("create record: expected an ID and the original title")
	}
	path := records + "/" + url.PathEscape(id)
	for _, title := range []string{"original", "updated"} {
		if title == "updated" {
			if err := s.request("PATCH", path, `{"title":"updated"}`, 200, nil); err != nil {
				return err
			}
		}
		record.ID, record.Title = "", ""
		if err := s.request("GET", path, "", 200, &record); err != nil {
			return err
		}
		if record.ID != id || record.Title != title {
			return fmt.Errorf("read record: expected the created ID and %q title", title)
		}
	}
	if err := s.request("DELETE", path, "", 204, nil); err != nil {
		return err
	}
	return s.request("GET", path, "", 404, nil)
}
