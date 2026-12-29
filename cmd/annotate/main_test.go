package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func fakeAPI(t *testing.T, status int, body string, check func(*http.Request)) annotator {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if check != nil {
			check(r)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return annotator{client: server.Client(), endpoint: server.URL, key: "test-key", model: "test-model"}
}

func response(t *testing.T, text string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"status": "completed", "output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": text}}}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPipeline(t *testing.T) {
	root := t.TempDir()
	raw := filepath.Join(root, "raw")
	parsed := filepath.Join(root, "parsed")
	if err := os.Mkdir(raw, 0755); err != nil {
		t.Fatal(err)
	}
	source := "Wir fangen die Party an.\n"
	if err := os.WriteFile(filepath.Join(raw, "party.txt"), []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(sample())
	calls := 0
	a := fakeAPI(t, 200, response(t, string(data)), func(r *http.Request) {
		calls++
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("incorrect request")
		}
		var payload struct {
			Input        string `json:"input"`
			Instructions string `json:"instructions"`
			Store        bool   `json:"store"`
			Text         struct {
				Format struct {
					Strict bool            `json:"strict"`
					Schema json.RawMessage `json:"schema"`
				} `json:"format"`
			} `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload.Input != source || payload.Instructions != prompt || payload.Store || !payload.Text.Format.Strict || !json.Valid(payload.Text.Format.Schema) {
			t.Error("incorrect annotation payload")
		}
	})
	if err := run(context.Background(), raw, parsed, a); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(parsed, "party", "content.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), "null") {
		t.Fatal("optional fields should be omitted")
	}
	var entries []entry
	if err := json.Unmarshal(content, &entries); err != nil {
		t.Fatal(err)
	}
	metadata, err := os.ReadFile(filepath.Join(parsed, "party", "metadata.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta struct{ Title string }
	if err := json.Unmarshal(metadata, &meta); err != nil {
		t.Fatal(err)
	}
	if err := validate(source, annotation{meta.Title, entries}); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), raw, parsed, a); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected one call, got %d", calls)
	}
	if err := save(parsed, "party", sample()); err == nil {
		t.Fatal("existing work overwritten")
	}
}

func TestAPIFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"HTTP error", 429, `{"error":{"message":"rate limited"}}`},
		{"incomplete", 200, `{"status":"incomplete","output":[]}`},
		{"refusal", 200, `{"status":"completed","output":[{"type":"message","content":[{"type":"refusal"}]}]}`},
		{"malformed envelope", 200, `{`},
		{"missing output", 200, `{"status":"completed","output":[]}`},
		{"invalid source reconstruction", 200, response(t, `{"title":"Test","entries":[{"text":"changed","dictionary":"x","meaning":"x"}]}`)},
		{"fractional offset", 200, response(t, `{"title":"Test","entries":[{"text":"x","included_in":-1.5}]}`)},
		{"unknown field", 200, response(t, `{"title":"Test","entries":[],"extra":true}`)},
		{"trailing JSON", 200, response(t, `{} {}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fakeAPI(t, tc.status, tc.body, nil)
			if _, err := a.annotate(context.Background(), "original"); err == nil {
				t.Fatal("expected failure")
			}
		})
	}
}

func TestFailureLeavesNoOutputAndContinues(t *testing.T) {
	root := t.TempDir()
	raw := filepath.Join(root, "raw")
	parsed := filepath.Join(root, "parsed")
	if err := os.Mkdir(raw, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(raw, name), []byte("source"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	a := fakeAPI(t, 200, response(t, `{"title":"Test","entries":[]}`), func(*http.Request) { calls++ })
	if err := run(context.Background(), raw, parsed, a); err == nil {
		t.Fatal("expected error")
	}
	if calls != 2 {
		t.Fatalf("expected both files attempted, got %d", calls)
	}
	dirs, err := os.ReadDir(parsed)
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) != 0 {
		t.Fatal("failed annotations left output")
	}
}

func TestAPIErrorDetails(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		want   []string
		absent []string
	}{
		{"quota", `{"error":{"code":"insufficient_quota","type":"insufficient_quota","message":"Check your billing details."}}`, []string{`code="insufficient_quota"`, `type="insufficient_quota"`, "Check your billing details."}, nil},
		{"rate limit", `{"error":{"code":"rate_limit_exceeded","message":"Please try again later."}}`, []string{"rate_limit_exceeded", "Please try again later."}, nil},
		{"credentials", `{"error":{"code":null,"message":"Key test-key and sk-proj-other-secret and Bearer another-secret rejected"}}`, []string{"[REDACTED]", "rejected"}, []string{"test-key", "sk-proj-other-secret", "another-secret"}},
		{"malformed", `<html>test-key private response</html>`, nil, []string{"test-key", "private response"}},
		{"empty", ``, nil, nil},
		{"oversized", `{"error":{"message":"` + strings.Repeat("x", 64<<10) + `"}}`, nil, []string{"xxx"}},
		{"newlines", `{"error":{"message":"first\nsecond"}}`, []string{`first\nsecond`}, []string{"first\nsecond"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fakeAPI(t, 429, tc.body, nil)
			_, err := a.annotate(context.Background(), "source")
			if err == nil {
				t.Fatal("expected error")
			}
			message := err.Error()
			for _, want := range append(tc.want, "OpenAI HTTP 429", "request ID") {
				if !strings.Contains(message, want) {
					t.Errorf("missing %q in %s", want, message)
				}
			}
			for _, absent := range tc.absent {
				if strings.Contains(message, absent) {
					t.Errorf("unexpected %q in error", absent)
				}
			}
		})
	}
}
