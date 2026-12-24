package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/robfig/cron/v3"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"os"
	"strings"
	"time"

	"github.com/hibiken/asynq"
)

type Flow struct {
	Steps      []string
	Cron, Text string
}
type Config struct {
	Providers []Provider
	Flows     map[string]Flow
}
type Job struct{ Flow, Text string }

func (c Config) validate() error {
	if len(c.Flows) == 0 {
		return errors.New("missing flows")
	}
	for _, p := range c.Providers {
		switch p.Kind {
		case "", "openai", "groq", "claude", "gemini":
		default:
			return errors.New("unsupported provider")
		}
		if p.InputUSD < 0 || p.OutputUSD < 0 || p.KeyEnv != "" && !strings.HasPrefix(p.URL, "https://") {
			return errors.New("check pricing and HTTPS")
		}
		if p.Name == "" || p.URL == "" || p.Model == "" || p.KeyEnv != "" && os.Getenv(p.KeyEnv) == "" {
			return errors.New("invalid provider or missing key")
		}
	}
	for name, f := range c.Flows {
		if f.Cron != "" {
			if len(strings.Fields(f.Cron)) != 5 {
				return errors.New("use five cron fields in UTC")
			}
			if _, e := cron.ParseStandard(f.Cron); e != nil {
				return errors.New("invalid cron")
			}
		}
		if !validName.MatchString(name) || len(f.Steps) == 0 || f.Cron != "" && strings.TrimSpace(f.Text) == "" {
			return fmt.Errorf("invalid flow %q", name)
		}
		for i, s := range f.Steps {
			switch s {
			case "trim", "uppercase":
			case "llm":
				if len(c.Providers) == 0 {
					return errors.New("configure providers first")
				}
			case "whatsapp":
				if i != len(f.Steps)-1 || !strings.HasPrefix(os.Getenv("WHATSAPP_URL"), "https://graph.facebook.com/") || os.Getenv("WHATSAPP_TO") == "" || os.Getenv("WHATSAPP_TOKEN") == "" {
					return errors.New("configure WhatsApp and place last")
				}
			case "notify", "slack":
				if i != len(f.Steps)-1 || os.Getenv("NOTIFY_URL") == "" {
					return errors.New("notify requires NOTIFY_URL and final position")
				}
			default:
				return fmt.Errorf("unknown step %q", s)
			}
		}
	}
	return nil
}

func task(j any) *asynq.Task {
	data, _ := json.Marshal(j)
	return asynq.NewTask("workflow", data, asynq.MaxRetry(3), asynq.Timeout(2*time.Minute), asynq.Retention(time.Hour))
}
func (c Config) execute(ctx context.Context, id string, j Job) (Answer, error) {
	f, ok := c.Flows[j.Flow]
	if !ok {
		return Answer{}, asynq.SkipRetry
	}
	a := Answer{Text: j.Text}
	for _, step := range f.Steps {
		if ctx.Err() != nil {
			return Answer{}, ctx.Err()
		}
		switch step {
		case "trim":
			a.Text = strings.TrimSpace(a.Text)
		case "uppercase":
			a.Text = strings.ToUpper(a.Text)
		case "llm":
			x, err := route(ctx, a.Text, c.Providers)
			if err != nil {
				return Answer{}, err
			}
			a = x
		case "whatsapp":
			_, err := post(ctx, os.Getenv("WHATSAPP_URL"), os.Getenv("WHATSAPP_TOKEN"), id, "whatsapp", map[string]any{"messaging_product": "whatsapp", "to": os.Getenv("WHATSAPP_TO"), "type": "text", "text": map[string]string{"body": a.Text}})
			if err != nil {
				return Answer{}, err
			}
		case "notify", "slack":
			_, err := post(ctx, os.Getenv("NOTIFY_URL"), "", id, "", map[string]string{"text": a.Text})
			if err != nil {
				return Answer{}, err
			}
		}
	}
	return a, nil
}

type Envelope struct {
	Job
	Steps []string
	Trace propagation.MapCarrier
}

func snapshot(ctx context.Context, j Job, f Flow) *asynq.Task {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	return task(Envelope{j, f.Steps, carrier})
}
func (c Config) ProcessTask(ctx context.Context, t *asynq.Task) (err error) {
	jobs.Add(1)
	defer func() {
		if err != nil {
			failedJobs.Add(1)
		}
	}()
	var msg Envelope
	if t.Type() != "workflow" || json.Unmarshal(t.Payload(), &msg) != nil {
		return asynq.SkipRetry
	}
	if len(msg.Steps) > 0 {
		c.Flows = map[string]Flow{msg.Flow: {Steps: msg.Steps}}
		if c.validate() != nil {
			return asynq.SkipRetry
		}
	}
	ctx = otel.GetTextMapPropagator().Extract(ctx, msg.Trace)
	ctx, span := otel.Tracer("flowspool").Start(ctx, "workflow.run")
	defer span.End()
	id, _ := asynq.GetTaskID(ctx)
	a, err := c.execute(ctx, id, msg.Job)
	if err != nil {
		return err
	}
	return json.NewEncoder(t.ResultWriter()).Encode(a)
}
