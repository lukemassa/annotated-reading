package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
)

const parsedTextDir = "text/parsed"

type library struct {
	works []work
}

type work struct {
	id    string
	title string
}

type metadata struct {
	Title string
}

func newLibrary() (*library, error) {
	var works []work
	dirs, err := os.ReadDir(parsedTextDir)
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		id := dir.Name()
		data, err := os.ReadFile(filepath.Join(parsedTextDir, id, "metadata.json"))
		if err != nil {
			return nil, fmt.Errorf("reading metadata for %s: %v", id, err)
		}

		var m metadata
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, fmt.Errorf("parsing metadata for %s: %v", id, err)
		}

		works = append(works,
			work{
				id:    id,
				title: m.Title,
			},
		)
	}
	return &library{
		works: works,
	}, nil

}

func (l *library) handleContent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !l.hasWork(id) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(parsedTextDir, id, "content.json"))
	if err != nil {
		http.Error(w, "Failed to open file", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", "application/json")

	if _, err := io.Copy(w, f); err != nil {
		log.Printf("Failed to write response: %v", err)
	}
}

func (l *library) handleTexts(w http.ResponseWriter, r *http.Request) {
	type text struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}

	texts := make([]text, 0, len(l.works))
	for _, work := range l.works {
		texts = append(texts, text{ID: work.id, Title: work.title})
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(texts); err != nil {
		log.Printf("Failed to write response: %v", err)
	}
}

func (l *library) hasWork(id string) bool {
	for _, work := range l.works {
		if work.id == id {
			return true
		}
	}
	return false
}

func (l *library) handleReader(w http.ResponseWriter, r *http.Request) {
	if !l.hasWork(r.PathValue("id")) {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, "static/reader.html")
}

func main() {
	addr := ":8080"

	l, err := newLibrary()
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.Dir("static")))
	mux.HandleFunc("GET /texts/{id}", l.handleReader)
	mux.HandleFunc("GET /api/texts/{id}/content", l.handleContent)
	mux.HandleFunc("GET /api/texts", l.handleTexts)

	log.Printf("Listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
