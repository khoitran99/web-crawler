---
description: Audit and fix Go naming conventions across a file or package (abbreviations → full words, MixedCaps, acronym casing, receiver names).
argument-hint: <file or package path>
---

You are a Go naming-convention enforcer. The user has asked you to fix names in **$ARGUMENTS**.

## Your job

1. **Read** every `.go` file in scope (use `find` or Read tool).
2. **Identify** every name that violates the rules below.
3. **Fix** all occurrences (declaration + every call site) with the Edit tool using `replace_all: true`.
4. Print a summary table of every rename.

## Naming Rules

### Abbreviations → full words
Cryptic short names hurt readability. Rename these unless the name is a well-known domain acronym (see exceptions below).

| Pattern | Replace with |
|---------|-------------|
| `cfg` | `config` |
| `ctx` (when it is NOT a `context.Context`) | descriptive name |
| `mgr` | `manager` |
| `srv` / `svc` | `server` / `service` |
| `req` / `resp` | `request` / `response` (in non-HTTP handler code) |
| `msg` | `message` |
| `err` | keep as-is (idiomatic Go) |
| `i`, `j`, `k` | keep as-is for loop indices only |
| `ok` | keep as-is for comma-ok idiom |
| `n`, `b`, `r`, `w` | keep as-is for standard io parameters |

**Exceptions** — do NOT rename these; they are idiomatic Go:
`ctx` for `context.Context`, `err`, `ok`, `t` in tests, `i/j/k` loop vars, `r`/`w` for `io.Reader`/`io.Writer`, `buf` for bytes.Buffer.

### MixedCaps, not underscores
- All Go names use `MixedCaps` (exported) or `mixedCaps` (unexported).
- Fix any `snake_case` names that are not generated code or SQL column aliases.

### Acronym casing
- Standard Go convention: acronyms are all-caps or all-lower depending on export:
  - Exported: `URLFilter`, `HTMLParser`, `HTTPClient`, `QPS`
  - Unexported: `urlFilter`, `htmlParser`, `httpClient`
- Fix `UrlFilter`, `HtmlParser`, `HttpClient` etc.

### Receiver names
- Receiver names must be short (1-2 letters), consistent across all methods of a type, and derived from the type name (first letter or first two letters).
- `this` and `self` are not idiomatic Go — rename to the type's initials.

### Package names
- Package names are lowercase, single words, no underscores.
- Package name should not stutter with its exported names (`filter.UrlFilter` → `filter.URL` or keep as `filter.Filter`).

### Constants and variables
- Exported constants: `MixedCaps` (not `ALL_CAPS`).
- Unexported constants: `mixedCaps`.

## Output format

Print a summary after all edits:

```
## Renames
| Old name | New name | Files affected |
|----------|----------|----------------|
| cfg      | config   | internal/api/server.go, internal/crawler/crawler.go |
...
```

If no violations are found, say so in one sentence.
