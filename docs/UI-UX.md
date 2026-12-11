# Dashboard UI/UX brief

## Direction
Original design: “Relay Control Room” — restrained graphite operations console, indigo focus, mint success, amber retry, red failure. No third-party template; avoid template licensing/branding and align dense operational data to GoRelay workflows. Prototype in `web/prototype.html` is static and clearly labeled; it demonstrates hierarchy only, not live metrics/actions.

## Information architecture
- Overview: event volume, success/failure, queued count, recent deliveries; all counts must come from API, never fabricated in production.
- Endpoints: destination, enabled/paused, latest status, actions; secret shown only on creation/rotation.
- Events: searchable/filterable event and delivery table.
- Delivery detail: event metadata, stable delivery ID, state, attempt timeline, sanitized response/error, replay action only when dead-lettered.
- Settings: API key management and receiver signature instructions.

## Primary journey
Create endpoint → copy displayed-once signing secret → submit event/API docs → observe queued/success/retry state → open attempt timeline → repair receiver → confirm replay → observe same tracked delivery ID and replay audit.

## Interaction states
Every view has loading, empty, error/retry, and populated states. Replay requires confirmation and explains duplicate possibility. Mutations show progress and outcome; backend authorization is authoritative. Filter chips and pagination retain query state. Error content is sanitized and truncation indicated.

## Visual/accessibility system
- Desktop: fixed compact sidebar, fluid content, max-width tables; mobile: collapsible navigation and stacked cards.
- Semantic headings/tables/forms, explicit labels, keyboard-accessible controls, visible focus, contrast AA, status text beyond color, reduced-motion support.
- Keep secrets and payloads masked by default; copy actions show only newly created value. Never place secrets in URLs or browser storage.
- Prototype data is illustrative, not runtime evidence. Build UI against same-origin authenticated API; hide unsupported actions.
