// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"path/filepath"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/qiangli/yoke/pkg/service"
)

// A unit that never printed anything still says in its own log why it is
// down, and telemetry holds the change without the free-text reason.
func TestServiceEventReachesUnitLogAndTelemetry(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	rec := tracetest.NewSpanRecorder()
	old := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(old) })

	m := newServiceMonitor(nil, filepath.Join(home, "service"), testWriter{t})
	m.events(service.Event{Unit: "ollama", From: service.Starting, To: service.Failed, Reason: "the private reason"})

	waitFile(t, filepath.Join(home, "service", "ollama", unitLogName),
		"supervisord: starting -> failed (the private reason)")

	spans := rec.Ended()
	if len(spans) != 1 || spans[0].Name() != "service.failed ollama" {
		t.Fatalf("spans = %v, want one service.failed ollama", spans)
	}
	got := map[string]string{}
	for _, a := range spans[0].Attributes() {
		got[string(a.Key)] = a.Value.AsString()
		if strings.Contains(a.Value.AsString(), "private") {
			t.Errorf("the reason leaked into telemetry: %s", a.Key)
		}
	}
	if got["bashy.service.unit"] != "ollama" || got["bashy.service.from"] != "starting" || got["bashy.service.to"] != "failed" {
		t.Errorf("attributes = %v", got)
	}
}

// With no log yet, `service logs` says so and names the next command.
func TestServiceLogsWithoutALogSaysWhatToDo(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	for name, want := range map[string]string{
		"ollama":        "bashy service status ollama",
		"no-such-thing": "bashy service list",
	} {
		cmd := newServiceLogsCmd()
		cmd.SetArgs([]string{name})
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("logs %s = %v, want a hint with %q", name, err, want)
		}
	}
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(b []byte) (int, error) {
	w.t.Log(strings.TrimSpace(string(b)))
	return len(b), nil
}
