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

const lede = `${landing.hero.whatBefore}${landing.hero.whatBold}${landing.hero.whatAfter}`;
// The page splits the headline into a roman lead and an italic close purely for
// presentation; every generated text surface carries the whole sentence.
const fullHeadline = (hero) => `${hero.headline}${hero.headlineEm || ''}`;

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

const comparisonTableEn = `| Capability | Lazu (Cloud / AGPL) | Direct Vendor Accounts | OpenRouter | LiteLLM (Self-Hosted) |
| --- | --- | --- | --- | --- |
| Native protocols | Messages, Responses, Chat, Gemini (/v1beta) | Separate accounts per vendor | Primarily OpenAI-compatible wrapper | Self-maintained upstream adapters |
| Per-key hard spend caps | Hard stop (402 Messages / 429 OpenAI + \`x-should-retry: false\`) | Account-level limits only | Per-key credit limits | Requires self-hosted DB & proxy |
| Image & video pipelines | Shared balance (\`/v1/videos\`, \`/v1/images\`) with automatic failure refund | Separate accounts & billing | Primarily text models | No unified async hold/refund ledger |
| Open-source core | AGPL-3.0 self-hostable gateway & console | Closed source | Closed source | Open-source core (paid enterprise tier) |
| Pricing & metering | Upstream-exact token metering, $0 monthly fee | Vendor list prices | List price + platform fee | Upstream cost + self-hosting ops |`;

const comparisonTableZh = `| 能力维度 | Lazu（云端 / AGPL 自托管） | 官方多平台直连 | OpenRouter | LiteLLM 自建 |
| --- | --- | --- | --- | --- |
| 原生协议直通 | Anthropic Messages、OpenAI Responses、Chat、Gemini \`/v1beta\` 原生无损透传 | 需分别维护多个平台账号 | 主走 OpenAI 转译层 | 需自行维护上游兼容 |
| 单 Key 硬预算与防重试 | 硬上限即停（Messages 返回 402 / OpenAI 返回 429，均带 \`x-should-retry: false\`） | 仅账号级粗粒度限额 | 支持 Key 额度上限 | 需自配数据库与代理 |
| 图像与视频管线 | 同一余额调用 \`/v1/videos\`、\`/v1/images\`，失败自动全额退还预扣 | 分散在多个独立平台 | 以文本对话模型为主 | 无统一异步预扣退差账本 |
| 开源自托管 | AGPL-3.0 完整网关与控制台开源 | 闭源 | 闭源 | 开源（部分企业能力收费） |
| 计费与透明度 | 按上游真实计数结算，$0 固定月费，每笔请求生成完整用量记录 | 官方标准目录价 | 官方价 + 平台手续费 | 上游费用 + 运维人力 |`;

const llms = `# ${brandName}

> ${landing.meta.description}

Lazu is an open-source model account for coding agents, video, and pipelines: one API key for frontier Claude, GPT, Gemini, and DeepSeek models plus image and video generation, with per-key hard spend caps and a usage record for every request.

## Native Protocols & Endpoints

- Anthropic Messages: \`${env.apiOrigin}/v1/messages\` (native passthrough preserving prompt caching, thinking blocks, and tool calling)
- OpenAI Responses: \`${env.apiOrigin}/v1/responses\` (native passthrough for Codex and agentic tool workflows)
- OpenAI Chat Completions: \`${env.apiOrigin}/v1/chat/completions\` (drop-in \`base_url\` for official OpenAI SDKs)
- Google Gemini Native: \`${env.apiOrigin}/v1beta/*\`
- Async Video & Image Generation: \`${env.apiOrigin}/v1/videos\` and \`${env.apiOrigin}/v1/images\` (upfront hold, upstream-exact settlement, and automatic full refund on failed jobs)

## Budgets, Usage Records & Error Contract

- Hard per-key budgets and model allowlists scoped by project or agent
- Hard-stop contract: returns HTTP \`402\` on Anthropic Messages and HTTP \`429\` on OpenAI endpoints when a key cap or balance is exhausted, both with \`x-should-retry: false\` to prevent agent retry loops
- Every request writes a complete usage record with \`X-Lazu-Request-Id\`, upstream token counts, cache hits, latency, and settled cost
- Automatic failover across healthy upstream routes on 5xx without silently swapping models
- Open-source AGPL-3.0 core at [${env.repoUrl}](${env.repoUrl}) — self-hostable or pay-as-you-go managed cloud with $0 monthly platform fee

## Coding Agents & Ecosystem

${landing.ecosystem.items.map((item) => `- [${item.name}](${integrationDocURL(item.slug, 'en')}) (${item.badge}): ${item.body}`).join('\n')}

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

### ${landing.steps.title}

${landing.steps.items.map((item) => `- ${item.title} — ${item.body}`).join('\n')}

### ${landing.ecosystem.title}

${landing.ecosystem.items.map((item) => `- [${item.name}](${integrationDocURL(item.slug, env.defaultPublicLang)}) — ${item.body}`).join('\n')}

## Comparison Summary

${comparisonTableEn}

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
  const localLede = `${l.hero.whatBefore}${l.hero.whatBold}${l.hero.whatAfter}`;
  const prefix = (bare) => env.siteOrigin + localizedPath(bare, locale);
  return {
    [mdNameFor({ barePath: '/', locale })]:
      `<!-- Lazu \u00b7 ${l.meta.title} \u00b7 ${prefix('/')} -->

# ${fullHeadline(l.hero)}

${localLede}

## ${l.features.title}

${l.features.items.map((item) => `- **${item.title}** \u2014 ${item.body}`).join('\n')}

## ${l.steps.title}

${l.steps.items.map((item, i) => `${i + 1}. **${item.title}** \u2014 ${item.body}`).join('\n')}

## ${l.ecosystem.title}

${l.ecosystem.subtitle}

${l.ecosystem.items.map((item) => `- [${item.name}](${integrationDocURL(item.slug, locale)}) (${item.badge}) \u2014 ${item.body}`).join('\n')}

## ${locale === 'zh' ? '原生协议与硬预算契约' : 'Native Protocols & Hard Budget Contract'}

- Anthropic Messages: \`${env.apiOrigin}/v1/messages\`
- OpenAI Responses: \`${env.apiOrigin}/v1/responses\`
- OpenAI Chat Completions: \`${env.apiOrigin}/v1/chat/completions\`
- Google Gemini Native: \`${env.apiOrigin}/v1beta/*\`
- Async Video & Image: \`${env.apiOrigin}/v1/videos\` · \`${env.apiOrigin}/v1/images\`
- ${locale === 'zh' ? '硬预算超限返回 HTTP 402（Messages）/ HTTP 429（OpenAI），均携带 `x-should-retry: false`' : 'Hard budget stop returns HTTP 402 (Messages) / HTTP 429 (OpenAI), both with `x-should-retry: false`'}

## ${locale === 'zh' ? '对比概览' : 'Comparison Summary'}

${locale === 'zh' ? comparisonTableZh : comparisonTableEn}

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
  writeFileSync(target, content);
}

writeFileSync(path.join(paths.publicDir, 'robots.txt'), robots);
writeFileSync(path.join(paths.publicDir, 'llms.txt'), llms);
writeFileSync(path.join(paths.publicDir, 'llms-full.txt'), llmsFull);
writeFileSync(path.join(paths.publicDir, 'sitemap-pages.xml'), sitemap);
writeFileSync(path.join(paths.publicDir, 'sitemap.xml'), sitemapIndex);

console.log(
  `[seo] wrote robots, llms, llms-full, sitemap index for ${env.siteOrigin} (indexing=${env.publicIndexing})`,
);
