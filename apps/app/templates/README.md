# Dashboard templates

One JSON file per template. A template names its placeholders; before creating a
dashboard the user maps each one to their own event (or account type). Every
`{{key}}` in a tile's name or definition is replaced with the chosen value.

- `placeholders[].kind`: `event` or `account_type`
- `tiles[]`: `{ "type": "heading" | "text", "text": "…" }` or
  `{ "type": "insight", "w": 1 | 2 | 3, "insight": { "name", "kind", "def" } }`
- `kind` is `trends`, `funnels` or `retention`; `def` holds the same settings the
  Insights page saves (anything left out takes the page's default).

Add a file, open a pull request, and it shows up in the template picker.
