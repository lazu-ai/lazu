// Build-time generator for static SEO assets shipped from /public:
//   - robots.txt          (with explicit AI-crawler allowlist)
//   - llms.txt            (LLM-friendly site overview)
//   - llms-full.txt       (extended LLM context, full home copy)
//   - sitemap.xml         (canonical URL list for search engines)
//
// English is unprefixed; zh, zh-TW and ja have crawlable URL prefixes. The
// route helpers below generate canonical, alternate and markdown siblings
// from that single locale map.

import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { format } from 'prettier';
import {
  allPublicRoutes,
  env,
  localizedPath,
  marketingLocales,
  paths,
  publicRoutes,
  readMarketingContent,
  xmlEscape,
} from './marketing-utils.mjs';
import { loadBuildExtensions } from './extensions.mjs';

mkdirSync(paths.publicDir, { recursive: true });

const buildExtensions = await loadBuildExtensions(
  path.resolve(import.meta.dirname, '..'),
);
const siteHost = new URL(env.siteOrigin).host;
const marketing = readMarketingContent();
const brandName = marketing.brand.name;
const landing = marketing.landing;
const faq = marketing.faq;
// Docs routes put every locale but English under its own prefix.
const integrationDocURL = (slug, locale) =>
  `${env.docsOrigin}${locale === 'en' ? '' : `/${locale}`}/integrations/${slug}`;

const lede = landing.hero.lede;
// The page sets the headline on two lines purely for presentation; every
// generated text surface carries the whole sentence.
const fullHeadline = (hero) => `${hero.headline}${hero.headlineEm || ''}`;
// A works-with entry links to its docs guide when it has one.
const toolLine = (item, locale) =>
  `${item.slug ? `[${item.name}](${integrationDocURL(item.slug, locale)})` : item.name} (${item.badge})`;
// The home page's comparison table, as Markdown.
const compareTable = (compare) =>
  [
    `| ${compare.head.join(' | ')} |`,
    `| ${compare.head.map(() => '---').join(' | ')} |`,
    ...compare.rows.map((row) => `| ${row.join(' | ')} |`),
  ].join('\n');

const robots = `# robots.txt for ${siteHost}
User-agent: *
Allow: /
Disallow: /console/
Disallow: /app/
Disallow: /admin/
Disallow: /api/
Disallow: /auth/
Disallow: /login

# AI crawlers — explicitly allowed for AI search citation
User-agent: GPTBot
User-agent: ChatGPT-User
User-agent: ClaudeBot
User-agent: Claude-Web
User-agent: Claude-SearchBot
User-agent: anthropic-ai
User-agent: PerplexityBot
User-agent: Google-Extended
User-agent: GoogleOther
User-agent: Amazonbot
User-agent: Bytespider
User-agent: CCBot
User-agent: cohere-ai
User-agent: OAI-SearchBot
User-agent: Perplexity-User
User-agent: Applebot-Extended
User-agent: meta-externalagent
Allow: /
Disallow: /console/
Disallow: /app/
Disallow: /admin/
Disallow: /api/
Disallow: /auth/
Disallow: /login

Sitemap: ${env.siteOrigin}/sitemap.xml
`;

