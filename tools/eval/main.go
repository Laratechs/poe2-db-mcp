// Command eval runs the end-to-end evals in evals/prompts.json through
// Claude Code (claude -p) with only this MCP server available, and checks
// that each answer used a poe2db tool, contains the expected facts, and
// cites poe2db.tw. Run it with `make eval` after `make build`.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

type evalCase struct {
	ID     string     `json:"id"`
	Prompt string     `json:"prompt"`
	Expect [][]string `json:"expect"` // every group must match; any string in a group matches it
	Cite   *bool      `json:"cite"`   // default true: the answer must name poe2db.tw
	Tools  []string   `json:"tools"`  // if set, one of these poe2db tools must have been called
}

type outcome struct {
	tools  []string
	answer string
	err    error
}

func main() {
	file := flag.String("file", "evals/prompts.json", "eval cases")
	only := flag.String("run", "", "run only cases whose id contains this")
	model := flag.String("model", "", "model to pass to claude (default: claude's default)")
	mcpConfig := flag.String("mcp-config", ".mcp.json", "MCP config naming the poe2db server")
	timeout := flag.Duration("timeout", 4*time.Minute, "per-case timeout")
	flag.Parse()

	raw, err := os.ReadFile(*file)
	if err != nil {
		fail(err)
	}
	var cases []evalCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		fail(fmt.Errorf("%s: %w", *file, err))
	}

	passed, total := 0, 0
	for _, c := range cases {
		if *only != "" && !strings.Contains(c.ID, *only) {
			continue
		}
		total++
		start := time.Now()
		o := runClaude(c.Prompt, *mcpConfig, *model, *timeout)
		problems := check(c, o)
		status := "PASS"
		if len(problems) > 0 {
			status = "FAIL"
		} else {
			passed++
		}
		fmt.Printf("%s  %-28s %5.1fs  tools=%s\n", status, c.ID, time.Since(start).Seconds(), strings.Join(o.tools, ","))
		for _, p := range problems {
			fmt.Printf("      - %s\n", p)
		}
		if len(problems) > 0 {
			fmt.Printf("      answer: %s\n", oneLine(o.answer, 400))
		}
	}
	fmt.Printf("\n%d/%d passed\n", passed, total)
	if passed != total {
		os.Exit(1)
	}
}

func check(c evalCase, o outcome) []string {
	var problems []string
	if o.err != nil {
		return []string{o.err.Error()}
	}
	used := false
	for _, t := range o.tools {
		if strings.HasPrefix(t, "mcp__poe2db__") {
			used = true
		}
	}
	if !used {
		problems = append(problems, "no poe2db tool was called")
	} else if len(c.Tools) > 0 && !slices.ContainsFunc(o.tools, func(t string) bool {
		return slices.Contains(c.Tools, strings.TrimPrefix(t, "mcp__poe2db__"))
	}) {
		problems = append(problems, fmt.Sprintf("none of %v was called", c.Tools))
	}
	answer := strings.ToLower(o.answer)
	for _, group := range c.Expect {
		ok := false
		for _, want := range group {
			if strings.Contains(answer, strings.ToLower(want)) {
				ok = true
				break
			}
		}
		if !ok {
			problems = append(problems, fmt.Sprintf("answer lacks any of %q", group))
		}
	}
	if (c.Cite == nil || *c.Cite) && !strings.Contains(answer, "poe2db") {
		problems = append(problems, "answer does not cite poe2db.tw")
	}
	return problems
}

func runClaude(prompt, mcpConfig, model string, timeout time.Duration) outcome {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	args := []string{
		"-p", prompt,
		"--mcp-config", mcpConfig, "--strict-mcp-config",
		"--allowedTools", "mcp__poe2db__search,mcp__poe2db__get_entity,mcp__poe2db__get_section,mcp__poe2db__list_categories,mcp__poe2db__list_category," +
			"mcp__poe2db__tree_overview,mcp__poe2db__tree_node,mcp__poe2db__tree_path,mcp__poe2db__tree_nearby,mcp__poe2db__tree_build",
		"--disallowedTools", "WebFetch,WebSearch,Bash,Read,Grep,Glob,Agent",
		"--output-format", "stream-json", "--verbose",
		"--no-session-persistence",
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	cmd := exec.CommandContext(ctx, "claude", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	o := parseStream(out)
	if err != nil && o.answer == "" {
		o.err = fmt.Errorf("claude: %w: %s", err, oneLine(stderr.String(), 300))
	}
	return o
}

// parseStream reads claude's stream-json output: tool_use blocks in
// assistant messages, and the final result.
func parseStream(out []byte) outcome {
	var o outcome
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var ev struct {
			Type    string `json:"type"`
			Result  string `json:"result"`
			IsError bool   `json:"is_error"`
			Message struct {
				Content []struct {
					Type string `json:"type"`
					Name string `json:"name"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "assistant":
			for _, c := range ev.Message.Content {
				if c.Type == "tool_use" {
					o.tools = append(o.tools, c.Name)
				}
			}
		case "result":
			o.answer = ev.Result
			if ev.IsError {
				o.err = fmt.Errorf("claude reported an error: %s", oneLine(ev.Result, 300))
			}
		}
	}
	return o
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "eval:", err)
	os.Exit(1)
}
