package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrepare(t *testing.T) {
	root := t.TempDir()
	raw := filepath.Join(root, "raw")
	stage := filepath.Join(root, "stage")
	if err := os.Mkdir(raw, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(raw, "story.txt"), []byte("Original prose.\n"), 0644); err != nil {
		t.Fatal(err)
	}
	metadata := []byte("{\n  \"title\": \"Story\", \"author\": \"unknown\"\n}\n")
	metaPath := filepath.Join(raw, "story.metadata.json")
	if _, err := prepare(raw, stage, "story"); err == nil {
		t.Fatal("accepted missing sidecar")
	}
	if err := os.WriteFile(metaPath, []byte("invalid"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(raw, stage, "story"); err == nil {
		t.Fatal("accepted malformed JSON")
	}
	if err := os.WriteFile(metaPath, metadata, 0644); err != nil {
		t.Fatal(err)
	}
	target, err := prepare(raw, stage, "story")
	if err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(filepath.Join(target, "metadata.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(actual) != string(metadata) {
		t.Fatal("metadata was not copied verbatim")
	}
	if _, err := os.Stat(filepath.Join(target, "content.json")); !os.IsNotExist(err) {
		t.Fatal("prepare should not generate annotations")
	}
	if _, err := prepare(raw, stage, "story"); err == nil {
		t.Fatal("overwrote existing draft")
	}
	for _, id := range []string{"", ".", "..", "../story", "missing"} {
		if _, err := prepare(raw, stage, id); err == nil {
			t.Fatalf("accepted ID %q", id)
		}
	}
}
