package dispatcher

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/poteto/noodle/parse"
)

const acpHandshakeTimeout = 60 * time.Second

// acpControllerConfig configures an ACP client session against `agy acp`.
type acpControllerConfig struct {
	Cwd            string
	Model          string
	ReasoningLevel string
	RawLog         io.Writer
	OnDone         func()
}

// acpController implements AgentController over the Agent Client Protocol
// (JSON-RPC 2.0, newline-delimited, over the child process stdio pipes).
// Unlike the Claude controller it owns stdout: responses, notifications and
// agent-to-client requests all arrive on the same stream and are translated
// into canonical events on Events().
type acpController struct {
	w      io.Writer
	r      *bufio.Reader
	cfg    acpControllerConfig
	rawLog io.Closer

	writeMu sync.Mutex

	mu                   sync.Mutex
	pending              map[string]chan acpCallResult
	sessionID            string
	ready                bool
	pendingPrompts       int
	promptDone           chan struct{}
	usageCostUSD         float64
	usageCostReportedUSD float64
	usageTokensIn        int
	turnText             strings.Builder

	nextID       atomic.Int64
	events       chan parse.CanonicalEvent
	closed       chan struct{}
	closeOnce    sync.Once
	doneOnce     sync.Once
	promptWG     sync.WaitGroup
	emitMu       sync.RWMutex
	eventsClosed bool
}

type acpCallResult struct {
	result json.RawMessage
	rpcErr *acpRPCError
}

type acpRPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *acpRPCError) Error() string {
	return fmt.Sprintf("acp error %d: %s", e.Code, e.Message)
}

type acpMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *acpRPCError    `json:"error,omitempty"`
}

type acpRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type acpNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type acpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *acpRPCError    `json:"error,omitempty"`
}

type acpNewSessionParams struct {
	Cwd        string `json:"cwd"`
	McpServers []any  `json:"mcpServers"`
}

type acpAuthenticateParams struct {
	MethodID string `json:"methodId"`
}

type acpSetModelParams struct {
	SessionID string `json:"sessionId"`
	ModelID   string `json:"modelId"`
}

type acpSetConfigOptionParams struct {
	SessionID string `json:"sessionId"`
	ConfigID  string `json:"configId"`
	Value     string `json:"value"`
}

type acpPromptParams struct {
	SessionID string         `json:"sessionId"`
	Prompt    []acpTextBlock `json:"prompt"`
}

type acpTextBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type acpCancelParams struct {
	SessionID string `json:"sessionId"`
}

func newACPController(stdin io.Writer, stdout io.Reader, cfg acpControllerConfig) *acpController {
	c := &acpController{
		w:       stdin,
		r:       bufio.NewReader(stdout),
		cfg:     cfg,
		pending: make(map[string]chan acpCallResult),
		events:  make(chan parse.CanonicalEvent, 256),
		closed:  make(chan struct{}),
	}
	if closer, ok := cfg.RawLog.(io.Closer); ok {
		c.rawLog = closer
	}
	return c
}

// Start begins reading agent messages from stdout.
func (c *acpController) Start() {
	go c.readLoop()
}

// Events returns canonical events translated from ACP session updates.
func (c *acpController) Events() <-chan parse.CanonicalEvent {
	return c.events
}

func (c *acpController) Steerable() bool {
	c.mu.Lock()
	ready := c.ready
	c.mu.Unlock()
	if !ready {
		return false
	}
	select {
	case <-c.closed:
		return false
	default:
		return true
	}
}

// Close signals the controller closed and closes stdin when closable.
func (c *acpController) Close() {
	c.closeOnce.Do(func() { close(c.closed) })
	if closer, ok := c.w.(io.Closer); ok {
		_ = closer.Close()
	}
}

