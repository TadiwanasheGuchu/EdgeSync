package health

import (
	"context"
	"net/http"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
)

func Handler(ready func(context.Context) error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, span := otel.Tracer("edgesync/health").Start(r.Context(), "database.readiness")
		defer span.End()
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()

		if err := ready(ctx); err != nil {
			span.SetStatus(codes.Error, "database or schema unavailable")
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	return mux
}
