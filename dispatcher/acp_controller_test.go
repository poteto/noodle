package dispatcher

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/parse"
)

// acpTestAgent plays the agent side of the ACP stdio pipes.
type acpTestAgent struct {
	t   *testing.T
	in  *bufio.Reader
	out io.Writer
}

func newACPTestAgent(t *testing.T, cfg acpControllerConfig) (*acpController, *acpTestAgent, io.Closer) {
	t.Helper()
	c2aR, c2aW := io.Pipe()
	a2cR, a2cW := io.Pipe()
	controller := newACPController(c2aW, a2cR, cfg)
	controller.Start()
	return controller, &acpTestAgent{t: t, in: bufio.NewReader(c2aR), out: a2cW}, a2cR
}

func (a *acpTestAgent) read(t *testing.T) acpMessage {
	t.Helper()
	line, err := a.in.ReadString('\n')
	if err != nil {
		t.Fatalf("read acp message: %v", err)
	}
	var msg acpMessage
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		t.Fatalf("unmarshal acp message %q: %v", line, err)
	}
	return msg
}

func (a *acpTestAgent) writeRaw(t *testing.T, payload string) {
	t.Helper()
	if _, err := io.WriteString(a.out, payload+"\n"); err != nil {
		t.Fatalf("write acp message: %v", err)
	}
}

func (a *acpTestAgent) respond(t *testing.T, id json.RawMessage, result string) {
	t.Helper()
	a.writeRaw(t, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, id, result))
}

func (a *acpTestAgent) respondError(t *testing.T, id json.RawMessage, code int, message string) {
	t.Helper()
	a.writeRaw(t, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":%d,"message":%q}}`, id, code, message))
}

func (a *acpTestAgent) notify(t *testing.T, method, params string) {
	t.Helper()
	a.writeRaw(t, fmt.Sprintf(`{"jsonrpc":"2.0","method":%q,"params":%s}`, method, params))
}

func (a *acpTestAgent) request(t *testing.T, id int, method, params string) {
	t.Helper()
	a.writeRaw(t, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, id, method, params))
}

func (a *acpTestAgent) serveHandshake(t *testing.T, sessionID string) {
	t.Helper()
	msg := a.read(t)
	if msg.Method != "initialize" {
		t.Fatalf("method = %q, want initialize", msg.Method)
	}
	a.respond(t, msg.ID, `{"protocolVersion":1,"agentCapabilities":{},"authMethods":[{"id":"gemini-api-key","name":"Gemini API key"}]}`)

	msg = a.read(t)
	if msg.Method != "session/new" {
		t.Fatalf("method = %q, want session/new", msg.Method)
	}
	a.respond(t, msg.ID, fmt.Sprintf(`{"sessionId":%q}`, sessionID))
}

// sendPromptAndReadRequest sends a prompt from a goroutine and reads the
// resulting session/prompt request. io.Pipe is unbuffered, so the write in
// SendMessage needs the agent reading concurrently.
func sendPromptAndReadRequest(t *testing.T, controller *acpController, agent *acpTestAgent, text string) acpMessage {
	t.Helper()
	errCh := make(chan error, 1)
	go func() { errCh <- controller.SendMessage(context.Background(), text) }()
	msg := agent.read(t)
	if err := <-errCh; err != nil {
		t.Fatalf("send message: %v", err)
	}
	if msg.Method != "session/prompt" {
		t.Fatalf("method = %q, want session/prompt", msg.Method)
	}
	return msg
}

func collectACPEvents(t *testing.T, ch <-chan parse.CanonicalEvent, done func([]parse.CanonicalEvent) bool) []parse.CanonicalEvent {
	t.Helper()
	events := make([]parse.CanonicalEvent, 0)
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-ch:
			events = append(events, ev)
			if done(events) {
				return events
			}
		case <-deadline:
			t.Fatalf("timed out waiting for events, got: %#v", events)
		}
	}
}

