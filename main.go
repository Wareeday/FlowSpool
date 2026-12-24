package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hibiken/asynq"
)

func env(k, d string) string {
	if s := os.Getenv(k); s != "" {
		return s
	}
	return d
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil && dec.Decode(new(any)) == io.EOF
}
func input(w http.ResponseWriter, r *http.Request) string {
	var in struct{ Text string }
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(in.Text) == "" {
		http.Error(w, "send JSON with nonempty text, up to 64 KiB", 400)
		return ""
	}
	return in.Text
}
func (c Config) api(token string, q *asynq.Client, ins *asynq.Inspector) http.Handler {
	m := http.NewServeMux()
	c.management(m)
	m.HandleFunc("GET /metrics", metrics)
	m.HandleFunc("POST /hooks/{flow}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("flow")
		f, e := c.lookup(r.Context(), name)
		if errors.Is(e, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if e != nil {
			unavailable(w)
			return
		}

		s := input(w, r)
		if s == "" {
			return
		}
		var opts []asynq.Option
		id := ""
		if key := r.Header.Get("Idempotency-Key"); key != "" {
			if len(key) > 128 {
				http.Error(w, "idempotency key too long", 400)
				return
			}
			id = fmt.Sprintf("hook-%x", sha256.Sum256([]byte(name+"\x00"+key+"\x00"+s)))
			opts = append(opts, asynq.TaskID(id))
		}
		info, err := q.EnqueueContext(r.Context(), snapshot(r.Context(), Job{name, s}, f), opts...)
		if errors.Is(err, asynq.ErrTaskIDConflict) && id != "" {
			reply(w, 202, map[string]string{"id": id})
			return
		}
		if err != nil {
			http.Error(w, "queue unavailable", 503)
			return
		}
		reply(w, 202, map[string]string{"id": info.ID})
	})
	m.HandleFunc("GET /jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		t, err := ins.GetTaskInfo("default", r.PathValue("id"))
		if errors.Is(err, asynq.ErrTaskNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "queue unavailable", 503)
			return
		}
		var result any
		if t.State == asynq.TaskStateCompleted {
			json.Unmarshal(t.Result, &result)
		}
		reply(w, 200, map[string]any{"state": t.State.String(), "retries": t.Retried, "result": result})
	})
	m.HandleFunc("POST /route", func(w http.ResponseWriter, r *http.Request) {
		s := input(w, r)
		if s == "" {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		a, err := route(ctx, s, c.Providers)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		reply(w, 200, a)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		if r.Method == "GET" && asset(w, r) {
			return
		}
		if r.Method == "GET" && r.URL.Path == "/readyz" {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if db.PingContext(ctx) != nil || q.Ping() != nil {
				unavailable(w)
				return
			}
			w.Write([]byte("ok"))
			return
		}
		if r.Method == "GET" && r.URL.Path == "/healthz" {
			w.Write([]byte("ok"))
			return
		}
		if !limiter.Allow() {
			http.Error(w, "busy", 429)
			return
		}
		role := roleFor(r.Context(), token, r.Header.Get("Authorization"))
		if role == "" {
			http.Error(w, "unauthorized", 401)
			return
		}
		if !allowed(role, r.Method, r.URL.Path) {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.URL.Path == "/me" {
			reply(w, 200, map[string]string{"role": role})
			return
		}
		requests.Add(1)
		ctx := otel.GetTextMapPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := otel.Tracer("flowspool").Start(ctx, "api."+r.Method)
		defer span.End()
		m.ServeHTTP(w, r.WithContext(ctx))
	})
}
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func main() {
	var c Config
	b, err := os.ReadFile(env("CONFIG", "flows.json"))
	must(err)
	must(json.Unmarshal(b, &c))
	must(c.validate())
	initStore(c)
	defer db.Close()
	stopTrace := telemetry()
	defer stopTrace()
	redis := asynq.RedisClientOpt{Addr: env("REDIS_ADDR", "localhost:6379"), Password: os.Getenv("REDIS_PASSWORD")}
	switch env("ROLE", "api") {
	case "worker":
		n, err := strconv.Atoi(env("CONCURRENCY", "8"))
		must(err)
		if n < 1 || n > 512 {
			log.Fatal("invalid concurrency")
		}
		mux := http.NewServeMux()
		mux.HandleFunc("GET /metrics", metrics)
		go func() {
			server := http.Server{Addr: env("METRICS_ADDR", "127.0.0.1:9091"), Handler: mux, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
			log.Print(server.ListenAndServe())
		}()
		srv := asynq.NewServer(redis, asynq.Config{Concurrency: n, ShutdownTimeout: 45 * time.Second})
		must(srv.Run(c))
	case "scheduler":
		q := asynq.NewClient(redis)
		defer q.Close()
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			if e := c.tick(ctx, q, time.Now()); e != nil {
				log.Print("schedule scan failed")
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	case "api":
		token := os.Getenv("API_TOKEN")
		if len(token) < 16 {
			log.Fatal("API_TOKEN requires 16+ characters")
		}
		q := asynq.NewClient(redis)
		defer q.Close()
		ins := asynq.NewInspector(redis)
		defer ins.Close()
		srv := http.Server{Addr: env("ADDR", "127.0.0.1:8080"), Handler: c.api(token, q, ins), ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 32768, ReadTimeout: 10 * time.Second, WriteTimeout: 100 * time.Second, IdleTimeout: 60 * time.Second}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		go func() {
			if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				log.Fatal(err)
			}
		}()
		<-ctx.Done()
		closeCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		must(srv.Shutdown(closeCtx))
	default:
		log.Fatal("invalid ROLE")
	}
}