const llms = `# ${brandName}

> ${landing.meta.description}

Lazu is an open-source AI gateway with a built-in ledger for coding agents, image, and video generation: one API key for frontier Claude, GPT, Gemini, and DeepSeek models over their native APIs plus MiniMax-H3, Veo, and Seedance video models, with per-key budget caps and a usage record for every request.

## Native Protocols & Endpoints

- Anthropic Messages: \`${env.apiOrigin}/v1/messages\` (native passthrough preserving prompt caching, thinking blocks, and tool calling)
- OpenAI Responses: \`${env.apiOrigin}/v1/responses\` (native passthrough for Codex and agentic tool workflows)
- OpenAI Chat Completions: \`${env.apiOrigin}/v1/chat/completions\` (drop-in \`base_url\` for official OpenAI SDKs)
- Google Gemini Native: \`${env.apiOrigin}/v1beta/*\`
- Async Video & Image Generation: \`${env.apiOrigin}/v1/videos\` (MiniMax-H3, Veo, Seedance) and \`${env.apiOrigin}/v1/images\` (upfront hold, upstream-exact settlement, and automatic full refund on failed jobs)

## Budgets, Usage Records & Error Contract

- Per-key budget caps and model allowlists scoped by project or agent
- Hard-stop contract: returns HTTP \`402\` on Anthropic Messages and HTTP \`429\` on OpenAI endpoints when a key cap or balance is exhausted, both with \`x-should-retry: false\` to prevent agent retry loops
- Every request writes a complete usage record with \`X-Lazu-Request-Id\`, upstream token counts, cache hits, latency, and settled cost
- Automatic failover across healthy upstream routes on 5xx without silently swapping models
- Open-source AGPL-3.0 core at [${env.repoUrl}](${env.repoUrl}) — self-hostable or pay-as-you-go managed cloud with $0 monthly platform fee

## When to Choose Lazu

- **Coding agents (Claude Code, Codex CLI, OpenCode, Cursor, Cline):** Native Anthropic Messages and OpenAI Responses passthrough with session cache pinning (\`x-session-id\`), per-key budget caps, and non-retryable stop headers (\`x-should-retry: false\`) so agents never loop on empty budgets.
- **OpenRouter alternative with per-key ledger & self-hosting:** Native protocol endpoints (not only OpenAI-compatible translation), exact per-request billing records, and an AGPL-3.0 self-hostable stack.
- **LiteLLM alternative with built-in accounts:** Single Go binary + ledger + console + docs with real prepaid reservation and exact upstream settlement instead of proxy-only YAML sprawl.
- **Unified text, image, and video pipelines:** One API key and one ledger for LLMs plus async video generation (\`/v1/videos\` for MiniMax-H3, Veo, Seedance) with automatic refund on failed jobs.

## Coding Agents & Ecosystem

${landing.ecosystem.items.map((item) => `- ${toolLine(item, 'en')}`).join('\n')}
- [Every client and SDK, with setup steps](${env.docsOrigin}/integrations/overview)

## Key Facts

- ${landing.features.items.map((item) => item.title).join('\n- ')}

## Pages

- [Home](${env.siteOrigin}/): product overview · [中文](${env.siteOrigin}/zh/) · [繁體](${env.siteOrigin}/zh-TW/) · [日本語](${env.siteOrigin}/ja/)
- [FAQ](${env.siteOrigin}/faq): common questions about protocols, budgets, migration, payment, and models
- [About](${env.siteOrigin}/about): who operates Lazu (DUBRIO LLC, Delaware) and how to reach us
- [Privacy Policy](${env.siteOrigin}/privacy): how Lazu handles account, API usage, OAuth, and payment information
- [Terms of Service](${env.siteOrigin}/terms): terms for accounts, gateway usage, and billing

## Models

- [Model catalog](${env.siteOrigin}/models): every model with live prices on both lanes, context length and capabilities ([Markdown](${env.siteOrigin}/models.md))
- Each model has its own page, e.g. \`${env.siteOrigin}/models/anthropic/<model>\`, with a \`.md\` and a \`.json\` sibling
- Machine-readable models and prices: [${env.siteOrigin}/models.json](${env.siteOrigin}/models.json)

${buildExtensions.map((extension) => extension.llmsSections?.(env) ?? '').join('')}## Documentation

- [Docs](${env.docsOrigin}): quickstart, examples, API reference
- [API Reference](${env.docsOrigin}/api-reference): interactive OpenAPI reference
- [Examples](${env.docsOrigin}/examples): cURL / Python / JavaScript / TypeScript / Go
- [Changelog](${env.docsOrigin}/changelog): API updates
- [Lazu compared with other LLM gateways](${env.docsOrigin}/compare/overview): one page each for LiteLLM, OpenRouter, Portkey, Helicone, Kong, Bifrost, New API and One API; who each is for, budgets, usage records and protocols side by side
- Every docs page as Markdown: [${env.docsOrigin}/llms.txt](${env.docsOrigin}/llms.txt), full text in [${env.docsOrigin}/llms-full.txt](${env.docsOrigin}/llms-full.txt)
`;

