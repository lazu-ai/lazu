# Product component contracts

**Status: LOCKED (G2 · 2026-11-29)**
**Production implementation:** `apps/web/src/components/ui/`

This file defines the behavior, motion, and appearance required of Lazu's shared product components. Page code composes the production implementation; it must not fork a private button, field, status, table, or overlay language.

## Core contracts

| Primitive               | Visual contract                                                                                                                    | Interaction and accessibility contract                                                                                             |
| ----------------------- | ---------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| Button                  | `6px` control radius (`4px–6px` on public web); one ink/paper primary per task region; white secondary with `#E5E7EB` hairline; ghost only in dense tools | `focus-visible` evidence-color ring; disabled and loading are distinct; loading exposes `aria-busy`                                |
| Field                   | `6px` control radius; white surface (`#08090C` dark); muted placeholder; active focus uses strong border; error uses danger border + adjacent explanation | Every control has a programmatic label; invalid controls expose `aria-invalid`; errors are not color-only                          |
| Badge / status          | `4px–5px` crisp badge radius; pills only for compact filters and short state labels                                                | Healthy circle, degraded diamond, down cross; visible text accompanies operational status                                          |
| Table                   | `12px 16px` row padding (`13px` values, `12px` labels); 11.5px uppercase muted header; `1px` hairline rows; subtle hover tint      | Header semantics remain native; row actions remain keyboard reachable; narrow layouts use readable cards or horizontal scroll      |
| Tabs                    | `2px` underline for peer page views; neutral segmented box (`6px` radius) for 2–4 filters or display modes                         | Arrow-key behavior comes from the shared primitive; active state is not color-only                                                 |
| Overlay                 | `10px` radius; semantic scrim; shadow only for real elevation; centered dialog (bottom full-screen sheet `< 768px`)                | Popover for quick choice; centered editing/confirmation dialogs; inline read-only details; **zero side drawers**; focus trapped and restored |
| Empty / error / loading | Follow [paper-states.md](paper-states.md); no decorative framing for frequent states; title, cause and recovery action when needed | Real progress when measurable; skeleton for route loading; reduced-motion keeps essential feedback only                            |

## Motion & typography invariants

- **Direct ease:** interactive transitions stay within `120–180ms` (spatial layout changes capped at `240ms`), zero bounce or spring overshoot; respect `prefers-reduced-motion`.
- **Tabular figures:** all KPI counts, money amounts, rates, latencies and table numbers use `font-variant-numeric: tabular-nums` so values never jitter on update.
- **Silent scroll:** global rule in `brand/tokens/ui.css`; components never redeclare scrollbar styles.

## State matrix

Every interactive primitive covers default, hover, focus-visible, active/selected, disabled and error where applicable, plus loading for async work. Light (`#FFFFFF`) and dark (`#000000`) mappings come solely from `brand/tokens/`; component code never hardcodes theme colors.

## Verification surfaces

- `apps/web/src/components/ui/lazu-ui.contract.test.tsx` protects semantic state behavior.
- `apps/web/scripts/check-brand-contract.mjs` prevents legacy token/font dependencies and accent stripes from returning.

Model operations follows [model-ops-ledger.md](model-ops-ledger.md): a ledger whose rows open a centred dialog.
