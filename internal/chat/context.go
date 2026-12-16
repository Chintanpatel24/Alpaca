package chat

import (
	"context"
	"fmt"
	"strings"
)

const (
	defaultContextSize = 8192
	minReserveTokens   = 256
	maxReserveTokens   = 1024
	messageOverhead    = 8
)

// ContextStats summarizes current context window usage for display.
type ContextStats struct {
	UsedTokens    int
	MaxTokens     int
	ReserveTokens int
	Turns         int
	HasSummary    bool
}

// ContextWindow manages conversation history within a fixed token budget so
// long sessions stay within --ctx without losing earlier context.
type ContextWindow struct {
	MaxTokens     int
	ReserveTokens int
	Summary       string
	History       []Message
}

// NewContextWindow creates a ContextWindow sized for maxTokens.
func NewContextWindow(maxTokens int) *ContextWindow {
	if maxTokens <= 0 {
		maxTokens = defaultContextSize
	}
	reserve := maxTokens / 4
	if reserve < minReserveTokens {
		reserve = minReserveTokens
	}
	if reserve > maxReserveTokens {
		reserve = maxReserveTokens
	}
	if reserve >= maxTokens {
		reserve = maxTokens / 2
	}
	return &ContextWindow{
		MaxTokens:     maxTokens,
		ReserveTokens: reserve,
	}
}

// Clear resets both the verbatim history and the rolling session summary.
func (cw *ContextWindow) Clear() {
	cw.History = nil
	cw.Summary = ""
}

// AddTurn appends a user/assistant exchange to the session history.
func (cw *ContextWindow) AddTurn(userMsg, assistantMsg string) {
	cw.History = append(cw.History,
		Message{Role: "user", Content: userMsg},
		Message{Role: "assistant", Content: assistantMsg},
	)
}

// EstimateTokens returns a conservative token estimate for a text string.
func EstimateTokens(text string) int {
	if text == "" {
		return 0
	}
	// ~3 chars per token is conservative for English and code, avoiding ctx overflows.
	return (len(text) + 2) / 3
}

func estimateMessageTokens(m Message) int {
	return EstimateTokens(m.Content) + messageOverhead
}

func (cw *ContextWindow) promptBudget() int {
	budget := cw.MaxTokens - cw.ReserveTokens
	if budget < 128 {
		budget = cw.MaxTokens / 2
	}
	return budget
}

func (cw *ContextWindow) combinedSystemPrompt(systemPrompt string) string {
	sys := strings.TrimSpace(systemPrompt)
	sum := strings.TrimSpace(cw.Summary)
	switch {
	case sys != "" && sum != "":
		return sys + "\n\n[Earlier conversation summary]\n" + sum
	case sys != "":
		return sys
	case sum != "":
		return "[Earlier conversation summary]\n" + sum
	default:
		return ""
	}
}

// BuildMessages constructs the message slice for the next request, keeping the
// system prompt, any rolling summary, and as many recent turns as fit in the
// context budget. Returns the messages to send and any older messages that were
// evicted from the active window.
func (cw *ContextWindow) BuildMessages(systemPrompt, userMsg string) (msgs []Message, evicted []Message) {
	budget := cw.promptBudget()

	userMessage := Message{Role: "user", Content: userMsg}
	used := estimateMessageTokens(userMessage)

	combinedSys := cw.combinedSystemPrompt(systemPrompt)
	var sysMsg *Message
	if combinedSys != "" {
		m := Message{Role: "system", Content: combinedSys}
		sysCost := estimateMessageTokens(m)
		if used+sysCost <= budget {
			sysMsg = &m
			used += sysCost
		} else if strings.TrimSpace(systemPrompt) != "" {
			// Fall back to user-configured system prompt without summary if tight.
			m = Message{Role: "system", Content: strings.TrimSpace(systemPrompt)}
			if used+estimateMessageTokens(m) <= budget {
				sysMsg = &m
				used += estimateMessageTokens(m)
			}
		}
	}

	// Walk history from newest to oldest, keeping whole turns together when possible.
	keepFrom := len(cw.History)
	for i := len(cw.History) - 1; i >= 0; i-- {
		cost := estimateMessageTokens(cw.History[i])
		if used+cost > budget {
			break
		}
		used += cost
		keepFrom = i
	}

	// Align eviction boundary to a user message so turns stay paired.
	for keepFrom < len(cw.History) && cw.History[keepFrom].Role != "user" {
		keepFrom++
	}

	if keepFrom > 0 {
		evicted = append([]Message(nil), cw.History[:keepFrom]...)
	}

	msgs = make([]Message, 0, 2+len(cw.History)-keepFrom)
	if sysMsg != nil {
		msgs = append(msgs, *sysMsg)
	}
	msgs = append(msgs, cw.History[keepFrom:]...)
	msgs = append(msgs, userMessage)
	return msgs, evicted
}

