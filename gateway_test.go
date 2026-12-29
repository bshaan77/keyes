package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func build(t testing.TB, c config) *gateway {
	t.Helper()
	g, err := compile(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.close)
	return g
}

func connect(t testing.TB, tr mcp.Transport) *mcp.ClientSession {
	t.Helper()
	c, err := mcp.NewClient(app, nil).Connect(t.Context(), tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func call(t testing.TB, c *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	r, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func resultText(t testing.TB, r *mcp.CallToolResult) string {
	t.Helper()
	if len(r.Content) == 0 {
		t.Fatal("empty response")
	}
	return r.Content[0].(*mcp.TextContent).Text
}

func TestCatalogAndPolicy(t *testing.T) {
	cfg := demoConfig()
	cfg.Sources[0].Tools = append(cfg.Sources[0].Tools, toolSpec{Name: "hidden", Access: "off"}, toolSpec{Name: "save", Access: "write", Description: "save", Schema: json.RawMessage(`{"type":"object"}`)})
	g := build(t, cfg)
	a, b := mcp.NewInMemoryTransports()
	if _, err := g.server().Connect(t.Context(), a, nil); err != nil {
		t.Fatal(err)
	}
	client := connect(t, b)
	found := call(t, client, "find", map[string]string{"query": "words"})
	if found.IsError || !strings.Contains(resultText(t, found), "inputSchema") || !strings.Contains(resultText(t, found), "bench__count_words") {
		t.Fatal(found)
	}
	for _, args := range []map[string]any{
		{"tool": "bench__save", "arguments": map[string]any{}},
		{"tool": "bench__hidden", "arguments": map[string]any{}},
		{"tool": "bench__count_words", "arguments": map[string]any{"text": "ok", "extra": 1}},
		{"tool": "bench__count_words", "arguments": map[string]any{"text": 2}},
		{"tool": "bench__count_words", "arguments": map[string]any{}, "url": "override"},
	} {
		if !call(t, client, "read", args).IsError {
			t.Fatal("unexpected access")
		}
	}
	if g.pools[0].count != 0 {
		t.Fatal("search or denied call reached upstream")
	}
	r := call(t, client, "read", map[string]any{"tool": "bench__count_words", "arguments": map[string]string{"text": "one two three"}})
	if resultText(t, r) != "3 words" {
		t.Fatal(r)
	}
}

func TestInvalidConfig(t *testing.T) {
	for _, change := range []func(*source){
		func(s *source) { s.Tools[0].Access = "auto" },
		func(s *source) { s.Tools = append(s.Tools, s.Tools[0]) },
		func(s *source) {
			s.Tools[0].Schema = json.RawMessage(`{"type":"object","$ref":"https://example.org/schema"}`)
		},
		func(s *source) { s.URL = "https://example.org"; s.TokenEnv = "LATCHWAY_TOKEN" },
		func(s *source) {
			s.URL = "https://example.org"
			s.TokenEnv = "LATCHWAY_UNSET_TEST"
			t.Setenv(s.TokenEnv, "")
		},
	} {
		c := demoConfig()
		change(&c.Sources[0])
		if _, err := compile(c); err == nil {
			t.Error("invalid config accepted")
		}
	}
	path := t.TempDir() + "/config.json"
	for _, content := range []string{`{"typo":true}`, `{}{}`} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readConfig(path); err == nil {
			t.Error("expected decoding error")
		}
	}
}

type roundFunc func(*http.Request) (*http.Response, error)

func (f roundFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNetworkPolicy(t *testing.T) {
	for _, ip := range []string{"::1", "127.0.0.1", "::ffff:10.0.0.1", "169.254.169.254", "100.64.12.1", "192.168.0.1", "fc00::1", "64:ff9b::1", "198.18.0.1", "0.0.0.0"} {
		if public(netip.MustParseAddr(ip)) {
			t.Errorf("permitted %s", ip)
		}
	}
	for _, u := range []string{"http://example.org", "https://127.0.0.1", "https://a:b@example.org", "https://example.org/?secret", "https://example.org:444", "https://example.org/#frag"} {
		if _, _, err := transportFor(source{URL: u}); err == nil {
			t.Error(u)
		}
	}
	tr, _, err := transportFor(source{URL: "https://localhost/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tr.DialContext(t.Context(), "tcp", "localhost:443"); err == nil || !strings.Contains(err.Error(), "destination blocked") {
		t.Fatal(err)
	}
	for _, size := range []int64{-1, maxResponse + 1} {
		o := outbound{base: roundFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, ContentLength: size, Body: io.NopCloser(bytes.NewReader(make([]byte, maxResponse+1)))}, nil
		})}
		resp, err := o.RoundTrip(httptest.NewRequest("GET", "https://example.org", nil))
		if err == nil {
			_, err = io.ReadAll(resp.Body)
			resp.Body.Close()
		}
		if err == nil || o.status.Load() != 413 {
			t.Error("response cap inactive")
		}
	}
}

func TestHTTP(t *testing.T) {
	cfg := demoConfig()
	cfg.Mode = "direct"
	g := build(t, cfg)
	token := strings.Repeat("x", 32)
	server := httptest.NewServer(g.handler(token))
	defer server.Close()
	for _, origin := range []string{"", "https://example.org"} {
		req, _ := http.NewRequest("POST", server.URL+"/mcp", nil)
		want := 401
		if origin != "" {
			req.Header.Set("Origin", origin)
			req.Header.Set("Authorization", "Bearer "+token)
			want = 403
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Error(resp.StatusCode)
		}
	}
	client := connect(t, &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp", HTTPClient: &http.Client{Transport: &outbound{base: http.DefaultTransport, token: token}}, DisableStandaloneSSE: true})
	r := call(t, client, "bench__count_words", map[string]string{"text": "hello world"})
	if resultText(t, r) != "2 words" {
		t.Fatal(r)
	}
}

func upstream(t testing.TB, h http.Handler) *pool {
	// Replace only the test endpoint's dial policy with the httptest TLS trust root.
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	p := &pool{src: source{URL: srv.URL}, transport: srv.Client().Transport.(*http.Transport), token: "upstream-only"}
	t.Cleanup(p.close)
	return p
}

func mcpHandler() http.Handler {
	server := demo()
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{JSONResponse: true})
}

func count(ctx context.Context, c *mcp.ClientSession) error {
	r, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "count_words", Arguments: map[string]string{"text": "hello world"}})
	if err == nil && (r.IsError || r.Content[0].(*mcp.TextContent).Text != "2 words") {
		return fmt.Errorf("unexpected result")
	}
	return err
}

