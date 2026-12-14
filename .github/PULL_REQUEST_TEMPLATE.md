## Summary

-

## Type

- [ ] Feature
- [ ] Fix
- [ ] Refactor
- [ ] Docs
- [ ] Chore

## Checks

- [ ] Commits are signed off (`git commit -s`, see CONTRIBUTING)
- [ ] No new `@douyinfe/semi-*` or `antd` imports
- [ ] No new `any` or `@ts-ignore`
- [ ] New UI primitives live in `apps/web/src/components/ui`
- [ ] Relevant typecheck/lint/tests were run
- [ ] What this PR deleted is listed above, or the old path it replaces is gone (AGENTS.md Principle 6)
- [ ] Vendor quirks, if any, are `internal/relay/wirepatch` entries (quirk ID: ____)
- [ ] Screenshots or notes included for UI changes

## Database performance (when queries or workers change)

- [ ] List affected reads, writes, trigger frequency, lookback and daily work.
- [ ] Compare baseline and candidate on representative PostgreSQL fixtures.
      Include median, rows and buffers, including cold or missing summaries.
- [ ] Add a regression test for the budget and verify identical results,
      scopes, late corrections and alert semantics. Explain any exception.
