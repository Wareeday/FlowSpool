package main

import (
	"context"
	"fmt"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/trace"
	"net/http"
	"os"
	"sync/atomic"
	"time"
)

var calls, failures, jobs, failedJobs, requests atomic.Uint64

func telemetry() func() {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" {
		return func() {}
	}
	exporter, e := otlptracehttp.New(context.Background())
	must(e)
	tp := trace.NewTracerProvider(trace.WithBatcher(exporter))
	otel.SetTracerProvider(tp)
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		tp.Shutdown(ctx)
	}
}
func metrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	fmt.Fprintf(w, "flowspool_requests_total %d\nflowspool_calls_total %d\nflowspool_failures_total %d\nflowspool_jobs_total %d\nflowspool_failed_jobs_total %d\n", requests.Load(), calls.Load(), failures.Load(), jobs.Load(), failedJobs.Load())
}
