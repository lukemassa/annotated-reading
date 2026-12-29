package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const parsedTextDir = "text/parsed"

type work struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type metadata struct {
	Title string
}

func readLibrary() ([]work, error) {
	works := make([]work, 0)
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
				ID:    id,
				Title: m.Title,
			},
		)
	}
	return works, nil
}

func handleContent(w http.ResponseWriter, r *http.Request) {
	if !checkWork(w, r) {
		return
	}
	id := r.PathValue("id")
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

func handleTexts(w http.ResponseWriter, r *http.Request) {
	works, err := readLibrary()
	if err != nil {
		log.Printf("Failed to load library: %v", err)
		http.Error(w, "Failed to load library", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(works); err != nil {
		log.Printf("Failed to write response: %v", err)
	}
}

func checkWork(w http.ResponseWriter, r *http.Request) bool {
	id := r.PathValue("id")
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
		http.NotFound(w, r)
		return false
	}
	info, err := os.Stat(filepath.Join(parsedTextDir, id))
	if os.IsNotExist(err) {
		http.NotFound(w, r)
		return false
	}
	if err != nil {
		log.Printf("Failed to check work %s: %v", id, err)
		http.Error(w, "Failed to check work", http.StatusInternalServerError)
		return false
	}
	if !info.IsDir() {
		http.NotFound(w, r)
		return false
	}
	return true
}

func handleReader(w http.ResponseWriter, r *http.Request) {
	if !checkWork(w, r) {
		return
	}
	http.ServeFile(w, r, "static/reader.html")
}

func main() {
	addr := ":8080"

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.Dir("static")))
	mux.HandleFunc("GET /texts/{id}", handleReader)
	mux.HandleFunc("GET /api/texts/{id}/content", handleContent)
	mux.HandleFunc("GET /api/texts", handleTexts)

	log.Printf("Listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
