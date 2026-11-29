# Color system — G2

**Status: LOCKED (2026-11-29)** — follows the **G2** decision in [BRAND.md](../BRAND.md).

This is the single shared palette for Console, public web and Docs. Pages do not invent private color values or route-scoped palettes.

## Semantic rules

1. **Pure-white light ground, pure-obsidian dark ground & two-tier borders.**
   - **Light:** Pure white (`#FFFFFF`) forms the primary canvas for both public web and console; the console sidebar is whisper-light `#FAFAFA` separated by a single `1px #E5E7EB` hairline. Cards sit white-on-white (`#FFFFFF`) with light hairlines and generous breathing space — no gradients, no ambient glow, no `backdrop-filter` on opaque surfaces. Public architectural blueprint pages may optionally render a faint `1px #E4E4E7` grid with `+` crosshair anchors, and embed high-contrast obsidian (`#090A0D` / `#000000`) interactive modules (code workbenches, media stages, proof panels).
   - **Dark (1:1 isomorphic):** Pure obsidian black (`#000000`) forms the main ground, `#050608` the sidebar, `#08090C` elevated cards, and `#111318` overlays/dialogs, with crisp `rgba(255, 255, 255, 0.10)` hairlines (strong focus `0.22–0.28`), `#FFFFFF` primary ink and `#A1A1AA` secondary text.
   - **Two-tier border discipline:** 90% of cards, tables, and controls use a light hairline (`#E5E7EB` light / `rgba(255, 255, 255, 0.10)` dark); at most 10% (currently selected card, active input focus, or primary focal frame) use a crisp strong border (`#111111` light / `rgba(255, 255, 255, 0.28)` dark). Never outline every card on a page in solid black.
2. **Ink primary buttons & emerald-teal evidence.**
   - Primary buttons are pure ink (`#090A0D` / `#111111` light; inverted `#FFFFFF` fill with `#000000` ink dark), in every scope.
   - Evidence, focus, active tabs, cache-hit badges and primary charts use vibrant emerald-teal (`#0D9488` / `#00B686` light; `#2DD4BF` / `#14B8A6` dark); teal is never a primary button fill and never a large full-bleed background wash.
   - Budget and quota bars stay monochrome ink, matching the figures beside them.
3. **Selection & zero accent stripes (IRON RULE).**
   - Selection uses background, weight and foreground — never rails, brackets, or arrows. The current navigation item uses a neutral/subtle tint with bold ink or teal foreground.
   - **No accent stripes, anywhere:** a card, row, panel, callout or quote is never marked by a coloured bar down one edge (`border-left: 3px`, `box-shadow: inset 3px 0 0`, a `::before` bar). This covers status as well as selection. State is shown by a badge or text, by the item's place in the list (its own group), by a status column, or by a neutral tint of the whole row. Hairline borders on every side and 1px dividers between columns are not stripes. `apps/web` runs `brand:check`, which rejects the common forms.
4. **Charts.** Charts use emerald-teal (`#0D9488` / `#00B686` light; `#2DD4BF` dark) for the primary measure (daily usage bars, spend/request sparklines) and neutral auxiliary series (`#E5E7EB` / `#A1A1AA`). Only failure/error rates use danger red (`#DC2626` / `#F87171`).
5. **Status semantics.** Success, warning and danger communicate status, always accompanied by text or shape — never colour alone.
6. **Surfaces, borders and overlays** use semantic tokens. Shadows express real elevation (`0 1px 2px rgba(0, 0, 0, 0.03)` subtle card lift, real shadow on dialogs).
7. **Feedback** follows [feedback-system.md](feedback-system.md); empty, error and loading surfaces follow [paper-states.md](paper-states.md).

## Value authority

Machine-readable tokens live in [colors.css](../tokens/colors.css), [data-viz.css](../tokens/data-viz.css), and [ui.css](../tokens/ui.css). During Phase-1 rollout before `brand:sync` completes, G2 values in this file and [BRAND.md](../BRAND.md) are the target specification.
