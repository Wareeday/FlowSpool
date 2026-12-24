package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hibiken/asynq"
	_ "github.com/lib/pq"
	"github.com/robfig/cron/v3"
	"golang.org/x/time/rate"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

//go:embed schema.sql
var schema string
var db *sql.DB
var validName = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

func initStore(c Config) {
	if os.Getenv("DATABASE_URL") == "" {
		log.Fatal("DATABASE_URL required")
	}
	var err error
	db, err = sql.Open("postgres", os.Getenv("DATABASE_URL"))
	must(err)
	db.SetMaxOpenConns(12)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	must(err)
	_, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(810035)")
	must(err)
	_, err = tx.ExecContext(ctx, schema)
	must(err)
	for k, v := range c.Flows {
		b, _ := json.Marshal(v)
		_, err = tx.ExecContext(ctx, "INSERT INTO workflows VALUES ($1,$2) ON CONFLICT DO NOTHING", k, string(b))
		must(err)
	}
	must(tx.Commit())
}
func (c Config) list(ctx context.Context) (map[string]Flow, error) {
	if db == nil {
		return c.Flows, nil
	}
	rows, e := db.QueryContext(ctx, "SELECT name,spec FROM workflows")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[string]Flow{}
	for rows.Next() {
		var name string
		var raw []byte
		var f Flow
		if e = rows.Scan(&name, &raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &f); e != nil {
			return nil, e
		}
		out[name] = f
	}
	return out, rows.Err()
}
func roleFor(ctx context.Context, token, auth string) string {
	if token != "" && subtle.ConstantTimeCompare([]byte(auth), []byte("Bearer "+token)) == 1 {
		return "admin"
	}
	if db == nil || !strings.HasPrefix(auth, "Bearer ") {
		return ""
	}
	digest := sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer ")))
	var role string
	if db.QueryRowContext(ctx, "SELECT role FROM accounts WHERE digest=$1", digest[:]).Scan(&role) != nil {
		return ""
	}
	return role
}
func allowed(role, method, path string) bool {
	if role == "admin" {
		return true
	}
	if strings.HasPrefix(path, "/users") {
		return false
	}
	if method == "GET" {
		return role == "operator" || role == "viewer"
	}
	return role == "operator" && method == "POST" && (path == "/route" || strings.HasPrefix(path, "/hooks/"))
}

var limiter = rate.NewLimiter(200, 400)