func TestACPControllerHandshakePromptAndPermissions(t *testing.T) {
	done := make(chan struct{}, 1)
	cfg := acpControllerConfig{
		Cwd:            "/worktree",
		Model:          "test-model",
		ReasoningLevel: "High",
		OnDone: func() {
			select {
			case done <- struct{}{}:
			default:
			}
		},
	}
	controller, agent, stdout := newACPTestAgent(t, cfg)
	defer controller.Close()
	defer stdout.Close()

	handshakeErr := make(chan error, 1)
	go func() { handshakeErr <- controller.Handshake(context.Background()) }()

	msg := agent.read(t)
	if msg.Method != "initialize" {
		t.Fatalf("method = %q, want initialize", msg.Method)
	}
	agent.respond(t, msg.ID, `{"protocolVersion":1,"agentCapabilities":{},"authMethods":[{"id":"gemini-api-key","name":"Gemini API key"}]}`)

	msg = agent.read(t)
	if msg.Method != "session/new" {
		t.Fatalf("method = %q, want session/new", msg.Method)
	}
	var newParams acpNewSessionParams
	if err := json.Unmarshal(msg.Params, &newParams); err != nil {
		t.Fatalf("unmarshal session/new params: %v", err)
	}
	if newParams.Cwd != "/worktree" {
		t.Fatalf("session/new cwd = %q, want /worktree", newParams.Cwd)
	}
	agent.respond(t, msg.ID, `{"sessionId":"sess-1"}`)

	msg = agent.read(t)
	if msg.Method != "session/set_model" {
		t.Fatalf("method = %q, want session/set_model", msg.Method)
	}
	var setModel acpSetModelParams
	if err := json.Unmarshal(msg.Params, &setModel); err != nil {
		t.Fatalf("unmarshal set_model params: %v", err)
	}
	if setModel.ModelID != "test-model" || setModel.SessionID != "sess-1" {
		t.Fatalf("set_model params = %#v, want sess-1/test-model", setModel)
	}
	agent.respond(t, msg.ID, `{}`)

	msg = agent.read(t)
	if msg.Method != "session/set_config_option" {
		t.Fatalf("method = %q, want session/set_config_option", msg.Method)
	}
	var setOption acpSetConfigOptionParams
	if err := json.Unmarshal(msg.Params, &setOption); err != nil {
		t.Fatalf("unmarshal set_config_option params: %v", err)
	}
	if setOption.ConfigID != "thought_level" || setOption.Value != "High" {
		t.Fatalf("set_config_option params = %#v, want thought_level/High", setOption)
	}
	agent.respond(t, msg.ID, `{"configOptions":[]}`)

	if err := <-handshakeErr; err != nil {
		t.Fatalf("handshake: %v", err)
	}
	if !controller.Steerable() {
		t.Fatal("controller not steerable after handshake")
	}

	msg = sendPromptAndReadRequest(t, controller, agent, "do the task")
	promptID := msg.ID
	var promptParams acpPromptParams
	if err := json.Unmarshal(msg.Params, &promptParams); err != nil {
		t.Fatalf("unmarshal prompt params: %v", err)
	}
	if len(promptParams.Prompt) != 1 || promptParams.Prompt[0].Text != "do the task" {
		t.Fatalf("prompt params = %#v, want single text block 'do the task'", promptParams)
	}

	agent.notify(t, "session/update", `{"sessionId":"sess-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Hello "}}}`)
	agent.notify(t, "session/update", `{"sessionId":"sess-1","update":{"sessionUpdate":"tool_call","toolCallId":"t1","title":"edit file","kind":"edit","status":"pending","locations":[{"path":"main.go"}]}}`)
	agent.request(t, 77, "session/request_permission", `{"sessionId":"sess-1","toolCall":{"toolCallId":"t1","title":"edit file"},"options":[{"optionId":"allow-1","kind":"allow_once","name":"Allow once"},{"optionId":"reject-1","kind":"reject_once","name":"Reject"}]}`)

	resp := agent.read(t)
	if string(resp.ID) != "77" {
		t.Fatalf("permission response id = %s, want 77", resp.ID)
	}
	var outcome struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	if err := json.Unmarshal(resp.Result, &outcome); err != nil {
		t.Fatalf("unmarshal permission result: %v", err)
	}
	if outcome.Outcome.Outcome != "selected" || outcome.Outcome.OptionID != "allow-1" {
		t.Fatalf("permission outcome = %#v, want selected/allow-1", outcome.Outcome)
	}

	agent.notify(t, "session/update", `{"sessionId":"sess-1","update":{"sessionUpdate":"usage_update","used":1234,"size":1000000,"cost":{"amount":0.25,"currency":"USD"}}}`)
	agent.notify(t, "session/update", `{"sessionId":"sess-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"world"}}}`)
	agent.respond(t, promptID, `{"stopReason":"end_turn"}`)

	events := collectACPEvents(t, controller.Events(), func(evs []parse.CanonicalEvent) bool {
		for _, ev := range evs {
			if ev.Type == parse.EventResult {
				return true
			}
		}
		return false
	})

	if len(events) == 0 || events[0].Type != parse.EventInit {
		t.Fatalf("first event = %#v, want init", events)
	}
	var deltas strings.Builder
	foundTool, foundUsage, foundResultUsage, foundFinalText := false, false, false, false
	for _, ev := range events {
		if ev.Provider != "antigravity" {
			t.Fatalf("event provider = %q, want antigravity", ev.Provider)
		}
		switch ev.Type {
		case parse.EventDelta:
			deltas.WriteString(ev.Message)
		case parse.EventAction:
			if strings.Contains(ev.Message, "edit file") {
				foundTool = true
			}
			if ev.Message == "Hello world" {
				foundFinalText = true
			}
			if strings.Contains(ev.Message, "usage:") && ev.CostUSD == 0 && ev.TokensIn == 0 {
				foundUsage = true
			}
		case parse.EventResult:
			if ev.CostUSD == 0.25 && ev.TokensIn == 1234 {
				foundResultUsage = true
			}
		}
	}
	if deltas.String() != "Hello world" {
		t.Fatalf("delta text = %q, want 'Hello world'", deltas.String())
	}
	if !foundTool {
		t.Fatal("tool_call action event not observed")
	}
	if !foundUsage {
		t.Fatal("live usage action event not observed")
	}
	if !foundResultUsage {
		t.Fatal("result event does not carry usage cost 0.25 and 1234 tokens")
	}
	if !foundFinalText {
		t.Fatal("completed agent response not persisted as an action event")
	}
	if events[len(events)-1].Type != parse.EventResult {
		t.Fatalf("last event type = %q, want result", events[len(events)-1].Type)
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("OnDone not called after end_turn")
	}
}

