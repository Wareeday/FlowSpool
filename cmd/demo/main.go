// Local fixture for the quickstart. Never send real credentials here.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
)

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /down", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "offline", 503) })
	m.HandleFunc("POST /chat", func(w http.ResponseWriter, r *http.Request) {
		var v struct{ Messages []struct{ Content string } }
		if json.NewDecoder(r.Body).Decode(&v) != nil || len(v.Messages) == 0 {
			http.Error(w, "invalid", 400)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": "Demo reply: " + v.Messages[0].Content}}}})
	})
	addr := os.Getenv("DEMO_ADDR")
	if addr == "" {
		addr = "127.0.0.1:9090"
	}
	log.Fatal(http.ListenAndServe(addr, m))
}
