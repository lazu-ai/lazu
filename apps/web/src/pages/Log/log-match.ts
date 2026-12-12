/* The search box's matcher. The server decides which rows a typed pattern
 * keeps (internal/model/log_match.go); the console uses the same tiers to
 * rank suggestions and to bold the letters that matched. Both are checked
 * against internal/model/testdata/log_match_cases.json. */

const KEEP = /[a-z0-9一-鿿]/;
const WORD_CHAR = /[a-z0-9]/;

const normalize = (value: string) =>
  [...value.toLowerCase()].filter((ch) => KEEP.test(ch)).join('');

const words = (value: string) =>
  value
    .toLowerCase()
    .split(/[^a-z0-9一-鿿]+/)
    .filter(Boolean);

const queryParts = (query: string) =>
  query.split(/\s+/).map(normalize).filter(Boolean);

function scoreOne(part: string, candidate: string) {
  const nc = normalize(candidate);
  if (nc === part) return 100;
  if (nc.startsWith(part)) return 90;
  const ws = words(candidate);
  if (ws.some((w) => w.startsWith(part))) return 80;
  if (nc.includes(part)) return 70;
  if ([...part].length < 2) return 0;
  const initials = ws.map((w) => w[0]).join('');
  const alpha = ws
    .filter((w) => /^[a-z]/.test(w))
    .map((w) => w[0])
    .join('');
  return initials.includes(part) || alpha.includes(part) ? 60 : 0;
}

/** 0 when candidate does not match; higher is better. Every word of a
 *  multi-word query must match. */
export function logMatchScore(query: string, candidate: string) {
  const parts = queryParts(query);
  if (!parts.length) return 0;
  let total = 0;
  for (const part of parts) {
    const value = scoreOne(part, candidate);
    if (!value) return 0;
    total += value;
  }
  return Math.trunc(total / parts.length);
}

export type MatchSegment = { text: string; hit: boolean };

/** candidate split into runs, with the letters the query matched marked. */
export function logMatchSegments(
  query: string,
  candidate: string,
): MatchSegment[] {
  const lower = candidate.toLowerCase();
  const kept: number[] = [];
  let flat = '';
  for (let i = 0; i < lower.length; i += 1) {
    if (KEEP.test(lower[i])) {
      kept.push(i);
      flat += lower[i];
    }
  }
  const starts: number[] = [];
  for (let i = 0; i < lower.length; i += 1) {
    if (WORD_CHAR.test(lower[i]) && (i === 0 || !WORD_CHAR.test(lower[i - 1])))
      starts.push(i);
  }
  const hits = new Set<number>();
  for (const part of queryParts(query)) {
    const at = flat.indexOf(part);
    if (at >= 0) {
      for (let j = at; j < at + part.length; j += 1) hits.add(kept[j]);
      continue;
    }
    for (const list of [starts, starts.filter((i) => /[a-z]/.test(lower[i]))]) {
      const m = list
        .map((i) => lower[i])
        .join('')
        .indexOf(part);
      if (m >= 0) {
        for (let j = m; j < m + part.length; j += 1) hits.add(list[j]);
        break;
      }
    }
  }
  const out: MatchSegment[] = [];
  for (let i = 0; i < candidate.length; i += 1) {
    const hit = hits.has(i);
    const last = out[out.length - 1];
    if (last && last.hit === hit) last.text += candidate[i];
    else out.push({ text: candidate[i], hit });
  }
  return out;
}
