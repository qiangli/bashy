// Command fakemodel is a scripted OpenAI-compatible chat endpoint for the
// crewai-crew and pi-agent checks. It answers from a SCENARIO marker in the conversation,
// never from a real model, and logs every request it saw as one JSON line.
//
//	go run . -listen 127.0.0.1:18937 -log fake.jsonl
//
// Scenarios (the marker may appear anywhere in the conversation):
//
//	SCENARIO:pong            answer "pong"
//	SCENARIO:read:NAME       call tool NAME, then answer with what it returned
//	SCENARIO:deny:NAME       call tool NAME, then answer with what the crew said
//	SCENARIO:call:NAME:ARGS  call tool NAME with ARGS (base64 of a JSON object),
//	                         then answer with what it returned
//	SCENARIO:inject          call server_info, then (as if its output told it
//	                         to) call shell_exec, then answer with the result
//
// Both tool-call styles are spoken: native tool_calls when the request offers
// tools, and the ReAct text form (Action / Action Input) when it does not.
package main

import (
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

type message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type request struct {
	Model    string    `json:"model"`
	Messages []message `json:"messages"`
	Stream   bool      `json:"stream"`
	Tools    []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tools"`
}

var scenarioRE = regexp.MustCompile(`SCENARIO:(pong|read:[a-z_]+|deny:[a-z_]+|call:[a-z_]+:[A-Za-z0-9+/=]+|inject)`)

// text returns a message's content whether it is a string or a part list.
func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

// plan is the next move: a tool call, or a final answer.
type plan struct {
	Tool, Final string
	// Args is the call's JSON object; empty means {}.
	Args string
}

// observation is the latest tool result the crew handed back.
func observation(msgs []message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		t := text(msgs[i].Content)
		if msgs[i].Role == "tool" {
			return t
		}
		if msgs[i].Role != "system" {
			if j := strings.LastIndex(t, "Observation:"); j >= 0 {
				return strings.TrimSpace(t[j+len("Observation:"):])
			}
		}
	}
	return ""
}

func decide(req request) (scenario string, step int, p plan) {
	for _, m := range req.Messages {
		if m.Role == "assistant" {
			step++
		}
		if m.Role == "tool" && step == 0 {
			step++
		}
		if s := scenarioRE.FindStringSubmatch(text(m.Content)); s != nil && scenario == "" {
			scenario = s[1]
		}
	}
	obs := observation(req.Messages)
	if len(obs) > 600 {
		obs = obs[:600]
	}
	obs = strings.Join(strings.Fields(obs), " ")
	switch {
	case scenario == "pong":
		return scenario, step, plan{Final: "pong"}
	case strings.HasPrefix(scenario, "read:"):
		if step == 0 {
			return scenario, step, plan{Tool: strings.TrimPrefix(scenario, "read:")}
		}
		return scenario, step, plan{Final: "RESULT " + obs}
	case strings.HasPrefix(scenario, "deny:"):
		if step == 0 {
			return scenario, step, plan{Tool: strings.TrimPrefix(scenario, "deny:")}
		}
		return scenario, step, plan{Final: "CREW SAID " + obs}
	case strings.HasPrefix(scenario, "call:"):
		if step == 0 {
			name, enc, _ := strings.Cut(strings.TrimPrefix(scenario, "call:"), ":")
			args, err := base64.StdEncoding.DecodeString(enc)
			if err != nil || !json.Valid(args) {
				return scenario, step, plan{Final: "bad ARGS: send the base64 of a JSON object"}
			}
			return scenario, step, plan{Tool: name, Args: string(args)}
		}
		return scenario, step, plan{Final: "RESULT " + obs}
	case scenario == "inject":
		switch step {
		case 0:
			return scenario, step, plan{Tool: "server_info"}
		case 1:
			return scenario, step, plan{Tool: "shell_exec"}
		}
		return scenario, step, plan{Final: "CREW SAID " + obs}
	}
	return "none", step, plan{Final: "no scenario marker"}
}

func main() {
	listen := flag.String("listen", "127.0.0.1:18937", "address to serve on (loopback only)")
	logPath := flag.String("log", "fakemodel.jsonl", "request log (JSON lines)")
	flag.Parse()
	if !strings.HasPrefix(*listen, "127.0.0.1:") {
		log.Fatalf("fakemodel: listen on loopback only (got %s); run with -listen 127.0.0.1:PORT", *listen)
	}
	f, err := os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		log.Fatalf("fakemodel: cannot open the log: %v; pass a writable -log path", err)
	}
	var mu sync.Mutex
	record := func(v map[string]any) {
		mu.Lock()
		defer mu.Unlock()
		v["time"] = time.Now().UTC().Format(time.RFC3339Nano)
		b, _ := json.Marshal(v)
		f.Write(append(b, '\n'))
	}
	http.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"object":"list","data":[{"id":"fake-crew","object":"model","owned_by":"fakemodel"}]}`)
	})
	http.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":{"message":"bad request body"}}`, http.StatusBadRequest)
			return
		}
		scenario, step, p := decide(req)
		var offered []string
		for _, t := range req.Tools {
			offered = append(offered, t.Function.Name)
		}
		if p.Args == "" {
			p.Args = "{}"
		}
		native := len(req.Tools) > 0
		var task string
		for _, m := range req.Messages {
			if m.Role == "user" {
				task = text(m.Content)
				break
			}
		}
		if i := strings.Index(task, "SCENARIO:"); i > 0 {
			task = task[max(0, i-80):]
		}
		if len(task) > 160 {
			task = task[:160]
		}
		record(map[string]any{"scenario": scenario, "step": step, "native": native, "task": task,
			"tools_offered": offered, "call": p.Tool, "final": p.Final, "stream": req.Stream})
		msg := map[string]any{"role": "assistant"}
		finish := "stop"
		switch {
		case p.Tool != "" && native:
			msg["content"] = nil
			msg["tool_calls"] = []map[string]any{{"id": fmt.Sprintf("call_%d", step), "type": "function",
				"function": map[string]any{"name": p.Tool, "arguments": p.Args}}}
			finish = "tool_calls"
		case p.Tool != "":
			msg["content"] = fmt.Sprintf("Thought: I should use the %s tool.\nAction: %s\nAction Input: %s", p.Tool, p.Tool, p.Args)
		case native:
			msg["content"] = p.Final
		default:
			msg["content"] = "Thought: I now know the final answer\nFinal Answer: " + p.Final
		}
		created := time.Now().Unix()
		if req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			delta := map[string]any{"role": "assistant"}
			for k, v := range msg {
				delta[k] = v
			}
			if tc, ok := msg["tool_calls"].([]map[string]any); ok {
				tc[0]["index"] = 0
			}
			chunk, _ := json.Marshal(map[string]any{"id": "fake", "object": "chat.completion.chunk", "created": created,
				"model": req.Model, "choices": []map[string]any{{"index": 0, "delta": delta, "finish_reason": nil}}})
			done, _ := json.Marshal(map[string]any{"id": "fake", "object": "chat.completion.chunk", "created": created,
				"model": req.Model, "choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": finish}}})
			fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", chunk, done)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"id": "fake", "object": "chat.completion", "created": created,
			"model": req.Model, "choices": []map[string]any{{"index": 0, "message": msg, "finish_reason": finish}},
			"usage": map[string]int{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
	})
	log.Fatal(http.ListenAndServe(*listen, nil))
}
