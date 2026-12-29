package main

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func demo() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "workbench", Version: "1"}, &mcp.ServerOptions{Logger: quiet})
	mcp.AddTool(s, &mcp.Tool{Name: "count_words", Description: "Count whitespace-separated words in text."},
		func(ctx context.Context, req *mcp.CallToolRequest, in struct {
			Text string `json:"text"`
		}) (*mcp.CallToolResult, any, error) {
			return textResult(fmt.Sprintf("%d words", len(strings.Fields(in.Text)))), nil, nil
		})
	return s
}

func inspect(ctx context.Context, src source) error {
	if !sourceName.MatchString(src.Name) {
		return errors.New("invalid source name")
	}
	p, err := newPool(src)
	if err != nil {
		return err
	}
	defer p.close()
	tools, err := p.list(ctx)
	if err != nil {
		return err
	}
	for _, t := range tools {
		if t == nil || !toolName.MatchString(t.Name) {
			return errors.New("invalid upstream tool name")
		}
		schema, err := json.Marshal(t.InputSchema)
		if err != nil {
			return err
		}
		src.Tools = append(src.Tools, toolSpec{t.Name, "off", t.Description, schema})
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(config{"direct", []source{src}})
}

func (g *gateway) check(ctx context.Context) error {
	var failed bool
	for _, p := range g.pools {
		tools, err := p.list(ctx)
		if err != nil {
			fmt.Printf("%s  %s\n", p.src.Name, err)
			failed = true
			continue
		}
		fmt.Printf("%s  listed %d tools\n", p.src.Name, len(tools))
		for _, r := range g.ordered {
			if r.backend != p {
				continue
			}
			var want any
			json.Unmarshal(r.Schema, &want)
			status := "missing"
			for _, t := range tools {
				if t != nil && t.Name == r.Name {
					status = "schema changed"
					if reflect.DeepEqual(t.InputSchema, want) {
						status = "match"
					}
					break
				}
			}
			fmt.Printf("  %s  %s\n", r.id, status)
			if status != "match" {
				failed = true
			}
		}
	}
	if failed {
		return errors.New("review source configuration")
	}
	return nil
}

func (g *gateway) handler(token string) http.Handler {
	server := g.server()
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, Logger: quiet})
	limit := make(chan struct{}, 32)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Origin") != "" {
			http.Error(w, "browser requests disabled", 403)
			return
		}
		if len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "authentication required", 401)
			return
		}
		select {
		case limit <- struct{}{}:
			defer func() { <-limit }()
		default:
			http.Error(w, "busy", 429)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxRequest)
		h.ServeHTTP(w, r)
	})
}

func (g *gateway) serve(ctx context.Context, listen string) error {
	if listen == "" {
		return g.server().Run(ctx, &mcp.StdioTransport{MaxLineLength: maxRequest})
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil || (host != "127.0.0.1" && host != "::1") {
		return errors.New("listen on 127.0.0.1 or [::1] only")
	}
	token := os.Getenv("KEYES_TOKEN")
	if len(token) < 32 || strings.ContainsAny(token, " \r\n\t") {
		return errors.New("set KEYES_TOKEN to a random token of at least 32 characters")
	}
	for _, p := range g.pools {
		if p.token == token {
			return errors.New("use a distinct gateway token")
		}
	}
	srv := &http.Server{Addr: listen, Handler: g.handler(token), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() { <-ctx.Done(); srv.Close() }()
	slog.Info("listening", "address", listen)
	err = srv.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: keyes <serve|inspect|check|validate|demo|stats> [flags]")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	var path, listen string
	var s source
	switch args[0] {
	case "stats":
		if len(args) != 1 {
			return errors.New("usage: keyes stats < log.jsonl")
		}
		return stats(os.Stdin, os.Stdout)
	case "inspect":
		flags.StringVar(&s.Name, "name", "app", "local source name")
		flags.StringVar(&s.URL, "url", "", "public MCP endpoint")
		flags.StringVar(&s.TokenEnv, "token-env", "", "name of upstream bearer environment variable")
	case "serve", "check", "validate", "demo":
		if args[0] == "serve" || args[0] == "demo" {
			flags.StringVar(&listen, "listen", "", "loopback host:port (default stdio)")
		}
		if args[0] != "demo" {
			flags.StringVar(&path, "config", "keyes.json", "reviewed config file")
		}
	default:
		return errors.New("unknown command")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected argument")
	}
	if args[0] == "inspect" {
		return inspect(ctx, s)
	}
	var c config
	var err error
	if args[0] == "demo" {
		c = demoConfig()
	} else {
		c, err = readConfig(path)
	}
	if err != nil {
		return err
	}
	g, err := compile(c)
	if err != nil {
		return err
	}
	defer g.close()
	switch args[0] {
	case "validate":
		fmt.Printf("valid: %d enabled tools, %d sources\n", len(g.ordered), len(g.pools))
		return nil
	case "check":
		return g.check(ctx)
	default:
		return g.serve(ctx, listen)
	}
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

//go:embed examples/demo.json
var example []byte

func demoConfig() config {
	var c config
	if err := json.Unmarshal(example, &c); err != nil {
		panic(err)
	}
	return c
}
