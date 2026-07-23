# CSS selector quick reference

`scripts/scrape.py` understands three shapes:

| Selector | Matches |
|---|---|
| `h1` | the first `<h1>` element's text |
| `span.price` | `<span class="price">` (class-scoped) |
| `#total` | the element with `id="total"` |

## Common patterns

- Product title: `h1.product-title`
- Price: `span.price` or `.price`
- Table cell by class: `td.value`

Keep selectors specific enough to survive minor markup changes, but avoid
brittle positional chains. Prefer stable class names and ids.
