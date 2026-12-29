package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestSearchContract(t *testing.T) {
	raw, err := os.ReadFile("testdata/search.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Source string
		Tools  []struct {
			Name, Description string
			Disabled          bool
		}
		Cases []struct {
			Query, First string
			Truncated    bool
		}
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	c := demoConfig()
	s := &c.Sources[0]
	s.Name = fixture.Source
	s.Tools = nil
	for _, tool := range fixture.Tools {
		access := "read"
		if tool.Disabled {
			access = "off"
		}
		s.Tools = append(s.Tools, toolSpec{tool.Name, access, tool.Description, json.RawMessage(`{"type":"object"}`)})
	}
	g := build(t, c)
	for _, tc := range fixture.Cases {
		res := g.search(tc.Query)
		first := ""
		if len(res.Matches) > 0 {
			first = strings.TrimPrefix(res.Matches[0].ID, s.Name+"__")
		}
		if first != tc.First || res.Truncated != tc.Truncated || len(res.Matches) > 5 {
			t.Errorf("%q got %+v", tc.Query, res)
		}
	}
}

func TestStats(t *testing.T) {
	in := strings.NewReader(`{"msg":"call","outcome":"ok","tool":"secret"}
{"msg":"call","outcome":"ok"}
{"msg":"call","outcome":"input_required"}
{"msg":"call","outcome":"sensitive"}
{"msg":"listen","outcome":"ok"}
unrelated`)
	var out bytes.Buffer
	if err := stats(in, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != `{"input_required":1,"ok":2,"other":1}`+"\n" {
		t.Fatal(out.String())
	}
}
