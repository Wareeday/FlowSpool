package main

import (
	"context"
	"encoding/json"
	"github.com/hibiken/asynq"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestAdapters(t *testing.T) {
	t.Setenv("MODEL_KEY", "fixture")
	for _, tc := range []struct{ kind, header, key, field, body string }{
		{"groq", "Authorization", "Bearer fixture", "messages", `{"choices":[{"message":{"content":"yes"}}],"usage":{"prompt_tokens":7,"completion_tokens":3}}`},
		{"claude", "x-api-key", "fixture", "messages", `{"content":[{"text":"yes"}],"usage":{"input_tokens":7,"output_tokens":3}}`},
		{"gemini", "x-goog-api-key", "fixture", "contents", `{"candidates":[{"content":{"parts":[{"text":"yes"}]}}],"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":2,"thoughtsTokenCount":1}}`},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var data map[string]any
				if r.Header.Get(tc.header) != tc.key || json.NewDecoder(r.Body).Decode(&data) != nil || data[tc.field] == nil {
					t.Error("bad request")
				}
				w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			p := Provider{URL: srv.URL, Kind: tc.kind, KeyEnv: "MODEL_KEY", Model: "demo"}
			s, i, o, e := p.call(context.Background(), "test")
			if s != "yes" || i != 7 || o != 3 || e != nil {
				t.Fatal(s, i, o, e)
			}
		})
	}
}
func TestPriceOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[{"message":{"content":"hi"}}]}`))
	}))
	defer srv.Close()
	ps := []Provider{{Name: "strong", Premium: true, InputUSD: 10, URL: srv.URL}, {Name: "budget", InputUSD: 1, URL: srv.URL}}
	for input, want := range map[string]string{"hi": "budget", "analyze this": "strong"} {
		a, e := route(context.Background(), input, ps)
		if e != nil || a.Provider != want {
			t.Fatal(a, e)
		}
	}
}
func TestScheduleDedup(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("isolated Redis required")
	}
	opts := asynq.RedisClientOpt{Addr: addr}
	q := asynq.NewClient(opts)
	defer q.Close()
	ins := asynq.NewInspector(opts)
	defer ins.Close()
	c := Config{Flows: map[string]Flow{"dedup": {Steps: []string{"trim"}, Cron: "0 6 * * *", Text: "sample"}}}
	now := time.Date(2026, 1, 1, 6, 0, 17, 0, time.UTC)
	for range 2 {
		if e := c.tick(context.Background(), q, now); e != nil {
			t.Fatal(e)
		}
	}
	tasks, e := ins.ListPendingTasks("default")
	if e != nil {
		t.Fatal(e)
	}
	count := 0
	for _, v := range tasks {
		var msg Envelope
		if json.Unmarshal(v.Payload, &msg) == nil && msg.Flow == "dedup" {
			count++
			if len(msg.Steps) != 1 {
				t.Fatal("missing snapshot")
			}
			ins.DeleteTask("default", v.ID)
		}
	}
	if count != 1 {
		t.Fatal(count)
	}
}

type mockHTTP func(*http.Request) (*http.Response, error)

func (m mockHTTP) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }
func TestWhatsApp(t *testing.T) {
	t.Setenv("WHATSAPP_URL", "https://graph.facebook.com/vX/test/messages")
	t.Setenv("WHATSAPP_TOKEN", "mock")
	t.Setenv("WHATSAPP_TO", "123")
	old := client
	defer func() { client = old }()
	client = &http.Client{Transport: mockHTTP(func(r *http.Request) (*http.Response, error) {
		var body struct {
			To   string
			Text struct{ Body string }
		}
		if r.Header.Get("Authorization") != "Bearer mock" || json.NewDecoder(r.Body).Decode(&body) != nil || body.To != "123" || body.Text.Body != "hello" {
			t.Error("incorrect WhatsApp request")
		}
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})}
	c := Config{Flows: map[string]Flow{"send": {Steps: []string{"whatsapp"}}}}
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	if _, e := c.execute(context.Background(), "id", Job{"send", "hello"}); e != nil {
		t.Fatal(e)
	}
}
