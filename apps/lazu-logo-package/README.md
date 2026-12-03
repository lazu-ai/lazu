# Lazu · K2 Logo Package

Version 4.0 · 2026-12-03

This download package mirrors the locked Lazu K2 Matrix & IC3 Icon system in
`brand/assets/logo/`. The generator updates the canonical assets, Web, Docs,
and this package together; files in this directory are not a separate source
of truth.

## Contents

```text
lazu-logo-package/
├── svg/
│   ├── lazu-icon-{graphite,paper}.svg
│   ├── lazu-app-icon-{graphite,paper}.svg
│   ├── lazu-primary-{graphite,paper}.svg
│   ├── lazu-docs-{graphite,paper}.svg
│   ├── lazu-stacked-{graphite,paper}.svg
│   ├── lazu-wordmark-{graphite,paper}.svg
│   ├── lazu-apple-touch-icon.svg
│   └── favicon.svg
└── png/
    ├── lazu-{graphite,paper}-{16..1024}.png
    ├── apple-touch-icon.png
    ├── lazu-primary-{graphite,paper}-1280w.png
    ├── lazu-stacked-{graphite,paper}-512w.png
    ├── lazu-og-1200x630.png
    └── favicon.ico
```

## Use rules

- Use **Graphite** (`#111111 / #3D3D3D / #B2B2B2`) on light backgrounds and
  **Paper** (`#EDEDED / #C2C2C7 / #505056`) on dark backgrounds.
- Use frameless `favicon.svg` for browser tabs (automatically adapts via
  `prefers-color-scheme`) and paired inverse tiles (`lazu-graphite-*.png` dark
  `#0A0A0B` / `lazu-paper-*.png` light `#FFFFFF`) for app icons and social
  avatars (64% safe zone for circular/squircle crops).
- Use **Primary** for horizontal brand positions, **Docs** (`Lazu / Docs`) for
  documentation headers, **Stacked** for square placements, and **Wordmark**
  only when the K2 matrix is already visible nearby.
- Do not stretch, round the sharp 90° blocks, rotate, recolor with chromatic
  hues, add shadows/gradients, or alter the 7-block K2 geometry.

Full rules: `brand/BRAND.md`.

## Regenerating

From the repository root:

```bash
python3 brand/assets/logo/extract-wordmark.py
node brand/assets/logo/generate-assets.mjs
```

The command requires `rsvg-convert` and ImageMagick 7's `magick` executable.
Do not edit generated SVG, PNG, or ICO files by hand.
