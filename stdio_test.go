package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Run the real CLI over OS pipes, using the test binary as its own subprocess.
func TestStdioProcess(t *testing.T) {
	if os.Getenv("LATCHWAY_TEST_CHILD") == "1" {
		if err := run(t.Context(), os.Args[len(os.Args)-3:]); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func stdio(t *testing.T, config string) *mcp.ClientSession {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestStdioProcess$", "--", "serve", "-config", config)
	cmd.Env = append(os.Environ(), "LATCHWAY_TEST_CHILD=1")
	return connect(t, &mcp.CommandTransport{Command: cmd})
}

func TestStdio(t *testing.T) {
	c := stdio(t, "examples/demo.json")
	found := call(t, c, "find", map[string]string{"query": "count"})
	if found.IsError || !strings.Contains(resultText(t, found), "bench__count_words") {
		t.Fatal(found)
	}
	r := call(t, c, "read", map[string]any{"tool": "bench__count_words", "arguments": map[string]string{"text": "try this now"}})
	if r.IsError || resultText(t, r) != "3 words" {
		t.Fatal(r)
	}
}

func TestLiveLearn(t *testing.T) {
	if os.Getenv("LATCHWAY_LIVE") != "1" {
		t.Skip("opt in to Microsoft Learn with LATCHWAY_LIVE=1")
	}
	c := stdio(t, "examples/learn.json")
	for _, q := range []string{"Azure Functions", "Azure Storage"} {
		r := call(t, c, "learn__microsoft_docs_search", map[string]string{"query": q})
		if r.IsError || !strings.Contains(strings.ToLower(resultText(t, r)), "azure") {
			t.Fatal(resultText(t, r))
		}
	}
}
