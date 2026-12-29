package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var app = &mcp.Implementation{Name: "keyes", Version: "0.1.0"}
var quiet = slog.New(slog.DiscardHandler)

type slot struct {
	wire   *outbound
	client *mcp.ClientSession
}

type pool struct {
	src       source
	transport *http.Transport
	token     string
	mu        sync.Mutex
	idle      []*slot
	count     int
	closed    bool
}

func newPool(s source) (*pool, error) {
	p := &pool{src: s}
	if s.URL == "demo://local" && s.TokenEnv == "" {
		return p, nil
	}
	var err error
	p.transport, p.token, err = transportFor(s)
	return p, err
}

func (p *pool) open(ctx context.Context, s *slot) error {
	var t mcp.Transport
	if p.src.URL == "demo://local" {
		a, b := mcp.NewInMemoryTransports()
		if _, err := demo().Connect(ctx, a, nil); err != nil {
			return err
		}
		t = b
	} else {
		client := &http.Client{Transport: s.wire, Timeout: 20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		t = &mcp.StreamableClientTransport{Endpoint: p.src.URL, HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1, MaxEventSize: maxResponse}
	}
	c := mcp.NewClient(app, &mcp.ClientOptions{Logger: quiet, Capabilities: &mcp.ClientCapabilities{}})
	var err error
	s.client, err = c.Connect(ctx, t, &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	return err
}

func (p *pool) take() *slot {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	if n := len(p.idle); n > 0 {
		s := p.idle[n-1]
		p.idle[n-1] = nil
		p.idle = p.idle[:n-1]
		s.wire.status.Store(0)
		return s
	}
	if p.count >= 4 {
		return nil
	}
	p.count++
	return &slot{wire: &outbound{base: p.transport, token: p.token}}
}

func (p *pool) release(s *slot, healthy bool) {
	p.mu.Lock()
	if healthy && !p.closed {
		p.idle = append(p.idle, s)
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	if s.client != nil {
		s.client.Close()
	}
	p.mu.Lock()
	p.count--
	p.mu.Unlock()
}

func (p *pool) close() {
	p.mu.Lock()
	p.closed = true
	idle := p.idle
	p.idle = nil
	p.mu.Unlock()
	for _, s := range idle {
		s.client.Close()
	}
	if p.transport != nil {
		p.transport.CloseIdleConnections()
	}
}

// Lease one session exclusively. On ambiguous failure retire it. Never
// replay an operation, even when the peer reports a stale session.
func (p *pool) use(ctx context.Context, fn func(context.Context, *mcp.ClientSession) error) error {
	s := p.take()
	if s == nil {
		return &providerError{"busy", "source busy"}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var err error
	if s.client == nil {
		err = p.open(ctx, s)
	}
	if err == nil {
		err = fn(ctx, s.client)
	}
	status := s.wire.status.Load()
	p.release(s, err == nil)
	if err == nil {
		return nil
	}
	switch status {
	case 401:
		return &providerError{"authentication", "upstream authentication failed; check token and restart"}
	case 403:
		return &providerError{"forbidden", "upstream access denied; check scopes"}
	case 413:
		return &providerError{"payload_limit", "upstream payload too large"}
	case 429:
		return &providerError{"provider_rate_limit", "upstream rate limited"}
	}
	if ctx.Err() != nil {
		return &providerError{"interrupted", "request cancelled or timed out"}
	}
	return errors.New("upstream unavailable or incompatible")
}

func (p *pool) list(ctx context.Context) ([]*mcp.Tool, error) {
	var tools []*mcp.Tool
	err := p.use(ctx, func(ctx context.Context, c *mcp.ClientSession) error {
		params := &mcp.ListToolsParams{}
		for range 8 {
			page, err := c.ListTools(ctx, params)
			if err != nil {
				return err
			}
			tools = append(tools, page.Tools...)
			if len(tools) > 2048 {
				return errors.New("too many tools")
			}
			if page.NextCursor == "" {
				return nil
			}
			params.Cursor = page.NextCursor
		}
		return errors.New("too many pages")
	})
	return tools, err
}

type providerError struct{ kind, message string }

func (e *providerError) Error() string { return e.message }
