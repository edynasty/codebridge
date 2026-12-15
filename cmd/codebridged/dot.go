package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/daemon"
)

func runDot(args []string) int {
	if len(args) == 0 {
		dotUsage()
		return 2
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "send":
		return runDotSend(rest)
	case "inbox":
		return runDotInbox(rest)
	case "wait":
		return runDotWait(rest)
	case "subs", "subscriptions":
		return runDotSubs(rest)
	case "-h", "--help", "help":
		dotUsage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "codebridged dot: unknown subcommand %q\n\n", sub)
		dotUsage()
		return 2
	}
}

func dotUsage() {
	fmt.Fprint(os.Stderr, `codebridged dot — send messages to ChatGPT Dot / subagents and receive callbacks

Usage:
  codebridged dot send [flags] [text...]  send a message via MCP Events (dot.message)
  codebridged dot inbox [flags]           list persisted Dot messages (default: inbound)
  codebridged dot wait [flags]            wait for an inbound dot_reply from Dot / subagents
  codebridged dot subs [flags]            list active MCP Events webhook subscriptions (redacted)

Run "codebridged dot <subcommand> -h" for flags.
`)
}

func runDotSend(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("dot send", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	socket := fs.String("socket", cfg.MCPSocket, "MCP ingress Unix socket")
	channel := fs.String("channel", "default", "logical channel name")
	taskID := fs.String("task", "", "optional task_id (auto-generated if omitted)")
	subagent := fs.String("subagent", "", "optional target_subagent label")
	sender := fs.String("sender", "cli", "sender label")
	textFlag := fs.String("text", "", "message text (pass '-' to read from stdin; or provide positional args)")
	metaRaw := fs.String("meta", "", "optional JSON object of metadata")
	idemKey := fs.String("key", "", "optional idempotency_key")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	text := *textFlag
	if text == "-" {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 256*1024))
		if err != nil {
			fmt.Fprintf(os.Stderr, "codebridged dot send: read stdin: %v\n", err)
			return 1
		}
		text = string(raw)
	} else if strings.TrimSpace(text) == "" && fs.NArg() > 0 {
		text = strings.Join(fs.Args(), " ")
	}
	if strings.TrimSpace(text) == "" {
		fmt.Fprintln(os.Stderr, "codebridged dot send: message text is required (use -text or positional args)")
		return 2
	}

	toolArgs := map[string]any{
		"text":    text,
		"channel": *channel,
		"sender":  *sender,
	}
	if strings.TrimSpace(*taskID) != "" {
		toolArgs["task_id"] = strings.TrimSpace(*taskID)
	}
	if strings.TrimSpace(*subagent) != "" {
		toolArgs["target_subagent"] = strings.TrimSpace(*subagent)
	}
	if strings.TrimSpace(*idemKey) != "" {
		toolArgs["idempotency_key"] = strings.TrimSpace(*idemKey)
	}
	if strings.TrimSpace(*metaRaw) != "" {
		meta, err := parseProbeArgs(*metaRaw)
		if err != nil {
			fmt.Fprintf(os.Stderr, "codebridged dot send: invalid -meta: %v\n", err)
			return 2
		}
		toolArgs["metadata"] = meta
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return callLocalDotTool(ctx, *socket, "dot_send", toolArgs)
}

func runDotInbox(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("dot inbox", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	socket := fs.String("socket", cfg.MCPSocket, "MCP ingress Unix socket")
	direction := fs.String("direction", "inbound", "message direction: inbound|outbound|all")
	channel := fs.String("channel", "", "filter by channel")
	taskID := fs.String("task", "", "filter by task_id")
	afterSeq := fs.Int64("after", 0, "return messages with seq > after (oldest first)")
	limit := fs.Int("limit", 20, "maximum number of messages (1-100)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	toolArgs := map[string]any{
		"limit": *limit,
	}
	if dir := strings.ToLower(strings.TrimSpace(*direction)); dir == "inbound" || dir == "outbound" {
		toolArgs["direction"] = dir
	}
	if strings.TrimSpace(*channel) != "" {
		toolArgs["channel"] = strings.TrimSpace(*channel)
	}
	if strings.TrimSpace(*taskID) != "" {
		toolArgs["task_id"] = strings.TrimSpace(*taskID)
	}
	if *afterSeq > 0 {
		toolArgs["after_seq"] = *afterSeq
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return callLocalDotTool(ctx, *socket, "dot_inbox", toolArgs)
}

func runDotWait(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("dot wait", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	socket := fs.String("socket", cfg.MCPSocket, "MCP ingress Unix socket")
	channel := fs.String("channel", "", "filter by channel")
	taskID := fs.String("task", "", "filter by task_id")
	afterSeq := fs.Int64("after", 0, "only match messages with seq > after")
	timeoutSec := fs.Float64("timeout", 25, "maximum wait duration in seconds (0.1-60)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	toolArgs := map[string]any{
		"timeout_sec": *timeoutSec,
	}
	if strings.TrimSpace(*channel) != "" {
		toolArgs["channel"] = strings.TrimSpace(*channel)
	}
	if strings.TrimSpace(*taskID) != "" {
		toolArgs["task_id"] = strings.TrimSpace(*taskID)
	}
	if *afterSeq > 0 {
		toolArgs["after_seq"] = *afterSeq
	}
	waitDur := time.Duration((*timeoutSec+10)*float64(time.Second))
	if waitDur < 15*time.Second {
		waitDur = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), waitDur)
	defer cancel()
	return callLocalDotTool(ctx, *socket, "dot_wait", toolArgs)
}

func runDotSubs(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("dot subs", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	socket := fs.String("socket", cfg.MCPSocket, "MCP ingress Unix socket")
	includeExpired := fs.Bool("all", false, "include expired subscriptions")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	toolArgs := map[string]any{
		"include_expired": *includeExpired,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return callLocalDotTool(ctx, *socket, "dot_subscriptions", toolArgs)
}

func callLocalDotTool(ctx context.Context, socket, tool string, args map[string]any) int {
	res, err := daemon.ProbeMCP(ctx, socket, "", tool, args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged dot: %v\n", err)
		return 1
	}
	if len(res.Structured) > 0 {
		var parsed any
		if err := json.Unmarshal(res.Structured, &parsed); err == nil {
			code := printJSON(parsed)
			if res.IsError {
				return 1
			}
			return code
		}
	}
	if res.Text != "" {
		fmt.Println(res.Text)
	}
	if res.IsError {
		return 1
	}
	return 0
}