// Handshake runs initialize + session/new (with one authenticate retry when
// an API key is configured) and applies model/thinking selections.
func (c *acpController) Handshake(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, acpHandshakeTimeout)
	defer cancel()

	initResult, rpcErr, err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{},
		"clientInfo":         map[string]any{"name": "noodle", "title": "Noodle"},
	})
	if err != nil {
		return fmt.Errorf("antigravity acp not initialized: %w", err)
	}
	if rpcErr != nil {
		return fmt.Errorf("antigravity acp not initialized: %s", rpcErr)
	}
	var init struct {
		ProtocolVersion int `json:"protocolVersion"`
	}
	if err := json.Unmarshal(initResult, &init); err == nil && init.ProtocolVersion != 0 && init.ProtocolVersion != 1 {
		return fmt.Errorf("antigravity acp protocol version %d not supported by noodle client (want 1)", init.ProtocolVersion)
	}

	sessionID, err := c.createSession(ctx)
	if err != nil {
		return err
	}

	c.mu.Lock()
	c.sessionID = sessionID
	c.ready = true
	c.mu.Unlock()

	c.emit(parse.EventInit, "antigravity session started")

	if c.cfg.Model != "" {
		_, rpcErr, err := c.call(ctx, "session/set_model", acpSetModelParams{SessionID: sessionID, ModelID: c.cfg.Model})
		if problem := acpProblem(err, rpcErr); problem != "" {
			c.emit(parse.EventAction, fmt.Sprintf("warning: antigravity model selection failed for %q: %s", c.cfg.Model, problem))
		}
	}
	if c.cfg.ReasoningLevel != "" {
		_, rpcErr, err := c.call(ctx, "session/set_config_option", acpSetConfigOptionParams{
			SessionID: sessionID,
			ConfigID:  "thought_level",
			Value:     c.cfg.ReasoningLevel,
		})
		if problem := acpProblem(err, rpcErr); problem != "" {
			c.emit(parse.EventAction, fmt.Sprintf("warning: antigravity thought level selection failed for %q: %s", c.cfg.ReasoningLevel, problem))
		}
	}
	return nil
}

func (c *acpController) createSession(ctx context.Context) (string, error) {
	newSession := func() (json.RawMessage, *acpRPCError, error) {
		return c.call(ctx, "session/new", acpNewSessionParams{Cwd: c.cfg.Cwd, McpServers: []any{}})
	}

	result, rpcErr, err := newSession()
	if rpcErr != nil && isACPAuthRequired(rpcErr) && strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) != "" {
		if _, authErr, authCallErr := c.call(ctx, "authenticate", acpAuthenticateParams{MethodID: "gemini-api-key"}); authCallErr == nil && authErr == nil {
			result, rpcErr, err = newSession()
		}
	}
	if err != nil {
		return "", fmt.Errorf("antigravity session creation failed: %w", err)
	}
	if rpcErr != nil {
		if isACPAuthRequired(rpcErr) {
			return "", fmt.Errorf("antigravity session creation failed: authentication required (run `agy acp --login` once or set GEMINI_API_KEY): %s", rpcErr)
		}
		return "", fmt.Errorf("antigravity session creation failed: %s", rpcErr)
	}
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(result, &created); err != nil || created.SessionID == "" {
		return "", fmt.Errorf("antigravity session creation failed: missing sessionId in response")
	}
	return created.SessionID, nil
}

func isACPAuthRequired(err *acpRPCError) bool {
	return err.Code == -32000 || strings.Contains(err.Message, "Authentication required")
}

func acpProblem(err error, rpcErr *acpRPCError) string {
	if err != nil {
		return err.Error()
	}
	if rpcErr != nil {
		return rpcErr.Error()
	}
	return ""
}

// SendMessage delivers a prompt to the agent session without waiting for the
// new turn to finish. If a turn is already outstanding, the prompt waits for
// it to complete first (mirroring the Claude controller queueing) so agents
// are never handed overlapping prompts.
func (c *acpController) SendMessage(ctx context.Context, prompt string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-c.closed:
		return ErrNotSteerable
	default:
	}
	for {
		c.mu.Lock()
		if !c.ready {
			c.mu.Unlock()
			return fmt.Errorf("antigravity session not ready: acp handshake incomplete")
		}
		if c.pendingPrompts > 0 {
			done := c.promptDone
			c.mu.Unlock()
			select {
			case <-done:
				continue
			case <-ctx.Done():
				return ctx.Err()
			case <-c.closed:
				return ErrNotSteerable
			}
		}
		sessionID := c.sessionID
		c.promptDone = make(chan struct{})
		c.pendingPrompts++
		c.mu.Unlock()

		id := c.nextID.Add(1)
		ch := c.registerPending(id)
		params := acpPromptParams{
			SessionID: sessionID,
			Prompt:    []acpTextBlock{{Type: "text", Text: prompt}},
		}
		if err := c.writeJSON(acpRequest{JSONRPC: "2.0", ID: id, Method: "session/prompt", Params: params}); err != nil {
			c.unregisterPending(id)
			c.promptFinished()
			return err
		}
		c.promptWG.Add(1)
		go c.awaitPrompt(ch)
		return nil
	}
}

