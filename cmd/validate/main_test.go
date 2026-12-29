package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pointer[T any](v T) *T { return &v }

func sample() annotation {
	return annotation{Title: "Die Party", Entries: []entry{
		{Text: "Wir ", Dictionary: pointer("wir"), Meaning: pointer("we")},
		{Text: "fangen ", Dictionary: pointer("anfangen"), Meaning: pointer("start")},
		{Text: "die Party ", Dictionary: pointer("die Party"), Meaning: pointer("the party")},
		{Text: "an.\n", IncludedIn: pointer(-2)},
	}}
}

func TestValidate(t *testing.T) {
	const source = "Wir fangen die Party an.\n"
	for _, tc := range []struct {
		name   string
		change func(*annotation)
	}{
		{"missing title", func(a *annotation) { a.Title = " " }},
		{"no entries", func(a *annotation) { a.Entries = nil }},
		{"empty text", func(a *annotation) { a.Entries[0].Text = "" }},
		{"lost newline", func(a *annotation) { a.Entries[3].Text = "an." }},
		{"missing dictionary", func(a *annotation) { a.Entries[0].Dictionary = nil }},
		{"blank meaning", func(a *annotation) { a.Entries[0].Meaning = pointer(" ") }},
		{"self reference", func(a *annotation) { a.Entries[3].IncludedIn = pointer(0) }},
		{"forward reference", func(a *annotation) { a.Entries[3].IncludedIn = pointer(1) }},
		{"out of bounds", func(a *annotation) { a.Entries[3].IncludedIn = pointer(-4) }},
		{"reference chain", func(a *annotation) {
			a.Entries[2] = entry{Text: "die Party ", IncludedIn: pointer(-1)}
			a.Entries[3].IncludedIn = pointer(-1)
		}},
		{"reference annotation", func(a *annotation) { a.Entries[3].Dictionary = pointer("an") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := sample()
			tc.change(&a)
			if err := validate(source, a); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
	if err := validate(source, sample()); err != nil {
		t.Fatal(err)
	}
}

func TestValidateWork(t *testing.T) {
	root := t.TempDir()
	raw := filepath.Join(root, "raw")
	parsed := filepath.Join(root, "parsed")
	work := filepath.Join(parsed, "party")
	for _, dir := range []string{raw, work} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	source := "Wir fangen die Party an.\n"
	write(filepath.Join(raw, "party.txt"), []byte(source))
	write(filepath.Join(work, "metadata.json"), []byte(`{"title":"Die Party"}`))
	write(filepath.Join(raw, "party.metadata.json"), []byte(`{"title":"Die Party"}`))
	data, _ := json.Marshal(sample().Entries)
	write(filepath.Join(work, "content.json"), data)
	if err := run(raw, parsed, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	metaPath := filepath.Join(work, "metadata.json")
	original, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	write(metaPath, []byte(strings.Replace(string(original), "Die Party", "Changed title", 1)))
	if err := validateWork(raw, parsed, "party"); err == nil || !strings.Contains(err.Error(), "differs from raw") {
		t.Fatalf("expected metadata drift error, got %v", err)
	}
	write(metaPath, []byte(`{"title":"Die Party","source":"https://example.org/different"}`))
	if err := validateWork(raw, parsed, "party"); err == nil || !strings.Contains(err.Error(), "differs from raw") {
		t.Fatalf("expected provenance drift error, got %v", err)
	}
	write(metaPath, original)
	rawMetaPath := filepath.Join(raw, "party.metadata.json")
	if err := os.Remove(rawMetaPath); err != nil {
		t.Fatal(err)
	}
	if err := validateWork(raw, parsed, "party"); err == nil {
		t.Fatal("accepted missing raw metadata")
	}
	write(rawMetaPath, original)
	write(filepath.Join(raw, "party.txt"), []byte(strings.TrimSuffix(source, "\n")))
	err = validateWork(raw, parsed, "party")
	if err == nil || !strings.Contains(err.Error(), "text mismatch at byte") {
		t.Fatalf("expected mismatch diagnostic, got %v", err)
	}
	write(filepath.Join(work, "content.json"), append(data, []byte(` {}`)...))
	if err := validateWork(raw, parsed, "party"); err == nil {
		t.Fatal("accepted trailing JSON")
	}
	write(filepath.Join(work, "content.json"), []byte(`[{"text":"x","typo":true}]`))
	if err := validateWork(raw, parsed, "party"); err == nil {
		t.Fatal("accepted unknown field")
	}
	if err := validateWork(raw, parsed, "../party"); err == nil {
		t.Fatal("accepted invalid ID")
	}
	if err := run(raw, parsed, []string{"missing", "party"}, io.Discard); err == nil || !strings.Contains(err.Error(), "missing:") || !strings.Contains(err.Error(), "party:") {
		t.Fatalf("expected both failures, got %v", err)
	}
}

func TestUnicodeMismatch(t *testing.T) {
	err := textMismatch("süß\n", "süß")
	if !strings.Contains(err.Error(), `expected "süß\n"`) {
		t.Fatal(err)
	}
}

func TestMetadata(t *testing.T) {
	for _, tc := range []struct {
		name  string
		data  string
		valid bool
	}{
		{"title only", `{"title":"Die Party"}`, true},
		{"full metadata", `{"title":"Die Party","author":"Example author","source":"https://example.org/story","rights":"Used with permission"}`, true},
		{"missing title", `{}`, false},
		{"blank title", `{"title":" "}`, false},
		{"null title", `{"title":null}`, false},
		{"blank author", `{"title":"Test","author":" "}`, false},
		{"blank source", `{"title":"Test","source":" "}`, false},
		{"blank rights", `{"title":"Test","rights":" "}`, false},
		{"old nested source", `{"title":"Test","source":{"url":"https://example.org"}}`, false},
		{"wrong field type", `{"title":"Test","author":42}`, false},
		{"unknown field", `{"title":"Test","edition":"1857"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "metadata.json")
			if err := os.WriteFile(path, []byte(tc.data), 0644); err != nil {
				t.Fatal(err)
			}
			var m metadata
			err := readJSON(path, &m)
			if err == nil {
				err = validateMetadata(m)
			}
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
		})
	}
}
