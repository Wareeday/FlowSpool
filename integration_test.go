package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/hibiken/asynq"
)

// Run only against an isolated test Redis. This starts a real worker.
func TestScheduledWorkflow(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("set TEST_REDIS_ADDR for integration test")
	}
	opt := asynq.RedisClientOpt{Addr: addr}
	srv := asynq.NewServer(opt, asynq.Config{Concurrency: 2})
	cfg := Config{Flows: map[string]Flow{"beat": {Steps: []string{"uppercase"}}}}
	if err := srv.Start(cfg); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	scheduler := asynq.NewScheduler(opt, nil)
	id := time.Now().UTC().Format("150405.000000000")
	if _, err := scheduler.Register("@every 2s", task(Job{"beat", "tick"}), asynq.TaskID(id)); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.Start(); err != nil {
		t.Fatal(err)
	}
	defer scheduler.Shutdown()
	ins := asynq.NewInspector(opt)
	defer ins.Close()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
		info, err := ins.GetTaskInfo("default", id)
		if err == nil && info.State == asynq.TaskStateCompleted {
			var result Answer
			if json.Unmarshal(info.Result, &result) != nil || result.Text != "TICK" {
				t.Fatal(string(info.Result))
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("scheduled job did not finish")
}