// TrimAndSummarize evicts older messages that no longer fit in the budget and
// folds them into Summary using the model (falling back to a concise local
// digest if the model call fails).
func (cw *ContextWindow) TrimAndSummarize(ctx context.Context, client *Client, systemPrompt, userMsg string) []Message {
	msgs, evicted := cw.BuildMessages(systemPrompt, userMsg)
	if len(evicted) == 0 {
		return msgs
	}

	// Drop evicted turns from live history immediately so they aren't re-processed.
	cw.History = append([]Message(nil), cw.History[len(evicted):]...)

	if client != nil {
		if summary := summarizeEvicted(ctx, client, cw.Summary, evicted); summary != "" {
			cw.Summary = summary
			// Rebuild messages with the updated summary.
			msgs, _ = cw.BuildMessages(systemPrompt, userMsg)
			return msgs
		}
	}

	// Fallback: keep a compact local note if summarization failed.
	cw.Summary = fallbackSummary(cw.Summary, evicted)
	msgs, _ = cw.BuildMessages(systemPrompt, userMsg)
	return msgs
}

// Stats returns a snapshot of current context window usage.
func (cw *ContextWindow) Stats(systemPrompt string) ContextStats {
	used := 0
	if sys := cw.combinedSystemPrompt(systemPrompt); sys != "" {
		used += estimateMessageTokens(Message{Role: "system", Content: sys})
	}
	for _, m := range cw.History {
		used += estimateMessageTokens(m)
	}
	return ContextStats{
		UsedTokens:    used,
		MaxTokens:     cw.MaxTokens,
		ReserveTokens: cw.ReserveTokens,
		Turns:         len(cw.History) / 2,
		HasSummary:    strings.TrimSpace(cw.Summary) != "",
	}
}

func summarizeEvicted(ctx context.Context, client *Client, prevSummary string, evicted []Message) string {
	var transcript strings.Builder
	if strings.TrimSpace(prevSummary) != "" {
		transcript.WriteString("Previous summary:\n")
		transcript.WriteString(prevSummary)
		transcript.WriteString("\n\n")
	}
	transcript.WriteString("Newer messages to fold into the summary:\n")
	for _, m := range evicted {
		content := strings.TrimSpace(m.Content)
		if len(content) > 600 {
			content = content[:600] + "..."
		}
		fmt.Fprintf(&transcript, "%s: %s\n", m.Role, content)
	}

	prompt := []Message{
		{
			Role:    "system",
			Content: "Summarize the conversation concisely in 4-6 bullet points. Preserve key facts, user goals, names, code/file details, and decisions. Output only the summary.",
		},
		{
			Role:    "user",
			Content: transcript.String(),
		},
	}

	reply, err := client.Complete(ctx, prompt, 0.2, 256)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(reply)
}

func fallbackSummary(prevSummary string, evicted []Message) string {
	var b strings.Builder
	if strings.TrimSpace(prevSummary) != "" {
		b.WriteString(strings.TrimSpace(prevSummary))
		b.WriteString("\n")
	}
	for _, m := range evicted {
		if m.Role != "user" {
			continue
		}
		line := strings.Join(strings.Fields(m.Content), " ")
		if len(line) > 120 {
			line = line[:120] + "..."
		}
		if line != "" {
			fmt.Fprintf(&b, "- User asked: %s\n", line)
		}
	}
	res := strings.TrimSpace(b.String())
	if len(res) > 1200 {
		res = res[len(res)-1200:]
	}
	return res
}
