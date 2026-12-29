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

Set your OpenAI API key in the environment, then run:

```sh
export OPENAI_API_KEY='your-api-key'
go run ./cmd/annotate
```

This sends each unprocessed source text to OpenAI and incurs API usage charges.
The command uses the Responses API with Structured Outputs and disables response
storage (`store: false`). It processes files sequentially, with one request per
work and a ten-minute timeout per request. It does not automatically retry.

The default model is `gpt-6.1-terra`. You can select another model supporting
Structured Outputs or use different input/output directories:

```sh
go run ./cmd/annotate -model gpt-6.1-terra -raw text/raw -parsed text/parsed
```

Existing output paths are skipped without an API call. To regenerate a work,
move its parsed directory aside first. Failures are logged, processing continues
with other files, and the command exits unsuccessfully if any work failed.
Ctrl-C cancels the current request and stops processing.

Successful output is:

```text
text/parsed/{id}/
├── metadata.json    # {"title": "Original-language title"}
└── content.json     # Ordered annotation array
```

The annotation prompt is in `cmd/annotate/prompt.txt`. The model returns a title
and entries in a schema-constrained envelope; the command writes the title and
annotation array into their separate files. Optional null fields from the API
are omitted in the saved entries.

Local validation requires:

- A nonempty title and at least one entry.
- Nonempty entry text whose concatenation reproduces the source exactly,
  including punctuation, whitespace, Unicode, and the final newline.
- Nonempty dictionary forms and English contextual meanings on primary entries.
- Negative integer references pointing directly backward to primary entries,
  without chains or dictionary/meaning fields on reference entries.

Refusals, incomplete responses, malformed output, and validation failures leave
no parsed work behind. Files are staged beside `text/parsed`, then the completed
directory is renamed into place. Temporary output is removed on ordinary errors
or cancellation. An abrupt termination can leave a `.annotate-*` staging folder
beside the parsed directory; the reader and annotation command ignore it.

Validation checks structure and exact source preservation, not linguistic
accuracy. Review generated annotations while reading. Each work must fit in one
model request and its output limit (32,768 tokens); longer works may fail and
need a future chunking implementation.

## Checks

```sh
go test ./...
go vet ./...
```

Tests use a local fake OpenAI API and do not require a key or make paid requests.

API references: [Responses API quickstart](https://developers.openai.com/api/docs/quickstart)
and [Structured Outputs](https://developers.openai.com/api/docs/guides/structured-outputs).
