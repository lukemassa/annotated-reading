package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed prompt.txt
var prompt string

const responseSchema = `{"type":"object","properties":{"title":{"type":"string"},"entries":{"type":"array","items":{"type":"object","properties":{"text":{"type":"string"},"dictionary":{"type":["string","null"]},"meaning":{"type":["string","null"]},"included_in":{"type":["integer","null"]}},"required":["text","dictionary","meaning","included_in"],"additionalProperties":false}}},"required":["title","entries"],"additionalProperties":false}`

type entry struct {
	Text       string  `json:"text"`
	Dictionary *string `json:"dictionary,omitempty"`
	Meaning    *string `json:"meaning,omitempty"`
	IncludedIn *int    `json:"included_in,omitempty"`
}

type annotation struct {
	Title   string  `json:"title"`
	Entries []entry `json:"entries"`
}

func validate(source string, a annotation) error {
	if strings.TrimSpace(a.Title) == "" {
		return errors.New("missing title")
	}
	if len(a.Entries) == 0 {
		return errors.New("no entries")
	}
	var reconstructed strings.Builder
	for i, e := range a.Entries {
		if e.Text == "" {
			return fmt.Errorf("entry %d: empty text", i)
		}
		reconstructed.WriteString(e.Text)
		if e.IncludedIn != nil {
			offset := *e.IncludedIn
			if offset >= 0 || offset < -i {
				return fmt.Errorf("entry %d: invalid backward reference %d", i, offset)
			}
			if a.Entries[i+offset].IncludedIn != nil {
				return fmt.Errorf("entry %d: reference chain", i)
			}
			if e.Dictionary != nil || e.Meaning != nil {
				return fmt.Errorf("entry %d: reference has dictionary or meaning", i)
			}
		} else if e.Dictionary == nil || e.Meaning == nil || strings.TrimSpace(*e.Dictionary) == "" || strings.TrimSpace(*e.Meaning) == "" {
			return fmt.Errorf("entry %d: missing dictionary or meaning", i)
		}
	}
	if reconstructed.String() != source {
		return errors.New("annotated text does not exactly reproduce source")
	}
	return nil
}

type annotator struct {
	client   *http.Client
	endpoint string
	key      string
	model    string
}

var credentialPattern = regexp.MustCompile(`(?i)\b(sk-[a-z0-9_.*-]+|bearer[ \t]+\S+)`)

func apiError(resp *http.Response, key string) error {
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	redact := func(value string) string {
		if key != "" {
			value = strings.ReplaceAll(value, key, "[REDACTED]")
		}
		return credentialPattern.ReplaceAllString(value, "[REDACTED]")
	}
	detail := fmt.Sprintf("OpenAI HTTP %d (request ID %s)", resp.StatusCode, redact(resp.Header.Get("x-request-id")))
	// Decode only structured error fields; never log an arbitrary response body.
	data, err := io.ReadAll(io.LimitReader(resp.Body, (64<<10)+1))
	if err == nil && len(data) <= 64<<10 && json.Unmarshal(data, &body) == nil {
		if body.Error.Code != "" {
			detail += fmt.Sprintf(" code=%q", redact(body.Error.Code))
		}
		if body.Error.Type != "" {
			detail += fmt.Sprintf(" type=%q", redact(body.Error.Type))
		}
		if body.Error.Message != "" {
			detail += fmt.Sprintf(": %q", redact(body.Error.Message))
		}
	}
	return errors.New(detail)
}

func (a annotator) annotate(ctx context.Context, source string) (annotation, error) {
	var result annotation
	payload := map[string]any{
		"model": a.model, "instructions": prompt, "input": source, "store": false,
		"max_output_tokens": 32768,
		"text":              map[string]any{"format": map[string]any{"type": "json_schema", "name": "annotated_text", "strict": true, "schema": json.RawMessage(responseSchema)}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return result, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint, bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Authorization", "Bearer "+a.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return result, fmt.Errorf("OpenAI request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, apiError(resp, a.key)
	}
	var response struct {
		Status string `json:"status"`
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&response); err != nil {
		return result, fmt.Errorf("decode OpenAI response: %w", err)
	}
	if response.Status != "completed" {
		return result, fmt.Errorf("OpenAI response status %q; no output saved", response.Status)
	}
	var output strings.Builder
	for _, item := range response.Output {
		for _, content := range item.Content {
			if content.Type == "refusal" {
				return result, errors.New("model refused annotation")
			}
			if item.Type == "message" && content.Type == "output_text" {
				output.WriteString(content.Text)
			}
		}
	}
	decoder := json.NewDecoder(strings.NewReader(output.String()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return result, fmt.Errorf("decode annotation: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return result, errors.New("annotation contains trailing data")
	}
	if err := validate(source, result); err != nil {
		return result, fmt.Errorf("validate annotation: %w", err)
	}
	return result, nil
}

func save(parsedDir, id string, a annotation) error {
	// Stage beside parsedDir, so the server never sees an unfinished work.
	temp, err := os.MkdirTemp(filepath.Dir(parsedDir), ".annotate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	for name, value := range map[string]any{
		"metadata.json": struct {
			Title string `json:"title"`
		}{a.Title},
		"content.json": a.Entries,
	} {
		data, err := json.MarshalIndent(value, "", "    ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(temp, name), append(data, '\n'), 0644); err != nil {
			return err
		}
	}
	if err := os.Chmod(temp, 0755); err != nil {
		return err
	}
	target := filepath.Join(parsedDir, id)
	if _, err := os.Lstat(target); err == nil {
		return fmt.Errorf("destination already exists: %s", target)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(temp, target)
}

func run(ctx context.Context, rawDir, parsedDir string, a annotator) error {
	files, err := os.ReadDir(rawDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(parsedDir, 0755); err != nil {
		return err
	}
	var failures []error
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		if !file.Type().IsRegular() || filepath.Ext(file.Name()) != ".txt" {
			continue
		}
		id := strings.TrimSuffix(file.Name(), ".txt")
		if id == "" || id == "." || id == ".." {
			failures = append(failures, fmt.Errorf("invalid filename %q", file.Name()))
			continue
		}
		target := filepath.Join(parsedDir, id)
		if _, err := os.Lstat(target); err == nil {
			log.Printf("Skipping %s: parsed output exists", id)
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		log.Printf("Annotating %s", id)
		err := func() error {
			source, err := os.ReadFile(filepath.Join(rawDir, file.Name()))
			if err != nil {
				return err
			}
			if !utf8.Valid(source) || len(bytes.TrimSpace(source)) == 0 {
				return errors.New("source must be nonempty UTF-8 text")
			}
			if a.key == "" {
				return errors.New("set OPENAI_API_KEY to annotate new works")
			}
			result, err := a.annotate(ctx, string(source))
			if err != nil {
				return err
			}
			return save(parsedDir, id, result)
		}()
		if err != nil {
			failure := fmt.Errorf("%s: %w", id, err)
			log.Print(failure)
			failures = append(failures, failure)
			continue
		}
		log.Printf("Saved %s", target)
	}
	return errors.Join(failures...)
}

func main() {
	model := flag.String("model", "gpt-6.1-terra", "OpenAI model supporting Structured Outputs")
	rawDir := flag.String("raw", "text/raw", "source directory")
	parsedDir := flag.String("parsed", "text/parsed", "output directory")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	a := annotator{client: &http.Client{Timeout: 10 * time.Minute}, endpoint: "https://api.openai.com/v1/responses", key: os.Getenv("OPENAI_API_KEY"), model: *model}
	if err := run(ctx, *rawDir, *parsedDir, a); err != nil {
		log.Fatal(err)
	}
}