// promptFinished records one outstanding prompt completing and closes the
// turn-done signal when the last one finishes. Reports whether the session
// is now idle.
func (c *acpController) promptFinished() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pendingPrompts--
	if c.pendingPrompts > 0 {
		return false
	}
	c.pendingPrompts = 0
	if c.promptDone != nil {
		close(c.promptDone)
		c.promptDone = nil
	}
	return true
}

// Interrupt cancels the active turn via session/cancel and waits for the
// outstanding prompt to complete, so a replacement prompt sent immediately
// after Interrupt returns is never issued over a still-running turn.
func (c *acpController) Interrupt(ctx context.Context) error {
	c.mu.Lock()
	sessionID := c.sessionID
	done := c.promptDone
	c.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-c.closed:
		return ErrNotSteerable
	default:
	}
	if err := c.writeJSON(acpNotification{
		JSONRPC: "2.0",
		Method:  "session/cancel",
		Params:  acpCancelParams{SessionID: sessionID},
	}); err != nil {
		return err
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.closed:
		return ErrNotSteerable
	case <-time.After(claudeInterruptTimeout):
		return fmt.Errorf("antigravity turn not cancelled after %s", claudeInterruptTimeout)
	}
}

// awaitPrompt runs in its own goroutine per outstanding prompt. It is
// tracked by promptWG so readLoop shutdown can drain emitters before
// closing the events channel.
func (c *acpController) awaitPrompt(ch chan acpCallResult) {
	defer c.promptWG.Done()
	res := <-ch

	idle := c.promptFinished()
	finalText := c.takeTurnText()

	if res.rpcErr != nil {
		c.emit(parse.EventError, fmt.Sprintf("antigravity turn failed: %s", res.rpcErr))
		c.finishIfIdle(idle)
		return
	}
	var out struct {
		StopReason string `json:"stopReason"`
	}
	_ = json.Unmarshal(res.result, &out)

	switch out.StopReason {
	case "", "end_turn":
		c.mu.Lock()
		delta := c.usageCostUSD - c.usageCostReportedUSD
		if delta < 0 {
			delta = 0
		}
		c.usageCostReportedUSD = c.usageCostUSD
		tokens := c.usageTokensIn
		c.usageTokensIn = 0
		c.mu.Unlock()
		if strings.TrimSpace(finalText) != "" {
			// Persist the completed response: deltas are live-only and
			// disappear from the feed when the session stops thinking.
			c.emit(parse.EventAction, finalText)
		}
		c.emitEvent(parse.CanonicalEvent{
			Type:     parse.EventResult,
			Message:  "antigravity turn completed",
			CostUSD:  delta,
			TokensIn: tokens,
		})
		c.finishIfIdle(idle)
	case "cancelled":
		c.emit(parse.EventAction, "antigravity turn cancelled")
	default:
		c.emit(parse.EventError, fmt.Sprintf("antigravity turn ended with stop reason %q", out.StopReason))
		c.finishIfIdle(idle)
	}
}

// takeTurnText drains the accumulated agent message text for the turn that
// just completed.
func (c *acpController) takeTurnText() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	text := c.turnText.String()
	c.turnText.Reset()
	return text
}

func (c *acpController) finishIfIdle(idle bool) {
	if !idle {
		return
	}
	c.doneOnce.Do(func() {
		if c.cfg.OnDone != nil {
			c.cfg.OnDone()
		}
	})
}

func (c *acpController) call(ctx context.Context, method string, params any) (json.RawMessage, *acpRPCError, error) {
	id := c.nextID.Add(1)
	ch := c.registerPending(id)
	if err := c.writeJSON(acpRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params}); err != nil {
		c.unregisterPending(id)
		return nil, nil, err
	}
	select {
	case res := <-ch:
		return res.result, res.rpcErr, nil
	case <-ctx.Done():
		c.unregisterPending(id)
		return nil, nil, ctx.Err()
	case <-c.closed:
		c.unregisterPending(id)
		return nil, nil, fmt.Errorf("antigravity acp stream closed before response")
	}
}

func (c *acpController) registerPending(id int64) chan acpCallResult {
	ch := make(chan acpCallResult, 1)
	c.mu.Lock()
	c.pending[fmt.Sprint(id)] = ch
	c.mu.Unlock()
	return ch
}