func unavailable(w http.ResponseWriter) { http.Error(w, "storage unavailable", 503) }
func (c Config) management(m *http.ServeMux) {
	m.HandleFunc("GET /flows", func(w http.ResponseWriter, r *http.Request) {
		flows, e := c.list(r.Context())
		if e != nil {
			unavailable(w)
			return
		}
		reply(w, 200, flows)
	})
	m.HandleFunc("PUT /flows/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		var f Flow
		if !validName.MatchString(name) || !decode(w, r, &f) || len(f.Steps) > 24 || len(f.Text) > 8192 {
			http.Error(w, "invalid flow", 400)
			return
		}
		check := Config{Providers: c.Providers, Flows: map[string]Flow{name: f}}
		if e := check.validate(); e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		b, _ := json.Marshal(f)
		_, e := db.ExecContext(r.Context(), "INSERT INTO workflows VALUES ($1,$2) ON CONFLICT(name) DO UPDATE SET spec=excluded.spec", name, string(b))
		if e != nil {
			unavailable(w)
			return
		}
		reply(w, 200, f)
	})
	m.HandleFunc("PUT /users/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		var a struct{ Role string }
		if !validName.MatchString(name) || !decode(w, r, &a) || (a.Role != "admin" && a.Role != "operator" && a.Role != "viewer") {
			http.Error(w, "invalid account", 400)
			return
		}
		var raw [32]byte
		if _, e := rand.Read(raw[:]); e != nil {
			unavailable(w)
			return
		}
		key := hex.EncodeToString(raw[:])
		digest := sha256.Sum256([]byte(key))
		_, e := db.ExecContext(r.Context(), "INSERT INTO accounts VALUES ($1,$2,$3) ON CONFLICT(name) DO UPDATE SET role=excluded.role,digest=excluded.digest", name, a.Role, digest[:])
		if e != nil {
			unavailable(w)
			return
		}
		reply(w, 200, map[string]string{"token": key, "role": a.Role})
	})
	m.HandleFunc("DELETE /users/{name}", func(w http.ResponseWriter, r *http.Request) {
		_, e := db.ExecContext(r.Context(), "DELETE FROM accounts WHERE name=$1", r.PathValue("name"))
		if e != nil {
			unavailable(w)
			return
		}
		w.WriteHeader(204)
	})
	m.HandleFunc("GET /users", func(w http.ResponseWriter, r *http.Request) {
		rows, e := db.QueryContext(r.Context(), "SELECT name,role FROM accounts")
		if e != nil {
			unavailable(w)
			return
		}
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var n, v string
			if rows.Scan(&n, &v) != nil {
				unavailable(w)
				return
			}
			out[n] = v
		}
		if rows.Err() != nil {
			unavailable(w)
			return
		}
		reply(w, 200, out)
	})
	m.HandleFunc("GET /usage", usage)
}
func record(ctx context.Context, p Provider, in, out int, success bool) {
	calls.Add(1)
	failure := 0
	if !success {
		failures.Add(1)
		failure = 1
	}
	if db == nil {
		return
	}
	cost := (float64(in)*p.InputUSD + float64(out)*p.OutputUSD) / 1e6
	timeout, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_, e := db.ExecContext(timeout, `INSERT INTO usage_daily VALUES ((now() at time zone 'UTC')::date,$1,1,$2,$3,$4,$5)
 ON CONFLICT(day,provider) DO UPDATE SET calls=usage_daily.calls+1,failures=usage_daily.failures+excluded.failures,
 input=usage_daily.input+excluded.input,output=usage_daily.output+excluded.output,usd=usage_daily.usd+excluded.usd`, p.Name, failure, in, out, cost)
	if e != nil {
		log.Print("usage write failed")
	}
}
func usage(w http.ResponseWriter, r *http.Request) {
	rows, e := db.QueryContext(r.Context(), `SELECT provider,sum(calls),sum(failures),sum(input),sum(output),sum(usd) FROM usage_daily WHERE day>=(now() at time zone 'UTC')::date-29 GROUP BY provider ORDER BY provider`)
	if e != nil {
		unavailable(w)
		return
	}
	defer rows.Close()
	type row struct {
		Provider                       string
		Calls, Failures, Input, Output int64
		USD                            float64
	}
	out := []row{}
	for rows.Next() {
		var a row
		if rows.Scan(&a.Provider, &a.Calls, &a.Failures, &a.Input, &a.Output, &a.USD) != nil {
			unavailable(w)
			return
		}
		out = append(out, a)
	}
	if rows.Err() != nil {
		unavailable(w)
		return
	}
	reply(w, 200, out)
}

// Poll the current minute. A stable task ID suppresses duplicate ticks across replicas.
func (c Config) tick(ctx context.Context, q *asynq.Client, now time.Time) error {
	minute := now.UTC().Truncate(time.Minute)
	flows, e := c.list(ctx)
	if e != nil {
		return e
	}
	for name, f := range flows {
		if f.Cron == "" {
			continue
		}
		sched, e := cron.ParseStandard(f.Cron)
		if e != nil || !sched.Next(minute.Add(-time.Minute)).Equal(minute) {
			continue
		}
		id := fmt.Sprintf("cron-%s-%d", name, minute.Unix())
		_, e = q.EnqueueContext(ctx, snapshot(ctx, Job{name, f.Text}, f), asynq.TaskID(id))
		if e != nil && !errors.Is(e, asynq.ErrTaskIDConflict) {
			log.Printf("failed to enqueue schedule %s", name)
		}
	}
	return nil
}

func (c Config) lookup(ctx context.Context, name string) (Flow, error) {
	if db == nil {
		f, ok := c.Flows[name]
		if !ok {
			return Flow{}, sql.ErrNoRows
		}
		return f, nil
	}
	var b []byte
	var f Flow
	if e := db.QueryRowContext(ctx, "SELECT spec FROM workflows WHERE name=$1", name).Scan(&b); e != nil {
		return f, e
	}
	e := json.Unmarshal(b, &f)
	return f, e
}
