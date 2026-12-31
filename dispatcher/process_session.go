package dispatcher

import (
	"context"
	"encoding/json"
	"os"
	"strings"

	"github.com/poteto/noodle/event"
	"github.com/poteto/noodle/parse"
)

// processSession implements Session backed by a direct child process.
// It runs the stamp processor in-process (like spritesSession) rather than
// as a shell pipeline stage.
type processSession struct {
	sessionBase
	process    *ProcessHandle
	controller AgentController // nil for non-steerable sessions
	acp        *acpController  // non-nil only for antigravity sessions
	warnings   []string
}

type processSessionConfig struct {
	id            string
	process       *ProcessHandle
	eventWriter   *event.EventWriter
	canonicalPath string
	stampedPath   string
	prompt        string
	warnings      []string
	controller    AgentController // nil for non-steerable sessions
	sink          SessionEventSink
}

func newProcessSession(cfg processSessionConfig) *processSession {
	s := &processSession{
		sessionBase: newSessionBase(sessionBaseConfig{
			id:            cfg.id,
			eventWriter:   cfg.eventWriter,
			stampedPath:   cfg.stampedPath,
			canonicalPath: cfg.canonicalPath,
			prompt:        cfg.prompt,
			sink:          cfg.sink,
		}),
		process:    cfg.process,
		controller: cfg.controller,
		warnings:   append([]string(nil), cfg.warnings...),
	}
	if acp, ok := cfg.controller.(*acpController); ok {
		s.acp = acp
	}
	return s
}

func (s *processSession) start(ctx context.Context) {
	s.writeInitialHeartbeat()
	s.wg.Add(2)

	go func() {
		defer s.wg.Done()
		defer s.closeStreamDone()
		if s.acp != nil {
			s.processACPStream(s.acp)
			return
		}
		interceptor := &canonicalLineInterceptor{onLine: func(line []byte) {
			s.consumeCanonicalLine(line, s.processHook)
		}}
		s.processStream(ctx, s.process.Stdout(), interceptor)
	}()

	go func() {
		defer s.wg.Done()
		s.waitForExit(ctx)
	}()

	go s.closeEventsWhenDone()

	for _, warning := range s.warnings {
		s.publish(SessionEvent{
			Type:      "warning",
			Message:   warning,
			Timestamp: nowUTC(),
		})
	}
}

// processACPStream drains canonical events from an ACP controller (which
// owns the child process stdout) into the same consumption path the stamp
// pipeline feeds for NDJSON providers.
func (s *processSession) processACPStream(acp *acpController) {
	var canonicalFile *os.File
	if strings.TrimSpace(s.canonicalPath) != "" {
		f, err := os.Create(s.canonicalPath)
		if err != nil {
			s.publish(SessionEvent{Type: "warning", Message: "create canonical file: " + err.Error(), Timestamp: nowUTC()})
		} else {
			canonicalFile = f
			defer f.Close()
		}
	}
	for ev := range acp.Events() {
		line, err := json.Marshal(ev)
		if err != nil {
			continue
		}
		if canonicalFile != nil {
			_, _ = canonicalFile.Write(append(line, '\n'))
		}
		s.consumeCanonicalLine(line, s.processHook)
	}
}

func (s *processSession) processHook(ce parse.CanonicalEvent) {
	s.observeCanonicalEvent(ce)
	if s.controller != nil {
		if notifier, ok := s.controller.(interface{ NotifyEvent(string) }); ok {
			notifier.NotifyEvent(string(ce.Type))
		}
	}
}

func (s *processSession) waitForExit(ctx context.Context) {
	select {
	case <-s.process.Done():
	case <-ctx.Done():
		_ = s.process.ForceKill()
		<-s.process.Done()
	}

	exitCode, _ := s.process.ExitCode()
	s.resolveAndMarkDone(exitCode, ctx.Err() != nil)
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
