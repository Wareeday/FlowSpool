package main

import (
	"embed"
	"net/http"
)

//go:embed web/*
var static embed.FS

func asset(w http.ResponseWriter, r *http.Request) bool {
	name := r.URL.Path
	switch name {
	case "/":
		name = "/index.html"
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case "/app.js":
		w.Header().Set("Content-Type", "application/javascript")
	case "/style.css":
		w.Header().Set("Content-Type", "text/css")
	default:
		return false
	}
	b, e := static.ReadFile("web" + name)
	if e != nil {
		http.NotFound(w, r)
	} else {
		w.Write(b)
	}
	return true
}
