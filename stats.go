package main

import (
	"bufio"
	"encoding/json"
	"io"
)

// stats reads the gateway's JSON lines locally. Keep the output vocabulary
// finite even if the input also contains unrelated processes' logs.
func stats(in io.Reader, out io.Writer) error {
	totals := map[string]int{}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		var event struct{ Msg, Outcome string }
		if json.Unmarshal(scanner.Bytes(), &event) != nil || event.Msg != "call" {
			continue
		}
		switch event.Outcome {
		case "ok", "invalid", "denied", "busy", "input_required", "tool_error", "transport_error", "authentication", "forbidden", "payload_limit", "provider_rate_limit", "interrupted":
			totals[event.Outcome]++
		default:
			totals["other"]++
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(totals)
}
