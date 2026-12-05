package syncapi

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

var meter = otel.Meter("edgesync/syncapi")
var durations, _ = meter.Float64Histogram("edgesync.http.duration",
	metric.WithUnit("s"),
	metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.15, 0.25, 0.5, 1, 2.5, 5, 10),
)
var requests, _ = meter.Int64Counter("edgesync.http.requests")
var outcomes, _ = meter.Int64Counter("edgesync.push.outcomes")
var resets, _ = meter.Int64Counter("edgesync.checkpoint.resets")
var lag, _ = meter.Int64Histogram("edgesync.pull.position_lag", metric.WithUnit("{sequence}"))

func observe(ctx context.Context, span trace.Span, route string, start time.Time, requestError error) {
	defer span.End()
	status := 200
	if requestError != nil {
		var known apiError
		if errors.As(requestError, &known) {
			status = known.status
			if known.code == "snapshot_required" {
				resets.Add(ctx, 1)
			}
		} else {
			status = 503
		}
	}
	tags := []attribute.KeyValue{attribute.String("http.route", route), attribute.Int("http.response.status_code", status)}
	span.SetAttributes(tags...)
	if status >= 500 {
		span.SetStatus(codes.Error, "request unsuccessful")
	}
	durations.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(tags...))
	requests.Add(ctx, 1, metric.WithAttributes(tags...))
}
