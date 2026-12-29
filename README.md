# Annotated Reading

A lightweight German reader using authentic prose with offline English annotations.
The server and browser make no runtime AI calls. Go's standard library is the only dependency.

Run commands from the repository root.

## Reading

```sh
go run ./cmd/server
```

Open `http://localhost:8080` for the library. Each title links to `/texts/{id}`.
The listing endpoint reads the catalog from disk on each request; reader and
content requests check only the requested work directory. Refresh the library page to see newly added works; no server restart is needed.

## Annotating texts

Put UTF-8 German `.txt` files and companion `{id}.metadata.json` files in
`text/raw/`. A filename such as `der-susse-brei.txt` becomes the work ID
`der-susse-brei`. The companion file is the source of truth for provenance.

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
├── raw/
│   ├── {id}.txt
│   └── {id}.metadata.json # Canonical title, author, and source provenance
└── parsed/{id}/
    ├── metadata.json    # Title, author, and source provenance
    └── content.json     # Ordered annotation array
```

Drafts belong outside `text/parsed`, for example `text/.staging/{id}`, so the
server does not discover incomplete works. Existing works are preserved unless
you request a repair or replacement.

Each raw `{id}.metadata.json` uses a flat format:

```json
{
    "title": "Story title",
    "author": "Author name",
    "source": "https://example.org/the-exact-text",
    "rights": "Basis for redistribution, with a supporting link"
}
```

Only `title` is required. Omit unavailable `author`, `source`, and `rights` fields
rather than inserting `"unknown"`. Use `rights` for any relevant edition,
modification, license, attribution, or geographic details. These notes document
what is established; validation does not determine legal permission.

The two Grimm stories match the prose on Grimmstories.com apart from paragraph
layout. Their source links record those matching versions, not proof of the
original copying location. Rights notes distinguish the public-domain 1857
Grimm texts from the unestablished license/provenance of the particular modern
transcriptions. See the linked historical editions in their metadata. No reliable
original source or authorship was established for the sundial saying or the test
sentence, so their unavailable fields are omitted. Research did not change prose
or annotations.

The annotation skill starts new drafts using:

```sh
go run ./cmd/prepare WORK_ID
```

This requires the source `.txt` and companion metadata file, then copies the
metadata verbatim into `text/.staging/WORK_ID/metadata.json`. It does not generate
annotations or overwrite existing drafts. The skill writes only `content.json`,
runs validation, and fixes annotation errors before moving the completed work
into `text/parsed`. `-raw` and `-staging` can override the preparation directories.

To correct provenance later, edit the raw companion file first, then copy it to
the existing work's parsed `metadata.json`. Validation compares field values,
so changes in JSON formatting do not count as metadata drift.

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

- A nonempty title. Author, source, and rights are optional strings.
- Parsed metadata matching the raw companion metadata.
- At least one annotation entry.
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
