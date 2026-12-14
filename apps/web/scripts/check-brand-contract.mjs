import { readdir, readFile } from 'node:fs/promises';
import { extname, join, relative, resolve } from 'node:path';
import process from 'node:process';

const root = resolve(import.meta.dirname, '..');
const sourceRoot = join(root, 'src');
const checkedExtensions = new Set(['.css', '.ts', '.tsx']);

// Glossary & localization guardrails (brand/glossary.md § 2).
// Applied to all four locale trees under src/i18n/locales/ and any generic
// extension locale files under src/extensions/*/locales/.
const glossaryRules = {
  zh: [
    { pattern: /货源/g, reason: 'use 类型 (brand/glossary.md § 1.2)' },
    { pattern: /非官方/g, reason: 'use 转售 (brand/glossary.md § 1.3)' },
    { pattern: /云厂商/g, reason: 'use 云平台 (brand/glossary.md § 1.3)' },
    {
      pattern: /模型运营/g,
      reason: 'use 模型与供应 (brand/glossary.md § 1.5)',
    },
    { pattern: /档位|选档/g, reason: 'use 线路 (brand/glossary.md § 1.1)' },
    { pattern: /库存/g, reason: 'use 观察中 (brand/glossary.md § 1.4)' },
    { pattern: /兜底/g, reason: 'use 备用 or 补测 (brand/glossary.md § 2)' },
    { pattern: /自动禁用/g, reason: 'use 自动绕过 (brand/glossary.md § 2)' },
    { pattern: /节点/g, reason: 'use 渠道 (brand/glossary.md § 1.2)' },
    {
      pattern: /熔断/g,
      reason: 'use 拦截 or 自动绕过 (brand/glossary.md § 2)',
    },
  ],
  'zh-TW': [
    { pattern: /貨源/g, reason: 'use 類型 (brand/glossary.md § 1.2)' },
    { pattern: /非官方/g, reason: 'use 轉售 (brand/glossary.md § 1.3)' },
    {
      pattern: /雲廠商|雲端廠商/g,
      reason: 'use 雲端平台 (brand/glossary.md § 1.3)',
    },
    {
      pattern: /模型營運/g,
      reason: 'use 模型與供應 (brand/glossary.md § 1.5)',
    },
    { pattern: /檔位|選檔/g, reason: 'use 線路 (brand/glossary.md § 1.1)' },
    { pattern: /庫存/g, reason: 'use 觀察中 (brand/glossary.md § 1.4)' },
    { pattern: /兜底/g, reason: 'use 備用 or 補測 (brand/glossary.md § 2)' },
    { pattern: /節點/g, reason: 'use 渠道 (brand/glossary.md § 1.2)' },
    {
      pattern: /熔斷/g,
      reason: 'use 攔截 or 自動略過 (brand/glossary.md § 2)',
    },
    {
      pattern: /默认|信息|账号|号池|云厂商|占比|并发|绕过|文檔|創建/g,
      reason: 'use Taiwan technical wording in zh-TW (brand/glossary.md § 2)',
    },
  ],
  en: [
    {
      pattern: /\b(?:Unofficial|unofficial)\b/g,
      reason: 'use Reseller (brand/glossary.md § 1.3)',
    },
    {
      pattern: /\bSelf-pool\b/gi,
      reason: 'use Account pool (brand/glossary.md § 1.3)',
    },
    {
      pattern: /\bModel Operations\b/g,
      reason: 'use Models & supply (brand/glossary.md § 1.5)',
    },
    {
      pattern: /\bUsage and logs\b/g,
      reason: 'use Usage & logs (brand/glossary.md § 1.5)',
    },
    {
      pattern: /\bGeneration tasks\b/g,
      reason: 'use Tasks (brand/glossary.md § 1.5)',
    },
    {
      pattern: /\bAPI keys\b/g,
      reason: 'use API Keys (brand/glossary.md § 1.5)',
    },
    {
      pattern: /\b(?:Inventory|Standby)\b/gi,
      reason: 'use Observing / Fallback (brand/glossary.md § 1.4)',
    },
    {
      pattern: /\b(?:Vendor|Maker)s?\b/gi,
      reason: 'use Author / Provider (brand/glossary.md § 1.1)',
    },
  ],
  ja: [
    { pattern: /上流/g, reason: 'use プロバイダー (brand/glossary.md § 1.2)' },
    { pattern: /著者/g, reason: 'use 開発元 (brand/glossary.md § 1.1)' },
    { pattern: /在庫/g, reason: 'use 検証中 (brand/glossary.md § 1.4)' },
    { pattern: /観察中/g, reason: 'use 検証中 (brand/glossary.md § 1.4)' },
    { pattern: /自建/g, reason: 'use セルフホスト (brand/glossary.md § 1.3)' },
    {
      pattern: /モデル運営|モデル運用/g,
      reason: 'use モデル・供給 (brand/glossary.md § 1.5)',
    },
    { pattern: /非公式/g, reason: 'use リセラー (brand/glossary.md § 1.3)' },
    {
      pattern: /クラウド事業者/g,
      reason: 'use クラウド (brand/glossary.md § 1.3)',
    },
    {
      pattern: /モデル稼働状況/g,
      reason: 'use モデルの状態 (brand/glossary.md § 1.5)',
    },
    {
      pattern: /ベンダー|メーカー/g,
      reason: 'use 開発元 or プロバイダー (brand/glossary.md § 1.1)',
    },
  ],
};

