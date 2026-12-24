package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRouting(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) }))
	defer down.Close()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"answer"}}]}`)
	}))
	defer up.Close()
	ps := []Provider{{Name: "small", URL: down.URL}, {Name: "large", URL: up.URL}}
	for s, want := range map[string]int{"hello": 2, "debug this": 1, strings.Repeat("a", 600): 1} {
		a, err := route(context.Background(), s, ps)
		if err != nil || a.Attempts != want || a.Provider != "large" || a.Text != "answer" {
			t.Fatal(a, err)
		}
	}
	if _, err := route(context.Background(), "hi", ps[:1]); err == nil {
		t.Fatal("expected error")
	}
}
func TestWebhookValidation(t *testing.T) {
	c := Config{Flows: map[string]Flow{"clean": {Steps: []string{"trim", "uppercase"}}}}
	h := c.api("test", nil, nil)
	for _, tc := range []struct {
		token, path, body string
		code              int
	}{
		{"", "clean", "{}", 401}, {"test", "unknown", "{}", 404}, {"test", "clean", "{}", 400}, {"test", "clean", `{"text":"a"}{}`, 400}, {"test", "clean", strings.Repeat(" ", 70000), 400},
	} {
		r := httptest.NewRequest("POST", "/hooks/"+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(w.Code, tc.code)
		}
	}
	a, err := c.execute(context.Background(), "id", Job{"clean", " hello "})
	if err != nil || a.Text != "HELLO" {
		t.Fatal(a, err)
	}
}
func TestNotify(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Idempotency-Key") != "job1" {
			t.Error("missing task id")
		}
	}))
	defer srv.Close()
	t.Setenv("NOTIFY_URL", srv.URL)
	c := Config{Flows: map[string]Flow{"send": {Steps: []string{"notify"}}}}
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.execute(context.Background(), "job1", Job{"send", "hi"}); err != nil {
		t.Fatal(err)
	}
	c.Flows["bad"] = Flow{Steps: []string{"notify", "trim"}}
	if c.validate() == nil {
		t.Fatal("accepted invalid steps")
	}
}
func BenchmarkComplexity(b *testing.B) {
	s := strings.Repeat("abc ", 100)
	for i := 0; i < b.N; i++ {
		complexPrompt(s)
	}
}
