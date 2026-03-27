# HTML2Elementor (starter)

Small Go CLI that crawls a website and extracts only one element by **ID selector** from each page.

## What it does

- Starts from a URL (`-url`)
- Crawls internal links on the same domain
- Extracts the HTML **inside** your target ID (`-selector`, e.g. `#content`)
- Writes results to JSON (`-out`)

## Install / Run

```bash
go mod tidy
go run . \
  -url "https://example.com" \
  -selector "#content" \
  -menu-selector "#nav" \
  -max-pages 200 \
  -out "output/pages.json" \
  -elementor-dir "output/elementor-templates" \
  -elementor-zip "output/elementor-templates.zip"
```

## CLI options

- `-url`: required start URL
- `-selector`: required ID selector (`#content` or `content`)
- `-menu-selector`: optional ID selector for the menu/nav container (used to seed crawl)
- `-max-pages`: optional maximum pages to crawl (default `100`)
- `-out`: optional output JSON path (default `output/pages.json`)
- `-elementor-dir`: optional export directory for Elementor template JSON files
- `-elementor-zip`: optional ZIP output path for exported Elementor template files (requires `-elementor-dir`)
- `-timeout`: optional HTTP timeout per request in seconds (default `15`)

## Output format

The output file contains:

- crawl metadata
- extracted menu items (if `-menu-selector` is provided)
- each matched page with:
  - `url`
  - `title`
  - `selector_id`
  - `content_html`

If `-elementor-dir` is set, it also writes one Elementor template `.json` per matched page.
If `-elementor-zip` is set, all exported Elementor templates are additionally bundled into one ZIP.

Elementor export now maps extracted HTML to plain widgets where possible:
- `h1..h6` -> `heading`
- `p/div/section/article/ul/ol/table/blockquote` -> `text-editor`
- `img` -> `image`
- standalone `a` -> `button`

## Example

```bash
go run . -url "https://old-site.example" -selector "#main"
```

After run, open `output/pages.json`.

## Notes

- This is a first runnable version, intended as a migration helper.
- It currently supports **ID-based extraction only**.
- `output/pages.json` is not an Elementor import file; use `-elementor-dir` for Elementor templates.
- Next useful steps:
  - export CSV for WP All Import
  - download and relink media assets
  - map extracted pages to WordPress slugs/templates
