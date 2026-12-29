package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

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

type metadata struct {
	Title  string `json:"title"`
	Author string `json:"author,omitempty"`
	Source string `json:"source,omitempty"`
	Rights string `json:"rights,omitempty"`
}

func validateMetadata(m metadata) error {
	if strings.TrimSpace(m.Title) == "" {
		return errors.New("metadata: missing title")
	}
	for _, field := range []struct{ name, value string }{
		{"author", m.Author},
		{"source", m.Source},
		{"rights", m.Rights},
	} {
		if field.value != "" && strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("metadata: blank %s; omit unavailable fields", field.name)
		}
	}
	return nil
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
		return textMismatch(source, reconstructed.String())
	}
	return nil
}

// textMismatch reports byte positions because exact preservation is a byte-level invariant.
func textMismatch(source, actual string) error {
	i := 0
	for i < len(source) && i < len(actual) && source[i] == actual[i] {
		i++
	}
	excerpt := func(s string) string {
		start := max(0, i-24)
		end := min(len(s), i+48)
		for start > 0 && !utf8.RuneStart(s[start]) {
			start--
		}
		for end < len(s) && !utf8.RuneStart(s[end]) {
			end++
		}
		return s[start:end]
	}
	line := strings.Count(source[:i], "\n") + 1
	return fmt.Errorf("text mismatch at byte %d (source line %d; source %d bytes, annotations %d bytes): expected %q; got %q", i, line, len(source), len(actual), excerpt(source), excerpt(actual))
}

func readJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !utf8.Valid(data) {
		return fmt.Errorf("%s: invalid UTF-8", path)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("%s: trailing JSON data", path)
	}
	return nil
}

func validateWork(rawDir, parsedDir, id string) error {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
		return fmt.Errorf("invalid work ID %q", id)
	}
	source, err := os.ReadFile(filepath.Join(rawDir, id+".txt"))
	if err != nil {
		return err
	}
	if !utf8.Valid(source) || len(bytes.TrimSpace(source)) == 0 {
		return errors.New("source must be nonempty UTF-8 text")
	}
	var meta metadata
	if err := readJSON(filepath.Join(parsedDir, id, "metadata.json"), &meta); err != nil {
		return err
	}
	if err := validateMetadata(meta); err != nil {
		return err
	}
	var rawMeta metadata
	if err := readJSON(filepath.Join(rawDir, id+".metadata.json"), &rawMeta); err != nil {
		return err
	}
	if err := validateMetadata(rawMeta); err != nil {
		return fmt.Errorf("raw %w", err)
	}
	if meta != rawMeta {
		return errors.New("parsed metadata differs from raw companion metadata; copy the raw metadata to metadata.json")
	}
	var entries []entry
	if err := readJSON(filepath.Join(parsedDir, id, "content.json"), &entries); err != nil {
		return err
	}
	return validate(string(source), annotation{Title: meta.Title, Entries: entries})
}

func run(rawDir, parsedDir string, ids []string, output io.Writer) error {
	if len(ids) == 0 {
		dirs, err := os.ReadDir(parsedDir)
		if err != nil {
			return err
		}
		for _, dir := range dirs {
			if dir.IsDir() {
				ids = append(ids, dir.Name())
			}
		}
	}
	var failures []error
	for _, id := range ids {
		if err := validateWork(rawDir, parsedDir, id); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", id, err))
		} else {
			fmt.Fprintf(output, "Valid: %s\n", id)
		}
	}
	return errors.Join(failures...)
}

func main() {
	rawDir := flag.String("raw", "text/raw", "source directory")
	parsedDir := flag.String("parsed", "text/parsed", "annotation directory")
	flag.Parse()
	if err := run(*rawDir, *parsedDir, flag.Args(), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