func TestACPControllerAuthenticateRetry(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "test-key")
	controller, agent, stdout := newACPTestAgent(t, acpControllerConfig{Cwd: "/worktree"})
	defer controller.Close()
	defer stdout.Close()

	handshakeErr := make(chan error, 1)
	go func() { handshakeErr <- controller.Handshake(context.Background()) }()

	msg := agent.read(t)
	if msg.Method != "initialize" {
		t.Fatalf("method = %q, want initialize", msg.Method)
	}
	agent.respond(t, msg.ID, `{"protocolVersion":1,"agentCapabilities":{},"authMethods":[{"id":"gemini-api-key","name":"Gemini API key"}]}`)

	msg = agent.read(t)
	if msg.Method != "session/new" {
		t.Fatalf("method = %q, want session/new", msg.Method)
	}
	agent.respondError(t, msg.ID, -32000, "Authentication required")

	msg = agent.read(t)
	if msg.Method != "authenticate" {
		t.Fatalf("method = %q, want authenticate", msg.Method)
	}
	var authParams acpAuthenticateParams
	if err := json.Unmarshal(msg.Params, &authParams); err != nil {
		t.Fatalf("unmarshal authenticate params: %v", err)
	}
	if authParams.MethodID != "gemini-api-key" {
		t.Fatalf("authenticate methodId = %q, want gemini-api-key", authParams.MethodID)
	}
	agent.respond(t, msg.ID, `{}`)

	msg = agent.read(t)
	if msg.Method != "session/new" {
		t.Fatalf("method = %q, want session/new retry", msg.Method)
	}
	agent.respond(t, msg.ID, `{"sessionId":"sess-2"}`)

	if err := <-handshakeErr; err != nil {
		t.Fatalf("handshake: %v", err)
	}
	if !controller.Steerable() {
		t.Fatal("controller not steerable after authenticate retry")
	}
}