func (c *acpController) unregisterPending(id int64) {
	c.mu.Lock()
	delete(c.pending, fmt.Sprint(id))
	c.mu.Unlock()
}

func (c *acpController) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode antigravity acp message: %w", err)
	}
	data = append(data, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if _, err := c.w.Write(data); err != nil {
		return fmt.Errorf("antigravity acp write failed: %w", err)
	}
	return nil
}

func (c *acpController) readLoop() {
	defer func() {
		c.failPending()
		c.closeOnce.Do(func() { close(c.closed) })
		c.promptWG.Wait()
		c.emitMu.Lock()
		c.eventsClosed = true
		c.emitMu.Unlock()
		close(c.events)
		if c.rawLog != nil {
			_ = c.rawLog.Close()
		}
	}()
	for {
		line, err := c.r.ReadString('\n')
		if len(line) > 0 {
			c.handleLine([]byte(line))
		}
		if err != nil {
			return
		}
	}
}

func (c *acpController) failPending() {
	c.mu.Lock()
	pending := c.pending
	c.pending = make(map[string]chan acpCallResult)
	c.mu.Unlock()
	for _, ch := range pending {
		select {
		case ch <- acpCallResult{rpcErr: &acpRPCError{Code: -32000, Message: "antigravity acp stream closed before response"}}:
		default:
		}
	}
}

func (c *acpController) handleLine(line []byte) {
	if c.cfg.RawLog != nil {
		_, _ = c.cfg.RawLog.Write(line)
	}
	trimmed := strings.TrimSpace(string(line))
	if trimmed == "" {
		return
	}
	var msg acpMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		c.emit(parse.EventAction, "antigravity acp output (non-protocol): "+truncateRunes(trimmed, 200))
		return
	}
	hasID := len(msg.ID) > 0
	switch {
	case msg.Method != "" && hasID:
		c.handleAgentRequest(msg)
	case msg.Method != "":
		if msg.Method == "session/update" {
			c.handleSessionUpdate(msg.Params)
		}
	case hasID:
		c.mu.Lock()
		ch := c.pending[string(msg.ID)]
		delete(c.pending, string(msg.ID))
		c.mu.Unlock()
		if ch != nil {
			select {
			case ch <- acpCallResult{result: msg.Result, rpcErr: msg.Error}:
			default:
			}
		}
	}
}

func (c *acpController) handleAgentRequest(msg acpMessage) {
	switch msg.Method {
	case "session/request_permission":
		c.handlePermission(msg.ID, msg.Params)
	default:
		_ = c.writeJSON(acpResponse{
			JSONRPC: "2.0",
			ID:      msg.ID,
			Error: &acpRPCError{
				Code:    -32601,
				Message: fmt.Sprintf("method %q not available: noodle acp client capability not advertised", msg.Method),
			},
		})
	}
}

func (c *acpController) handlePermission(id json.RawMessage, params json.RawMessage) {
	var p struct {
		Options []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	_ = json.Unmarshal(params, &p)

	chosen := ""
	for _, want := range []string{"allow_once", "allow_always", "reject_once", "reject_always"} {
		for _, opt := range p.Options {
			if opt.Kind == want && opt.OptionID != "" {
				chosen = opt.OptionID
				break
			}
		}
		if chosen != "" {
			break
		}
	}
	if chosen == "" && len(p.Options) > 0 {
		chosen = p.Options[0].OptionID
	}

	var result any
	if chosen == "" {
		result = map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}
	} else {
		result = map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": chosen}}
	}
	_ = c.writeJSON(acpResponse{JSONRPC: "2.0", ID: id, Result: result})
}

type acpPlanEntry struct {
	Content  string `json:"content"`
	Priority string `json:"priority"`
	Status   string `json:"status"`
}

type acpUsageCost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

type acpSessionUpdate struct {
	SessionUpdate string          `json:"sessionUpdate"`
	Content       json.RawMessage `json:"content"`
	Title         string          `json:"title"`
	Kind          string          `json:"kind"`
	Status        string          `json:"status"`
	ToolCallID    string          `json:"toolCallId"`
	Entries       []acpPlanEntry  `json:"entries"`
	Used          *int            `json:"used"`
	Size          *int            `json:"size"`
	Cost          *acpUsageCost   `json:"cost"`
	Locations     []struct {
		Path string `json:"path"`
	} `json:"locations"`
}