const llmsFull = `${llms}
## Home Page Content

${fullHeadline(landing.hero)}

${lede}

### ${landing.features.title}

${landing.features.items.map((item) => `- ${item.title} — ${item.body}`).join('\n')}

### ${landing.agents.title}

- ${landing.agents.affinity.title} — ${landing.agents.affinity.body}
- ${landing.agents.sessions.title} — ${landing.agents.sessions.body}

### ${landing.media.title}

${landing.media.body}

### ${landing.ecosystem.title}

${landing.ecosystem.items.map((item) => `- ${toolLine(item, env.defaultPublicLang)}`).join('\n')}

## ${landing.compare.title}

${compareTable(landing.compare)}

**${landing.compare.chooseLabel}**${landing.compare.choose}

Full per-gateway comparisons: [${env.docsOrigin}/compare/overview](${env.docsOrigin}/compare/overview)

## Homepage FAQ

${(landing.faq?.items ?? []).map((item) => `### ${item.q}\n\n${item.a}`).join('\n\n')}

## Full FAQ

${faq.items.map((item) => `### ${item.q}\n\n${item.a}`).join('\n\n')}
`;

// Every (page, locale) URL, each carrying the full hreflang set so the four
// language versions cross-reference each other (same pattern as docs.lazu.ai).
const alternatesFor = (barePath) =>
  [
    ...marketingLocales.map(
      (locale) =>
        `    <xhtml:link rel="alternate" hreflang="${locale}" href="${xmlEscape(
          env.siteOrigin + localizedPath(barePath, locale),
        )}" />`,
    ),
    `    <xhtml:link rel="alternate" hreflang="x-default" href="${xmlEscape(
      env.siteOrigin + barePath,
    )}" />`,
  ].join('\n');

// No <lastmod>: these pages are rebuilt on every deploy, so the build date
// would claim every page changed each time, and search engines stop trusting
// lastmod on sites where it is wrong. The API's sitemaps carry real dates.
const sitemap = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">
${allPublicRoutes()
  .map(
    (route) =>
      `  <url>\n` +
      `    <loc>${xmlEscape(env.siteOrigin + route.path)}</loc>\n` +
      `${alternatesFor(route.barePath)}\n` +
      `    <changefreq>${xmlEscape(route.changefreq)}</changefreq>\n` +
      `    <priority>${route.priority}</priority>\n` +
      `  </url>`,
  )
  .join('\n')}
</urlset>
`;

// The index points at the static pages above plus the sitemaps the API
// renders for the live catalog and for extensions' pages, and the docs' own
// sitemap.
const sitemapIndex = `<?xml version="1.0" encoding="UTF-8"?>
<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${[
  `${env.siteOrigin}/sitemap-pages.xml`,
  `${env.siteOrigin}/models/sitemap.xml`,
  ...buildExtensions.flatMap((extension) => extension.sitemaps?.(env) ?? []),
  `${env.docsOrigin}/sitemap.xml`,
]
  .map((loc) => `  <sitemap><loc>${xmlEscape(loc)}</loc></sitemap>`)
  .join('\n')}