func TestACPControllerInterruptCancelsTurn(t *testing.T) {
	done := make(chan struct{}, 1)
	cfg := acpControllerConfig{
		Cwd: "/worktree",
		OnDone: func() {
			select {
			case done <- struct{}{}:
			default:
			}
		},
	}
	controller, agent, stdout := newACPTestAgent(t, cfg)
	defer controller.Close()
	defer stdout.Close()

	handshakeErr := make(chan error, 1)
	go func() { handshakeErr <- controller.Handshake(context.Background()) }()
	agent.serveHandshake(t, "sess-1")
	if err := <-handshakeErr; err != nil {
		t.Fatalf("handshake: %v", err)
	}

	msg := sendPromptAndReadRequest(t, controller, agent, "task")
	promptID := msg.ID

	interruptErr := make(chan error, 1)
	go func() { interruptErr <- controller.Interrupt(context.Background()) }()
	msg = agent.read(t)
	if msg.Method != "session/cancel" {
		t.Fatalf("method = %q, want session/cancel", msg.Method)
	}
	if len(msg.ID) != 0 {
		t.Fatalf("session/cancel carried id %s, want notification", msg.ID)
	}
	var cancelParams acpCancelParams
	if err := json.Unmarshal(msg.Params, &cancelParams); err != nil {
		t.Fatalf("unmarshal cancel params: %v", err)
	}
	if cancelParams.SessionID != "sess-1" {
		t.Fatalf("cancel sessionId = %q, want sess-1", cancelParams.SessionID)
	}

	select {
	case err := <-interruptErr:
		t.Fatalf("interrupt returned %v before the cancelled turn completed", err)
	default:
	}

	agent.respond(t, promptID, `{"stopReason":"cancelled"}`)
	if err := <-interruptErr; err != nil {
		t.Fatalf("interrupt: %v", err)
	}

	events := collectACPEvents(t, controller.Events(), func(evs []parse.CanonicalEvent) bool {
		for _, ev := range evs {
			if strings.Contains(ev.Message, "cancelled") {
				return true
			}
		}
		return false
	})
	for _, ev := range events {
		if ev.Type == parse.EventResult {
			t.Fatal("cancelled turn emitted a result event")
		}
	}

	select {
	case <-done:
		t.Fatal("OnDone called after cancelled turn, want session to stay alive for steering")
	case <-time.After(300 * time.Millisecond):
	}

	// A replacement prompt issued right after Interrupt returns must be
	// accepted and complete the session.
	msg = sendPromptAndReadRequest(t, controller, agent, "replacement")
	agent.respond(t, msg.ID, `{"stopReason":"end_turn"}`)

	collectACPEvents(t, controller.Events(), func(evs []parse.CanonicalEvent) bool {
		for _, ev := range evs {
			if ev.Type == parse.EventResult {
				return true
			}
		}
		return false
	})

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("OnDone not called after replacement turn ended")
	}
}

func TestACPControllerStreamCloseDuringPromptDoesNotPanic(t *testing.T) {
	controller, agent, stdout := newACPTestAgent(t, acpControllerConfig{Cwd: "/worktree"})
	defer controller.Close()

	handshakeErr := make(chan error, 1)
	go func() { handshakeErr <- controller.Handshake(context.Background()) }()
	agent.serveHandshake(t, "sess-1")
	if err := <-handshakeErr; err != nil {
		t.Fatalf("handshake: %v", err)
	}

	_ = sendPromptAndReadRequest(t, controller, agent, "task")

	// Agent exits mid-turn: closing the controller stdout must fail the
	// pending prompt and close Events without panicking on send.
	if err := stdout.Close(); err != nil {
		t.Fatalf("close stdout: %v", err)
	}

	drained := make(chan struct{})
	go func() {
		for range controller.Events() {
		}
		close(drained)
	}()
	select {
	case <-drained:
	case <-time.After(5 * time.Second):
		t.Fatal("events channel not closed after stream EOF")
	}
}

func TestAntigravityBaseArgs(t *testing.T) {
	args := antigravityBaseArgs(DispatchRequest{Provider: "antigravity", Model: "some-model"})
	if len(args) != 2 || args[0] != "acp" || args[1] != "--process-per-session" {
		t.Fatalf("antigravityBaseArgs = %v, want [acp --process-per-session]", args)
	}
}

func TestComposePromptsAntigravityInlinesSkill(t *testing.T) {
	systemPrompt, finalPrompt := composePrompts("antigravity", "TASK", "PREAMBLE", "SKILL")
	if systemPrompt != "" {
		t.Fatalf("systemPrompt = %q, want empty", systemPrompt)
	}
	preambleAt := strings.Index(finalPrompt, "PREAMBLE")
	skillAt := strings.Index(finalPrompt, "SKILL")
	taskAt := strings.Index(finalPrompt, "TASK")
	if preambleAt < 0 || skillAt < 0 || taskAt < 0 || !(preambleAt < skillAt && skillAt < taskAt) {
		t.Fatalf("finalPrompt order wrong (preamble=%d skill=%d task=%d): %q", preambleAt, skillAt, taskAt, finalPrompt)
	}
}