func (c *acpController) handleSessionUpdate(params json.RawMessage) {
	var p struct {
		Update acpSessionUpdate `json:"update"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return
	}
	u := p.Update

	switch u.SessionUpdate {
	case "agent_message_chunk":
		if text := textFromACPContent(u.Content); text != "" {
			c.mu.Lock()
			c.turnText.WriteString(text)
			c.mu.Unlock()
			c.emit(parse.EventDelta, text)
		}
	case "agent_thought_chunk":
		if text := textFromACPContent(u.Content); text != "" {
			c.emit(parse.EventDelta, text)
		}
	case "tool_call":
		c.emit(parse.EventAction, acpToolLabel(u))
	case "tool_call_update":
		if u.Status == "completed" || u.Status == "failed" {
			msg := fmt.Sprintf("tool %s: %s", u.Status, acpToolLabel(u))
			if text := textFromACPContent(u.Content); text != "" {
				msg += ": " + truncateRunes(text, 500)
			}
			c.emit(parse.EventAction, msg)
		}
	case "plan":
		lines := make([]string, 0, len(u.Entries))
		for _, e := range u.Entries {
			if strings.TrimSpace(e.Content) == "" {
				continue
			}
			lines = append(lines, fmt.Sprintf("- [%s] %s", e.Status, e.Content))
		}
		if len(lines) > 0 {
			c.emit(parse.EventAction, "plan:\n"+strings.Join(lines, "\n"))
		}
	case "usage_update":
		c.handleUsageUpdate(u)
	default:
		// user_message_chunk (echo of our own prompt), mode/config/command
		// updates and unknown variants carry no canonical event.
	}
}

func (c *acpController) handleUsageUpdate(u acpSessionUpdate) {
	if u.Used == nil && u.Cost == nil {
		return
	}
	// Accumulate here; cost and tokens are reported on the turn's result
	// event, which is the path monitor claims and cost events persist.
	// The action event below is live-only narrative.
	c.mu.Lock()
	if u.Used != nil {
		c.usageTokensIn = *u.Used
	}
	if u.Cost != nil && (u.Cost.Currency == "" || strings.EqualFold(u.Cost.Currency, "USD")) {
		c.usageCostUSD = u.Cost.Amount
	}
	c.mu.Unlock()

	var message string
	switch {
	case u.Used != nil && u.Size != nil:
		message = fmt.Sprintf("usage: %d/%d tokens", *u.Used, *u.Size)
	case u.Used != nil:
		message = fmt.Sprintf("usage: %d tokens", *u.Used)
	default:
		message = "usage update"
	}
	c.emit(parse.EventAction, message)
}

func acpToolLabel(u acpSessionUpdate) string {
	label := u.Title
	if label == "" {
		label = u.Kind
	}
	if label == "" {
		label = u.ToolCallID
	}
	if label == "" {
		label = "tool call"
	}
	if len(u.Locations) > 0 {
		paths := make([]string, 0, len(u.Locations))
		for _, loc := range u.Locations {
			if loc.Path != "" {
				paths = append(paths, loc.Path)
			}
		}
		if len(paths) > 0 {
			label += " (" + strings.Join(paths, ", ") + ")"
		}
	}
	return label
}

func textFromACPContent(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var block struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &block); err == nil && block.Type == "text" {
		return block.Text
	}
	var blocks []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Path    string `json:"path"`
		Content *struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		switch {
		case b.Content != nil && b.Content.Text != "":
			parts = append(parts, b.Content.Text)
		case b.Text != "":
			parts = append(parts, b.Text)
		case b.Type == "diff" && b.Path != "":
			parts = append(parts, "diff: "+b.Path)
		}
	}
	return strings.Join(parts, " ")
}

func truncateRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}

func (c *acpController) emit(typ parse.EventType, message string) {
	c.emitEvent(parse.CanonicalEvent{Type: typ, Message: message})
}

func (c *acpController) emitEvent(ev parse.CanonicalEvent) {
	ev.Provider = "antigravity"
	if ev.Timestamp.IsZero() {
		ev.Timestamp = nowUTC()
	}
	c.emitMu.RLock()
	defer c.emitMu.RUnlock()
	if c.eventsClosed {
		return
	}
	select {
	case c.events <- ev:
	case <-c.closed:
	}
}

var _ AgentController = (*acpController)(nil)
