package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"golang.org/x/time/rate"
)

const (
	maxConfig   = 8 << 20
	maxRequest  = 256 << 10
	maxResponse = 2 << 20
	maxSchema   = 32 << 10
)

type config struct {
	Mode    string   `json:"mode"`
	Sources []source `json:"sources"`
}

type source struct {
	Name     string     `json:"name"`
	URL      string     `json:"url"`
	TokenEnv string     `json:"tokenEnv,omitempty"`
	Tools    []toolSpec `json:"tools"`
}

type toolSpec struct {
	Name        string          `json:"name"`
	Access      string          `json:"access"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"inputSchema"`
}

type route struct {
	toolSpec
	id, foldedID, keywords string
	validator              *jsonschema.Resolved
	backend                *pool
}

type gateway struct {
	mode    string
	byID    map[string]*route
	ordered []*route
	pools   []*pool
	budget  *rate.Limiter
	active  chan struct{}
}

var sourceName = regexp.MustCompile("^[a-z][a-z0-9-]{0,30}$")
var toolName = regexp.MustCompile("^[a-zA-Z0-9_.-]{1,96}$")
var envName = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]*$")

func readConfig(path string) (config, error) {
	var c config
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxConfig+1))
	if err != nil || len(b) > maxConfig {
		return c, errors.New("cannot read config within 8 MiB")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, err
	}
	if d.Decode(new(any)) != io.EOF {
		return c, errors.New("unexpected trailing data")
	}
	return c, nil
}

func compile(c config) (*gateway, error) {
	if c.Mode != "direct" && c.Mode != "compact" {
		return nil, errors.New("mode must be direct or compact")
	}
	if len(c.Sources) == 0 || len(c.Sources) > 64 {
		return nil, errors.New("configure 1 to 64 sources")
	}
	g := &gateway{mode: c.Mode, byID: map[string]*route{}, budget: rate.NewLimiter(20, 40), active: make(chan struct{}, 16)}
	seen := map[string]bool{}
	for _, s := range c.Sources {
		if !sourceName.MatchString(s.Name) || seen[s.Name] {
			return nil, errors.New("invalid or duplicate source name")
		}
		seen[s.Name] = true
		p, err := newPool(s)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.Name, err)
		}
		g.pools = append(g.pools, p)
		names := map[string]bool{}
		for _, t := range s.Tools {
			if !toolName.MatchString(t.Name) || names[t.Name] {
				return nil, fmt.Errorf("%s: invalid or duplicate tool name", s.Name)
			}
			names[t.Name] = true
			if t.Access == "off" {
				continue
			}
			id := s.Name + "__" + t.Name
			if t.Access != "read" && t.Access != "write" {
				return nil, fmt.Errorf("%s: choose off, read or write", id)
			}
			if len(t.Description) > 1024 || strings.TrimSpace(t.Description) == "" || len(t.Schema) > maxSchema {
				return nil, fmt.Errorf("%s: supply a description (1–1024 bytes) and schema up to 32 KiB", id)
			}
			// The caller cannot attach headers through a tool parameter.
			var shape map[string]any
			if json.Unmarshal(t.Schema, &shape) != nil || shape["type"] != "object" || hasHeaderMapping(shape) {
				return nil, fmt.Errorf("%s: expected an object schema without x-mcp-header", id)
			}
			var schema jsonschema.Schema
			if json.Unmarshal(t.Schema, &schema) != nil || schema.Type != "object" {
				return nil, fmt.Errorf("%s: expected object input schema", id)
			}
			v, err := schema.Resolve(nil)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", id, err)
			}
			r := &route{toolSpec: t, id: id, foldedID: strings.ToLower(id), keywords: strings.ToLower(id + " " + t.Description), validator: v, backend: p}
			g.byID[id] = r
			g.ordered = append(g.ordered, r)
		}
	}
	if len(g.ordered) == 0 {
		return nil, errors.New("no tools enabled; review access first")
	}
	slices.SortFunc(g.ordered, func(a, b *route) int { return strings.Compare(a.id, b.id) })
	return g, nil
}

func (g *gateway) close() {
	for _, p := range g.pools {
		p.close()
	}
}

func hasHeaderMapping(value any) bool {
	switch x := value.(type) {
	case map[string]any:
		for key, child := range x {
			if strings.EqualFold(key, "x-mcp-header") || hasHeaderMapping(child) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(x, hasHeaderMapping)
	}
	return false
}
