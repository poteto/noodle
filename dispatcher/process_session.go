package dispatcher

import (
	"context"
	"io"
	"sync"
	"time"

	"github.com/poteto/noodle/event"
	"github.com/poteto/noodle/parse"
)

// processSession implements Session backed by a direct child process.
// It runs the stamp processor in-process (like spritesSession) rather than
// as a shell pipeline stage.
type processSession struct {
	sessionBase
	process    *ProcessHandle
	stderrPath string
	controller *claudeController // nil for non-steerable sessions
	warnings   []string
}

type processSessionConfig struct {
	id            string
	process       *ProcessHandle
	eventWriter   *event.EventWriter
	canonicalPath string
	stampedPath   string
	stderrPath    string
	prompt        string
	warnings      []string
	controller    *claudeController // nil for non-steerable sessions
	sink          SessionEventSink
}

func newProcessSession(cfg processSessionConfig) *processSession {
	return &processSession{
		sessionBase: newSessionBase(sessionBaseConfig{
			id:            cfg.id,
			eventWriter:   cfg.eventWriter,
			stampedPath:   cfg.stampedPath,
			canonicalPath: cfg.canonicalPath,
			prompt:        cfg.prompt,
			sink:          cfg.sink,
		}),
		process:    cfg.process,
		stderrPath: cfg.stderrPath,
		controller: cfg.controller,
		warnings:   append([]string(nil), cfg.warnings...),
	}
}

func (s *processSession) start(ctx context.Context) {
	s.writeInitialHeartbeat()
	stdout := &sessionOutput{ReadCloser: s.process.Stdout()}
	stderr := &sessionOutput{ReadCloser: s.process.Stderr()}
	s.wg.Add(3)

	go func() {
		defer s.wg.Done()
		drainToFile(stderr, s.stderrPath)
	}()

	go func() {
		defer s.wg.Done()
		defer s.closeStreamDone()
		defer stdout.Close()
		interceptor := &canonicalLineInterceptor{onLine: func(line []byte) {
			s.consumeCanonicalLine(line, s.processHook)
		}}
		s.processStream(ctx, stdout, interceptor)
	}()

	go func() {
		defer s.wg.Done()
		s.waitForExit(ctx, stdout, stderr)
	}()

	// A descendant can keep writing after the child exits. Cancellation
	// must interrupt both drains even if neither read ever times out.
	stop := context.AfterFunc(ctx, func() {
		_ = stdout.Close()
		_ = stderr.Close()
	})
	go func() {
		defer stop()
		s.closeEventsWhenDone()
	}()

	for _, warning := range s.warnings {
		s.publish(SessionEvent{
			Type:      "warning",
			Message:   warning,
			Timestamp: nowUTC(),
		})
	}
}

func (s *processSession) processHook(ce parse.CanonicalEvent) {
	s.observeCanonicalEvent(ce)
	if s.controller != nil {
		s.controller.NotifyEvent(string(ce.Type))
	}
}

func (s *processSession) waitForExit(ctx context.Context, stdout, stderr *sessionOutput) {
	select {
	case <-s.process.Done():
	case <-ctx.Done():
		_ = s.process.ForceKill()
		<-s.process.Done()
	}

	stdout.processExited()
	stderr.processExited()
	exitCode, _ := s.process.ExitCode()
	// Sample cancellation after the last stdout event has been processed.
	<-s.streamDone
	s.resolveAndMarkDone(exitCode, ctx.Err() != nil)
}

// A descendant may inherit a writer and keep a session waiting forever
// for EOF. After exit, bound each blocked read independently. Processing
// a batch of events or writing it to disk consumes no part of this budget.
const outputIdleTimeout = 5 * time.Second

type sessionOutput struct {
	io.ReadCloser
	mu      sync.Mutex
	reading bool
	exited  bool
	timer   *time.Timer
}

func (r *sessionOutput) Read(p []byte) (int, error) {
	r.mu.Lock()
	r.reading = true
	if r.exited {
		r.armTimer()
	}
	r.mu.Unlock()

	n, err := r.ReadCloser.Read(p)
	r.mu.Lock()
	r.reading = false
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	r.mu.Unlock()
	return n, err
}

func (r *sessionOutput) processExited() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.exited = true
	if r.reading {
		r.armTimer()
	}
}

func (r *sessionOutput) armTimer() {
	// Stop can race with an already scheduled callback. Only the timer
	// belonging to the current read may interrupt it.
	var timer *time.Timer
	timer = time.AfterFunc(outputIdleTimeout, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.timer == timer {
			_ = r.Close()
		}
	})
	r.timer = timer
}

func (s *processSession) Terminate() error {
	return s.process.Terminate()
}

func (s *processSession) ForceKill() error {
	err := s.process.ForceKill()
	if err != nil {
		return err
	}
	s.markDone("killed")
	return nil
}

func (s *processSession) Controller() AgentController {
	if s.controller != nil {
		return s.controller
	}
	return noopController{}
}

var _ Session = (*processSession)(nil)
