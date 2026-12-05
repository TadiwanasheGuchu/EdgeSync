package telemetry

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
)

func TestOTLPHTTPExportsBothSignals(t *testing.T) {
	paths := make(chan string, 4)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || len(body) == 0 || r.Header.Get("Content-Type") != "application/x-protobuf" {
			t.Error("expected OTLP protobuf payload")
		}
		paths <- r.URL.Path
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	defer receiver.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", receiver.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", "")
	shutdown, err := Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, span := otel.Tracer("test").Start(t.Context(), "synthetic-span")
	span.End()
	counter, err := otel.Meter("test").Int64Counter("synthetic.counter")
	if err != nil {
		t.Fatal(err)
	}
	counter.Add(t.Context(), 1)
	if err := shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for len(seen) < 2 {
		select {
		case path := <-paths:
			seen[path] = true
		case <-time.After(time.Second):
			t.Fatalf("expected both signals, saw %v", seen)
		}
	}
	if !seen["/v1/traces"] || !seen["/v1/metrics"] {
		t.Fatalf("unexpected OTLP routes: %v", seen)
	}
}