func TestSessionReuse(t *testing.T) {
	var requests atomic.Int32
	h := mcpHandler()
	p := upstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer upstream-only" {
			t.Error("wrong credentials")
		}
		requests.Add(1)
		h.ServeHTTP(w, r)
	}))
	for i := range 3 {
		if err := p.use(t.Context(), count); err != nil {
			t.Fatal(err)
		}
		if n := requests.Load(); int(n) != 3+i {
			t.Fatalf("%d requests for call %d", n, i)
		}
	}
}

func TestFailureHandling(t *testing.T) {
	for status, want := range map[int]string{401: "authentication", 403: "access denied", 429: "rate limited", 307: "unavailable", 503: "unavailable"} {
		var calls atomic.Int32
		p := upstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Location", "/other")
			http.Error(w, "private details", status)
		}))
		err := p.use(t.Context(), count)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "private") || calls.Load() != 1 {
			t.Errorf("%d: %v, %d requests", status, err, calls.Load())
		}
	}
}

func TestConcurrency(t *testing.T) {
	p := upstream(t, mcpHandler())
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 4 {
				if err := p.use(t.Context(), count); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	if p.count > 4 || p.count != len(p.idle) {
		t.Error("incorrect lease count")
	}
}

func BenchmarkCall(b *testing.B) {
	for _, reuse := range []bool{false, true} {
		b.Run(fmt.Sprintf("reuse=%v", reuse), func(b *testing.B) {
			var requests atomic.Int64
			h := mcpHandler()
			p := upstream(b, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); h.ServeHTTP(w, r) }))
			b.ReportAllocs()
			for b.Loop() {
				if err := p.use(b.Context(), count); err != nil {
					b.Fatal(err)
				}
				if !reuse {
					p.release(p.take(), false)
				}
			}
			b.ReportMetric(float64(requests.Load())/float64(b.N), "http-requests/op")
		})
	}
}

func TestNoReplay(t *testing.T) {
	var attempts atomic.Int32
	h := mcpHandler()
	p := upstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			r.Body.Close()
			var msg struct{ Method string }
			if err := json.Unmarshal(body, &msg); err != nil {
				t.Error(err)
				return
			}
			if msg.Method == "tools/call" && attempts.Add(1) == 1 {
				http.Error(w, "private", 503)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		h.ServeHTTP(w, r)
	}))
	if err := p.use(t.Context(), count); err == nil || attempts.Load() != 1 || p.count != 0 {
		t.Fatalf("expected one failed call, got %v attempts=%d", err, attempts.Load())
	}
	if err := p.use(t.Context(), count); err != nil || attempts.Load() != 2 {
		t.Fatalf("explicit second call failed: %v", err)
	}
}

func TestReadOnlyCatalog(t *testing.T) {
	g := build(t, demoConfig())
	a, b := mcp.NewInMemoryTransports()
	if _, err := g.server().Connect(t.Context(), a, nil); err != nil {
		t.Fatal(err)
	}
	c := connect(t, b)
	list, err := c.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != 2 {
		t.Fatal("only find and read should be available")
	}
	for _, tool := range list.Tools {
		if tool.Name == "write" || tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatal(tool.Name)
		}
	}
}

func TestSeparateSources(t *testing.T) {
	cfg := demoConfig()
	cfg.Sources = append(cfg.Sources, demoConfig().Sources[0])
	cfg.Sources[1].Name = "second"
	g := build(t, cfg)
	for _, r := range g.ordered {
		res, err := g.invoke(t.Context(), r.id, "read", json.RawMessage(`{"text":"once"}`))
		if err != nil || res.IsError {
			t.Fatal(err, res)
		}
	}
	if g.pools[0].idle[0].client == g.pools[1].idle[0].client {
		t.Fatal("sources shared a session")
	}
}

func BenchmarkSearch(b *testing.B) {
	cfg := demoConfig()
	s := &cfg.Sources[0]
	for i := range 999 {
		t := s.Tools[0]
		t.Name = fmt.Sprintf("other_%04d", i)
		s.Tools = append(s.Tools, t)
	}
	g := build(b, cfg)
	b.ReportAllocs()
	for b.Loop() {
		if len(g.search("other_0998").Matches) != 1 {
			b.Fatal("missing match")
		}
	}
}
