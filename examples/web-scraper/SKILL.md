---
name: web-scraper
description: Scrape structured data from web pages into clean, typed JSON records with polite rate limiting.
license: MIT
keywords: [scraping, html, extraction, http]
---

# web-scraper

A skill pack for extracting structured data from HTML pages. It pairs a small,
dependency-light Python helper with a selector cheat-sheet so an agent can turn
a URL plus a set of CSS selectors into clean JSON.

## When to use

- The user wants data pulled off a public web page (tables, listings, article
  metadata) as structured JSON.
- The page is server-rendered HTML (no headless browser required).

## Files

- `scripts/scrape.py` — fetch a URL and extract fields by CSS selector.
- `references/selectors.md` — a quick CSS-selector reference for common patterns.

## Usage

```bash
python scripts/scrape.py https://example.com/products \
  --field 'title=h1.product-title' \
  --field 'price=span.price'
```

Output is a single JSON object printed to stdout. Be a good citizen: honor
`robots.txt` and keep request rates low.
