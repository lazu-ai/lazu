import { readdir, readFile } from 'node:fs/promises';
import { extname, join, relative, resolve } from 'node:path';
import process from 'node:process';

const root = resolve(import.meta.dirname, '..');
const sourceRoot = join(root, 'src');
const checkedExtensions = new Set(['.css', '.ts', '.tsx']);
const forbidden = [
  {
    pattern: /@radix-ui\/|from\s+['"]radix-ui['"]/g,
    reason: 'Radix is not an accepted primitive foundation for apps/web',
  },
  {
    pattern: /\basChild\b/g,
    reason: 'use the Base UI render composition contract',
  },
  {
    pattern: /--radix-|data-radix-/g,
    reason: 'Radix CSS and DOM coupling is not part of the Lazu UI contract',
  },
  {
    pattern: /ui-v2/g,
    reason:
      'the versioned UI namespace is retired; use Lazu UI from components/ui',
  },
  {
    pattern: /--semi-[\w-]+/g,
    reason: 'Semi CSS variables are not part of the Brand contract',
  },
  {
    // A coloured bar down one edge of a card, row, panel, callout or quote.
    // 1px dividers are fine; anything 2px or wider on a single side is not.
    pattern:
      /border-(?:left|right|inline-start|inline-end)(?:-width)?\s*:\s*[2-9]px|border(?:Left|Right|InlineStart|InlineEnd)\s*:\s*['"`][2-9]px|inset\s+-?[2-9]px\s+0(?:px)?\s+0/g,
    reason:
      'accent stripes are not part of the Brand contract (BRAND.md § 3 rule 3)',
  },
  {
    pattern: /(?:Inter Tight|JetBrains Mono)/g,
    reason: 'use --lazu-font-sans or --lazu-font-mono',
    // fonts.css registers the assets; brand.generated.css is generated from
    // canonical Brand tokens that select the landing-specific font families.
    allowedFiles: new Set([
      'src/styles/brand.generated.css',
      'src/styles/fonts.css',
    ]),
  },
];

// Bare 100vh uses that predate the mobile viewport rule, counted per file.
// A file may lose them but never gain one (BRAND.md § 4 Mobile invariants);
// lower a count when a use goes.
const legacy100vhCounts = new Map([
  ['src/components/announcements/whats-new-dialog.css', 1],
  ['src/components/ui/project-primitives.css', 1],
  ['src/index.css', 6],
  ['src/pages/Console/Ops/ops.css', 1],
  ['src/pages/Home/home-modern.css', 3],
  ['src/public-site/public-site.css', 1],
  ['src/styles/shell.css', 5],
  ['src/styles/ui.css', 3],
]);

async function collectFiles(directory) {
  const entries = await readdir(directory, { withFileTypes: true });
  const files = await Promise.all(
    entries.map(async (entry) => {
      const path = join(directory, entry.name);
      return entry.isDirectory() ? collectFiles(path) : [path];
    }),
  );
  return files.flat().filter((file) => checkedExtensions.has(extname(file)));
}

const violations = [];
const indexHtml = await readFile(join(root, 'index.html'), 'utf8');
if (!/name=["']viewport["'][^>]*viewport-fit=cover/i.test(indexHtml)) {
  violations.push(
    'index.html: viewport meta must include viewport-fit=cover so env(safe-area-inset-*) works on iOS (BRAND.md § 4 Mobile invariants)',
  );
}

const files = [...(await collectFiles(sourceRoot)), join(root, 'package.json')];
for (const file of files) {
  const source = await readFile(file, 'utf8');
  // path.relative() follows the host platform, while the allow-list is stored
  // with repository-style POSIX separators. Normalize before matching so the
  // Brand contract behaves identically on Windows, macOS, and Linux.
  const relativeFile = relative(root, file).replaceAll('\\', '/');
  if (
    relativeFile.startsWith('src/') &&
    !relativeFile.startsWith('src/components/ui/') &&
    source.includes('@base-ui/react')
  ) {
    const line = source
      .slice(0, source.indexOf('@base-ui/react'))
      .split('\n').length;
    violations.push(
      `${relativeFile}:${line}: @base-ui/react (Base UI imports belong in components/ui)`,
    );
  }
  if (relativeFile.endsWith('.css')) {
    const stripped = source.replace(/\/\*[\s\S]*?\*\//g, (block) =>
      block.replace(/[^\n]/g, ' '),
    );
    const uses = [...stripped.matchAll(/\b100vh\b/g)];
    const allowed = legacy100vhCounts.get(relativeFile) ?? 0;
    if (uses.length > allowed) {
      for (const match of uses) {
        const line = stripped.slice(0, match.index).split('\n').length;
        violations.push(
          `${relativeFile}:${line}: 100vh (${uses.length} in this file, ${allowed} allowed; use 100dvh for shells/sheets or 100svh for heroes; BRAND.md § 4 Mobile invariants)`,
        );
      }
    }
  }
  if (relativeFile.endsWith('.tsx')) {
    for (const match of source.matchAll(/<video\b[^>]*>/g)) {
      if (!/\bplaysInline\b/.test(match[0])) {
        const line = source.slice(0, match.index).split('\n').length;
        violations.push(
          `${relativeFile}:${line}: <video> without playsInline (iOS forces fullscreen playback; BRAND.md § 4 Mobile invariants)`,
        );
      }
    }
  }
  for (const rule of forbidden) {
    if (rule.allowedFiles?.has(relativeFile)) continue;
    for (const match of source.matchAll(rule.pattern)) {
      const line = source.slice(0, match.index).split('\n').length;
      violations.push(`${relativeFile}:${line}: ${match[0]} (${rule.reason})`);
    }
  }
}

if (violations.length > 0) {
  console.error('Brand contract violations:\n' + violations.join('\n'));
  process.exit(1);
}

console.log('Brand contract check passed.');
