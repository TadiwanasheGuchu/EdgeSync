package health

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbesDuringDatabaseOutage(t *testing.T) {
	outage := false
	handler := Handler(func(ctx context.Context) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("readiness callback has no deadline")
		}
		if outage {
			return errors.New("private database details")
		}
		return nil
	})
	check := func(path string, want int, wantBody string) {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != want || response.Body.String() != wantBody {
			t.Fatalf("%s returned %d %q, want %d %q", path, response.Code, response.Body.String(), want, wantBody)
		}
	}

	check("/health/ready", http.StatusOK, "")
	outage = true
	check("/health/live", http.StatusOK, "")
	check("/health/ready", http.StatusServiceUnavailable, "not ready\n")
	outage = false
	check("/health/ready", http.StatusOK, "")
}
