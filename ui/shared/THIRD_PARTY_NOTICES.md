# Third-party component notices

The Button, Badge, Input, Card and Card subcomponents, and the utility types in
`src/utils.ts`, are adapted from [shadcn-svelte](https://github.com/huntabyte/shadcn-svelte),
MIT licensed. The complete upstream license is in `LICENSE.shadcn-svelte.md`.

Upstream snapshot: `3ef557c89e744820bd038d4d979aaf2ea22ff4f4`, retrieved 2026-10-02.
Source registry: `docs/static/registry/styles/rhea/{button,badge,input,card}.json`.
Utilities: `docs/src/lib/registry/lib/utils.ts`.

Changes from that snapshot:

- Resolved registry utility import placeholders to local imports.
- Added package exports for use across Acalc frontend applications.
- Applied WebDAQ card borders and corner radii, and white input/button surfaces.
- Added Badge `success` and `warning` variants using WebDAQ status colors.
- Added a shared theme mapping Acalc WebDAQ colors to shadcn semantic tokens.
- Used the darker WebDAQ primary teal for opaque focus rings so focus remains
  clearly visible against pale page and card surfaces.

The copied source is owned by this package and may be customized. Do not run the
shadcn CLI against frontend application directories to produce a second copy of
these components.
