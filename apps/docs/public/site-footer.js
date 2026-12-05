// apps/docs/public/site-footer.js
//
// Mounts the public footer under every docs page: product, guides,
// developers, comparisons and about/legal columns over the legal line, the
// same block lazu.ai renders from apps/web/src/components/marketing/
// PublicFooter.tsx. The web footer's "Popular models" column comes from a web
// build setting the docs image does not take, so the docs leave it out.
// Vocs has no footer slot, so it goes in at runtime after the prev/next
// footer inside the content column, and is rebuilt when the route changes.
//
// The copy mirrors the `footer.*` keys in apps/web/src/marketing/
// marketing.<locale>.json — the docs image is built without apps/web, so
// change both together.

(function () {
  "use strict";

  var BASE = (function () {
    var src = document.currentScript && document.currentScript.src;
    if (!src) return "/docs";
    return new URL(src, location.href).pathname.replace(
      /\/site-footer\.js$/,
      "",
    );
  })();

  var COPY = {
    en: {
      blurb:
        "The open-source model gateway. One key for leading chat, image and video models, with costs recorded per session.",
      product: "Product",
      guides: "Guides",
      developers: "Developers",
      compare: "Compare",
      company: "About and legal",
      models: "Models and live prices",
      changelog: "Changelog",
      faq: "FAQ",
      ccConnect: "cc-connect preset",
      mediaApi: "Video and image API",
      docs: "Docs",
      apiReference: "API reference",
      billing: "Billing and reconciliation",
      github: "GitHub ↗",
      compareWith: "vs {{name}}",
      allComparisons: "All comparisons",
      about: "About Lazu",
      community: "Telegram group ↗",
      terms: "Terms of Service",
      privacy: "Privacy Policy",
      legalLine: "© 2026 Lazu · Operated by DUBRIO LLC",
      license: "AGPL-3.0 Open Source",
    },
    zh: {
      blurb:
        "开源模型网关。一个 Key 接通主流对话、图像与视频模型，按会话清晰记账。",
      product: "产品",
      guides: "接入指南",
      developers: "开发者",
      compare: "网关对比",
      company: "关于与法律",
      models: "模型与实时价格",
      changelog: "更新日志",
      faq: "常见问题",
      ccConnect: "cc-connect 预设",
      mediaApi: "视频与图像 API",
      docs: "接入文档",
      apiReference: "API 参考",
      billing: "计费与核账说明",
      github: "GitHub ↗",
      compareWith: "对比 {{name}}",
      allComparisons: "全部对比",
      about: "关于 Lazu",
      community: "Telegram 交流群 ↗",
      terms: "服务条款",
      privacy: "隐私政策",
      legalLine: "© 2026 Lazu · Operated by DUBRIO LLC",
      license: "AGPL-3.0 Open Source",
    },
    "zh-TW": {
      blurb:
        "開源模型閘道。一把 Key 接通主流對話、圖像與影片模型，依工作階段清楚記帳。",
      product: "產品",
      guides: "接入指南",
      developers: "開發者",
      compare: "閘道比較",
      company: "關於與法律",
      models: "模型與即時價格",
      changelog: "更新日誌",
      faq: "常見問題",
      ccConnect: "cc-connect 預設",
      mediaApi: "影片與圖像 API",
      docs: "接入文件",
      apiReference: "API 參考",
      billing: "計費與對帳說明",
      github: "GitHub ↗",
      compareWith: "比較 {{name}}",
      allComparisons: "全部比較",
      about: "關於 Lazu",
      community: "Telegram 交流群 ↗",
      terms: "服務條款",
      privacy: "隱私權政策",
      legalLine: "© 2026 Lazu · Operated by DUBRIO LLC",
      license: "AGPL-3.0 Open Source",
    },
    ja: {
      blurb:
        "オープンソースのモデルゲートウェイ。1 つのキーで主要な対話・画像・動画モデルに接続し、セッションごとに明確に記帳します。",
      product: "プロダクト",
      guides: "接続ガイド",
      developers: "開発者",
      compare: "ゲートウェイ比較",
      company: "会社と法務",
      models: "モデルとリアルタイム価格",
      changelog: "更新履歴",
      faq: "よくある質問",
      ccConnect: "cc-connect プリセット",
      mediaApi: "動画・画像 API",
      docs: "ドキュメント",
      apiReference: "API リファレンス",
      billing: "課金と照合",
      github: "GitHub ↗",
      compareWith: "{{name}} との比較",
      allComparisons: "すべての比較",
      about: "Lazu について",
      community: "Telegram グループ ↗",
      terms: "利用規約",
      privacy: "プライバシーポリシー",
      legalLine: "© 2026 Lazu · Operated by DUBRIO LLC",
      license: "AGPL-3.0 Open Source",
    },
  };

  var SOURCE_URL = "https://github.com/lazu-ai/lazu";
  var SUPPORT_EMAIL = "support@lazu.ai";

  // apps/docs/pages/compare, in the web footer's order. Paths keep their
  // leading /compare/ prefix: the brand check exempts these routes only in
  // that spelling (matching PublicFooter.tsx).
  var COMPARISONS = [
    ["/compare/litellm", "LiteLLM"],
    ["/compare/new-api", "New API"],
    ["/compare/one-api", "One API"],
    ["/compare/openrouter", "OpenRouter"],
    ["/compare/portkey", "Portkey"],
    ["/compare/helicone", "Helicone"],
    ["/compare/bifrost", "Bifrost"],
    ["/compare/kong", "Kong AI Gateway"],
  ];

  // The community link the build names (VITE_BRAND_COMMUNITY_URL), handed
  // over in a <meta> by vocs.config.ts; none, no entry.
  function communityURL() {
    var meta = document.querySelector('meta[name="lazu-community-url"]');
    return (meta && meta.getAttribute("content")) || "";
  }

  // "/docs/zh/quickstart" -> "/zh/quickstart"; the docs home is "/".
  function stripBase(p) {
    if (!BASE) return p || "/";
    if (p === BASE) return "/";
    if (p.indexOf(BASE + "/") === 0) return p.slice(BASE.length);
    return p;
  }

  function withBase(p) {
    if (!BASE) return p;
    return p === "/" ? BASE : BASE + p;
  }

  function splitDocsPath() {
    var p = stripBase(location.pathname);
    var locales = ["zh-TW", "zh", "ja"];
    for (var i = 0; i < locales.length; i++) {
      var pre = "/" + locales[i];
      if (p === pre || p.indexOf(pre + "/") === 0) {
        return { locale: locales[i], bare: p.slice(pre.length) || "/" };
      }
    }
    return { locale: "en", bare: p };
  }

  // Locale homes keep their slash (/docs/zh/), the canonical spelling.
  function docsPath(bare, locale) {
    if (locale === "en") return withBase(bare);
    return withBase(bare === "/" ? "/" + locale + "/" : "/" + locale + bare);
  }

  // The main site keeps the locale as its first segment; its home is "/zh/".
  function sitePath(bare, locale) {
    if (locale === "en") return bare;
    return bare === "/" ? "/" + locale + "/" : "/" + locale + bare;
  }

  function esc(value) {
    return String(value)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function build(locale) {
    var t = COPY[locale] || COPY.en;
    var guide = function (slug) {
      return docsPath("/integrations/" + slug, locale);
    };
    var community = communityURL();
    var columns = [
      [
        t.product,
        [
          [sitePath("/models", locale), t.models],
          [docsPath("/changelog", locale), t.changelog],
          [sitePath("/faq", locale), t.faq],
        ],
      ],
      [
        t.guides,
        [
          [guide("claude-code"), "Claude Code"],
          [guide("codex"), "Codex CLI"],
          [guide("opencode"), "OpenCode"],
          [guide("cc-connect"), t.ccConnect],
          [docsPath("/endpoints/media", locale), t.mediaApi],
        ],
      ],
      [
        t.developers,
        [
          [docsPath("/", locale), t.docs],
          [docsPath("/api-reference", locale), t.apiReference],
          [docsPath("/billing", locale), t.billing],
          [SOURCE_URL, t.github],
          ["/llms.txt", "llms.txt", "is-mono"],
          ["/models.json", "/models.json", "is-mono"],
        ],
      ],
      [
        t.compare,
        COMPARISONS.map(function (entry) {
          return [
            docsPath(entry[0], locale),
            t.compareWith.replace("{{name}}", entry[1]),
          ];
        }).concat([
          [
            docsPath("/compare/overview", locale),
            t.allComparisons,
            "is-strong",
          ],
        ]),
      ],
      [
        t.company,
        [[sitePath("/about", locale), t.about]]
          .concat(community ? [[community, t.community]] : [])
          .concat([
            ["mailto:" + SUPPORT_EMAIL, SUPPORT_EMAIL, "is-mono"],
            [sitePath("/terms", locale), t.terms],
            [sitePath("/privacy", locale), t.privacy],
          ]),
      ],
    ];
    var html =
      '<div class="lazu-public-footer__inner"><div class="lazu-public-footer__grid">' +
      '<div class="lazu-public-footer__brand"><a href="' +
      esc(sitePath("/", locale)) +
      '" aria-label="Lazu">' +
      '<img class="lazu-public-footer__logo lazu-public-footer__logo--light" src="' +
      esc(withBase("/logo.svg")) +
      '" alt="Lazu" width="176" height="28">' +
      '<img class="lazu-public-footer__logo lazu-public-footer__logo--dark" src="' +
      esc(withBase("/logo-dark.svg")) +
      '" alt="" width="176" height="28">' +
      "</a><p>" +
      esc(t.blurb) +
      "</p></div>";
    columns.forEach(function (column) {
      html +=
        '<nav class="lazu-public-footer__col" aria-label="' +
        esc(column[0]) +
        '"><div class="lazu-public-footer__eyebrow">' +
        esc(column[0]) +
        "</div>";
      column[1].forEach(function (item) {
        html +=
          '<a href="' +
          esc(item[0]) +
          '"' +
          (item[2] ? ' class="' + item[2] + '"' : "") +
          ">" +
          esc(item[1]) +
          "</a>";
      });
      html += "</nav>";
    });
    html +=
      '</div><div class="lazu-public-footer__legal">' +
      '<span class="lazu-public-footer__line">' +
      esc(t.legalLine) +
      "</span><span>" +
      esc(t.license) +
      "</span></div></div>";

    var footer = document.createElement("footer");
    footer.className = "lazu-public-footer lazu-public-footer--docs";
    footer.setAttribute("role", "contentinfo");
    footer.setAttribute("data-path", location.pathname);
    footer.innerHTML = html;
    return footer;
  }

  function tryMount() {
    var content = document.querySelector(".vocs_DocsLayout_content");
    if (!content) return;
    var existing = document.querySelector(".lazu-public-footer--docs");
    var last = content.lastElementChild;
    if (
      existing &&
      existing.parentElement === content &&
      existing === last &&
      existing.getAttribute("data-path") === location.pathname
    ) {
      return;
    }
    if (existing) existing.remove();
    var where = splitDocsPath();
    content.appendChild(build(where.locale));
  }

  // Then follow client-side route changes.
  function attemptMount() {
    tryMount();
    var pending = null;
    new MutationObserver(function () {
      if (pending) return;
      pending = window.setTimeout(function () {
        pending = null;
        tryMount();
      }, 180);
    }).observe(document.body, { childList: true, subtree: true });
  }

  afterHydration(attemptMount);

  // React owns every node under #app once hydration has walked it (it tags
  // each one with a __reactFiber$ key). Touching the tree before the last node
  // is claimed makes React meet a node it did not render, throw #418 and
  // re-render the page from scratch — which a fixed delay after load did on
  // slow connections. So wait for the last node, then a frame.
  function afterHydration(cb) {
    var started = Date.now();
    (function poll() {
      var leaf = document.getElementById("app");
      while (leaf && leaf.lastElementChild) leaf = leaf.lastElementChild;
      var claimed =
        leaf &&
        Object.keys(leaf).some(function (k) {
          return k.indexOf("__reactFiber$") === 0;
        });
      if (claimed || Date.now() - started > 15000) {
        window.requestAnimationFrame(function () {
          window.setTimeout(cb, 0);
        });
        return;
      }
      window.setTimeout(poll, 100);
    })();
  }
})();
