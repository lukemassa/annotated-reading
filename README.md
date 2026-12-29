# Annotated Reading

A lightweight German reader using authentic prose with offline English annotations.
The server and browser make no runtime AI calls. Go's standard library is the only dependency.

Run commands from the repository root.

## Reading

```sh
go run ./cmd/server
```

Open `http://localhost:8080` for the library. Each title links to `/texts/{id}`.
The server loads the library on startup; restart it after adding works.

## Annotating texts

Put UTF-8 German `.txt` files in `text/raw/`. A filename such as
`der-susse-brei.txt` becomes the work ID `der-susse-brei`.

Ask Codex to use the project skill, for example:

```text
Use $annotate-text to annotate text/raw/die-sterntaler.txt.
```

The skill lives in [.agents/skills/annotate-text/SKILL.md](.agents/skills/annotate-text/SKILL.md).
If it is not yet visible in an existing chat's skill list, reference that file
explicitly. Codex creates annotations directly, validates them locally, and
repairs errors before moving the completed work into the library. The old API
annotation command has been removed; no OpenAI API key is needed.

```text
text/
├── raw/{id}.txt
└── parsed/{id}/
    ├── metadata.json    # {"title": "Original-language title"}
    └── content.json     # Ordered annotation array
```

Drafts belong outside `text/parsed`, for example `text/.staging/{id}`, so the
server does not discover incomplete works. Existing works are preserved unless
you request a repair or replacement.

## Validating annotations

Validate all existing parsed works, or select one or more IDs:

```sh
go run ./cmd/validate
go run ./cmd/validate der-susse-brei
go run ./cmd/validate -parsed text/.staging die-sterntaler
```

The command reads files without modifying them, reports valid works, and exits
unsuccessfully if any checked work fails. With no IDs it checks directories under
`text/parsed`; raw texts without annotations are not errors. Use `-raw` and
`-parsed` to override the source and annotation directories.

Validation requires:

- A nonempty title and at least one entry.
- Nonempty entry text whose concatenation reproduces the source exactly,
  including punctuation, whitespace, Unicode, and the final newline.
- Nonempty dictionary forms and English contextual meanings on primary entries.
- Negative integer references pointing directly backward to primary entries,
  without chains or dictionary/meaning fields on reference entries.
- Valid UTF-8, valid JSON, and no unknown JSON fields or trailing JSON values.

Text mismatch errors report the first differing byte (zero-based), source line
(one-based), lengths, and surrounding expected/actual text. Escaped newlines make
whitespace differences visible. Validation checks structure and exact source
preservation, not linguistic accuracy; review generated annotations while reading.

## Checks

```sh
go test ./...
go vet ./...
```

Tests are local and do not require network access or API credentials.
