package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// prepare copies provenance verbatim; linguistic work belongs to the annotation skill.
func prepare(rawDir, stagingDir, id string) (string, error) {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
		return "", fmt.Errorf("invalid work ID %q", id)
	}
	source, err := os.Stat(filepath.Join(rawDir, id+".txt"))
	if err != nil {
		return "", err
	}
	if !source.Mode().IsRegular() {
		return "", errors.New("source text must be a regular file")
	}
	metaPath := filepath.Join(rawDir, id+".metadata.json")
	data, err := os.ReadFile(metaPath)
	if err != nil {
		return "", fmt.Errorf("read companion metadata: %w", err)
	}
	if !utf8.Valid(data) || !json.Valid(data) {
		return "", fmt.Errorf("%s: expected valid UTF-8 JSON", metaPath)
	}
	if err := os.MkdirAll(stagingDir, 0755); err != nil {
		return "", err
	}
	target := filepath.Join(stagingDir, id)
	// Mkdir refuses an existing draft instead of replacing its metadata or annotations.
	if err := os.Mkdir(target, 0755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(target, "metadata.json"), data, 0644); err != nil {
		os.RemoveAll(target)
		return "", err
	}
	return target, nil
}

func main() {
	rawDir := flag.String("raw", "text/raw", "source directory")
	stagingDir := flag.String("staging", "text/.staging", "draft directory")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "Usage: go run ./cmd/prepare [flags] WORK_ID")
		os.Exit(1)
	}
	target, err := prepare(*rawDir, *stagingDir, flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("Prepared %s; add content.json, then run the validator.\n", target)
}