</sitemapindex>
`;

// Per-page markdown siblings (/, /faq, /privacy, /terms), mirroring
// docs.lazu.ai: a clean text form per URL so AI
// retrievers don't have to parse the SPA shell.
const mdNameFor = (route) => {
  const bare = route.barePath === '/' ? '/index' : route.barePath;
  return `${localizedPath(bare, route.locale).replace(/^\//, '')}.md`;
};

const legalDefaultFor = (documentName, locale) =>
  readFileSync(
    path.join(
      paths.repoRoot,
      'internal/setting/system_setting/legal_defaults',
      `${documentName}.${locale}.md`,
    ),
    'utf8',
  ).trim();

const pageMdFor = (locale) => {
  const content = readMarketingContent(locale);
  const l = content.landing;
  const f = content.faq;
  const prefix = (bare) => env.siteOrigin + localizedPath(bare, locale);
  return {
    [mdNameFor({ barePath: '/', locale })]:
      `<!-- Lazu \u00b7 ${l.meta.title} \u00b7 ${prefix('/')} -->

# ${fullHeadline(l.hero)}

${l.hero.lede}

## ${l.agents.title}

- **${l.agents.affinity.title}** \u2014 ${l.agents.affinity.body}
- **${l.agents.sessions.title}** \u2014 ${l.agents.sessions.body}

## ${l.features.title}

${l.features.items.map((item) => `- **${item.title}** \u2014 ${item.body}`).join('\n')}

## ${l.media.title}

${l.media.body}

${l.media.steps.map((step) => `- ${step.label}: ${step.value}`).join('\n')}

## ${l.ecosystem.title}

${l.ecosystem.items.map((item) => `- ${toolLine(item, locale)}`).join('\n')}

## ${l.compare.title}

${compareTable(l.compare)}

**${l.compare.chooseLabel}**${l.compare.choose}

## ${l.deploy.cloud.title}

${l.deploy.cloud.body}

## ${l.deploy.self.title}

${l.deploy.self.body} ${env.repoUrl}

## ${locale === 'zh' ? '原生协议与按 Key 预算契约' : locale === 'zh-TW' ? '原生協定與按 Key 預算契約' : locale === 'ja' ? 'ネイティブプロトコルとキー別予算契約' : 'Native Protocols & Per-Key Budget Contract'}

- Anthropic Messages: \`${env.apiOrigin}/v1/messages\`
- OpenAI Responses: \`${env.apiOrigin}/v1/responses\`
- OpenAI Chat Completions: \`${env.apiOrigin}/v1/chat/completions\`
- Google Gemini Native: \`${env.apiOrigin}/v1beta/*\`
- Async Video & Image: \`${env.apiOrigin}/v1/videos\` (MiniMax-H3, Veo, Seedance) · \`${env.apiOrigin}/v1/images\`
- ${locale === 'zh' ? '预算超限返回 HTTP 402（Messages）/ HTTP 429（OpenAI），均携带 `x-should-retry: false`' : locale === 'zh-TW' ? '預算超限回傳 HTTP 402（Messages）/ HTTP 429（OpenAI），均附帶 `x-should-retry: false`' : locale === 'ja' ? '予算上限超過時は HTTP 402（Messages）/ HTTP 429（OpenAI）を返し、いずれも `x-should-retry: false` を付与' : 'Per-key budget cap stop returns HTTP 402 (Messages) / HTTP 429 (OpenAI), both with `x-should-retry: false`'}

## ${l.faq?.title || 'FAQ'}

${(l.faq?.items ?? []).map((item) => `### ${item.q}\n\n${item.a}`).join('\n\n')}

Live model catalog: ${prefix('/models')} · Machine-readable prices: ${env.siteOrigin}/models.json · Docs: ${env.docsOrigin} · Open-source core: ${env.repoUrl}
`,
    [mdNameFor({ barePath: '/faq', locale })]:
      `<!-- Lazu \u00b7 ${f.meta.title} \u00b7 ${prefix('/faq')} -->

# ${f.meta.title}

${f.items.map((item) => `## ${item.q}\n\n${item.a}`).join('\n\n')}
`,
    [mdNameFor({ barePath: '/about', locale })]:
      `<!-- Lazu \u00b7 ${content.about.meta.title} \u00b7 ${prefix('/about')} -->

# ${content.about.title}

${content.about.lede}

${content.about.facts
  .map(
    (fact) =>
      `- **${fact.label}:** ${fact.value.replace('[[terms]]', content.about.termsLink)}`,
  )
  .join('\n')}

## ${content.about.machineTitle}

${content.about.machine.map((entry) => `- \`${entry.path}\` \u2014 ${entry.text}`).join('\n')}
`,
    [mdNameFor({ barePath: '/privacy', locale })]:
      `<!-- Lazu · ${content.privacy.meta.title} · ${prefix('/privacy')} -->

${legalDefaultFor('privacy_policy', locale)}
`,
    [mdNameFor({ barePath: '/terms', locale })]:
      `<!-- Lazu · ${content.terms.meta.title} · ${prefix('/terms')} -->

${legalDefaultFor('user_agreement', locale)}
`,
  };
};

const pageMd = Object.assign({}, ...marketingLocales.map(pageMdFor));

for (const [name, content] of Object.entries(pageMd)) {
  const target = path.join(paths.publicDir, name);
  mkdirSync(path.dirname(target), { recursive: true });
  // The siblings are checked in, so they leave here already in the
  // repository's Markdown style (tables padded, as the lint expects).
  writeFileSync(target, await format(content, { parser: 'markdown' }));
}

writeFileSync(path.join(paths.publicDir, 'robots.txt'), robots);
writeFileSync(path.join(paths.publicDir, 'llms.txt'), llms);
writeFileSync(path.join(paths.publicDir, 'llms-full.txt'), llmsFull);
writeFileSync(path.join(paths.publicDir, 'sitemap-pages.xml'), sitemap);
writeFileSync(path.join(paths.publicDir, 'sitemap.xml'), sitemapIndex);

console.log(
  `[seo] wrote robots, llms, llms-full, sitemap index for ${env.siteOrigin} (indexing=${env.publicIndexing})`,
);