function localeFromPath(relativeFile) {
  const match =
    relativeFile.match(/\/(zh-TW|zh|en|ja)\.json$/) ||
    relativeFile.match(/\/errors\/(zh-TW|zh|en|ja)\/[^/]+\.json$/);
  return match ? match[1] : null;
}

function walkLocaleLeaves(node, prefix, out) {
  if (typeof node === 'string') {
    out.push([prefix, node]);
    return;
  }
  if (node && typeof node === 'object') {
    for (const [key, value] of Object.entries(node)) {
      walkLocaleLeaves(value, prefix ? `${prefix}.${key}` : key, out);
    }
  }
}

async function collectJsonFiles(directory) {
  let entries;
  try {
    entries = await readdir(directory, { withFileTypes: true });
  } catch {
    return [];
  }
  const files = await Promise.all(
    entries.map(async (entry) => {
      const path = join(directory, entry.name);
      return entry.isDirectory() ? collectJsonFiles(path) : [path];
    }),
  );
  return files.flat().filter((file) => extname(file) === '.json');
}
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
    // Lane colours draw chart lines and their legend swatches only
    // (BRAND.md § 3.4 rule 5).
    pattern: /--lazu-chart-lane-[a-z0-9-]+/g,
    reason:
      'lane colours are for lane charts and legends only (BRAND.md § 3.4 rule 5)',
    allowedFiles: new Set([
      'src/styles/brand.generated.css',
      'src/pages/Routes/lane-charts.css',
      'src/public-site/public-site.css',
    ]),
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

const localeFiles = [
  ...(await collectJsonFiles(join(sourceRoot, 'i18n', 'locales'))),
  ...(await collectJsonFiles(join(sourceRoot, 'extensions'))).filter((file) =>
    relative(root, file).replaceAll('\\', '/').includes('/locales/'),
  ),
];
for (const file of localeFiles) {
  const relativeFile = relative(root, file).replaceAll('\\', '/');
  const locale = localeFromPath(relativeFile);
  if (!locale) continue;
  const rules = glossaryRules[locale];
  if (!rules) continue;
  const parsed = JSON.parse(await readFile(file, 'utf8'));
  const leaves = [];
  walkLocaleLeaves(parsed, '', leaves);
  for (const [key, value] of leaves) {
    // Ignore interpolation tokens such as {{vendor}} or {{source}}.
    const text = value.replace(/\{\{[^}]+\}\}/g, '');
    for (const rule of rules) {
      rule.pattern.lastIndex = 0;
      const match = rule.pattern.exec(text);
      if (match) {
        violations.push(
          `${relativeFile}#${key}: "${match[0]}" (${rule.reason})`,
        );
      }
    }
  }
}

if (violations.length > 0) {
  console.error('Brand contract violations:\n' + violations.join('\n'));
  process.exit(1);
}

console.log('Brand contract check passed.');
