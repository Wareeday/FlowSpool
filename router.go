package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go.opentelemetry.io/otel"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type Provider struct {
	Name, URL, Model, KeyEnv, Kind string
	InputUSD, OutputUSD            float64
	Premium                        bool
}
type Answer struct {
	Text     string `json:"text"`
	Provider string `json:"provider"`
	Attempts int    `json:"attempts"`
}

var client = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func post(ctx context.Context, url, key, id, kind string, data any) ([]byte, error) {
	body, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("invalid destination")
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		switch kind {
		case "claude":
			req.Header.Set("x-api-key", key)
			req.Header.Set("anthropic-version", "2023-06-01")
		case "gemini":
			req.Header.Set("x-goog-api-key", key)
		default:
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}
	if id != "" {
		req.Header.Set("Idempotency-Key", id)
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("destination unreachable")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20+1))
	if err != nil || len(b) > 1<<20 || res.StatusCode/100 != 2 {
		return nil, errors.New("destination failed")
	}
	return b, nil
}

// Operators order providers by cost. The second is preferred for harder requests.
func complexPrompt(s string) bool {
	if utf8.RuneCountInString(s) >= 600 {
		return true
	}
	s = strings.ToLower(s)
	for _, term := range []string{"debug", "architecture", "step by step", "compare", "analyze"} {
		if strings.Contains(s, term) {
			return true
		}
	}
	return false
}

type tokens struct {
	Prompt     int `json:"prompt_tokens"`
	Completion int `json:"completion_tokens"`
	Input      int `json:"input_tokens"`
	Output     int `json:"output_tokens"`
}

func (p Provider) call(ctx context.Context, s string) (string, int, int, error) {
	ctx, span := otel.Tracer("flowspool").Start(ctx, "provider."+p.Name)
	defer span.End()
	key := os.Getenv(p.KeyEnv)
	if p.KeyEnv != "" && key == "" {
		return "", 0, 0, errors.New("missing key")
	}
	type obj = map[string]any
	data := obj{"model": p.Model, "messages": []obj{{"role": "user", "content": s}}, "stream": false}
	switch p.Kind {
	case "claude":
		data["max_tokens"] = 2048
	case "gemini":
		data = obj{"contents": []obj{{"role": "user", "parts": []obj{{"text": s}}}}}
	}
	b, err := post(ctx, p.URL, key, "", p.Kind, data)
	if err != nil {
		return "", 0, 0, err
	}
	type part struct{ Text string }
	var out struct {
		Choices       []struct{ Message struct{ Content string } }
		Content       []part
		Candidates    []struct{ Content struct{ Parts []part } }
		Usage         tokens
		UsageMetadata struct{ PromptTokenCount, CandidatesTokenCount, ThoughtsTokenCount int }
	}
	if json.Unmarshal(b, &out) != nil {
		return "", 0, 0, errors.New("invalid response")
	}
	var text strings.Builder
	in, n := out.Usage.Prompt, out.Usage.Completion
	switch p.Kind {
	case "claude":
		for _, x := range out.Content {
			text.WriteString(x.Text)
		}
		in, n = out.Usage.Input, out.Usage.Output
	case "gemini":
		if len(out.Candidates) > 0 {
			for _, x := range out.Candidates[0].Content.Parts {
				text.WriteString(x.Text)
			}
		}
		u := out.UsageMetadata
		in, n = u.PromptTokenCount, u.CandidatesTokenCount+u.ThoughtsTokenCount
	default:
		if len(out.Choices) > 0 {
			text.WriteString(out.Choices[0].Message.Content)
		}
	}
	if strings.TrimSpace(text.String()) == "" || text.Len() > 65536 || in < 0 || n < 0 {
		return "", 0, 0, errors.New("empty or invalid output")
	}
	return text.String(), in, n, nil
}
func route(ctx context.Context, s string, providers []Provider) (Answer, error) {
	order := append([]Provider(nil), providers...)
	hard := complexPrompt(s)
	premium := false
	for _, p := range order {
		premium = premium || p.Premium
	}
	estimate := func(p Provider) float64 { return float64(utf8.RuneCountInString(s)/4+1)*p.InputUSD + 512*p.OutputUSD }
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if hard && a.Premium != b.Premium {
			return a.Premium
		}
		return estimate(a) < estimate(b)
	})
	if hard && !premium && len(order) > 1 {
		order[0], order[1] = order[1], order[0]
	}
	for i, p := range order {
		if ctx.Err() != nil {
			return Answer{}, ctx.Err()
		}
		t, in, n, err := p.call(ctx, s)
		record(ctx, p, in, n, err == nil)
		if err == nil {
			return Answer{t, p.Name, i + 1}, nil
		}
	}
	return Answer{}, errors.New("no provider succeeded")
}
