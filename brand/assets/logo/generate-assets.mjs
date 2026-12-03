import { execFileSync } from "node:child_process";
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const scriptDir = dirname(fileURLToPath(import.meta.url));
const repoRoot = resolve(scriptDir, "../../..");
const currentDir = resolve(scriptDir, "current");
const rasterDir = resolve(scriptDir, "raster");
const socialDir = resolve(scriptDir, "social");
const webBrandDir = resolve(repoRoot, "apps/web/src/brand/assets");
const webPublicDir = resolve(repoRoot, "apps/web/public");
const webFullDir = resolve(repoRoot, "apps/web/assets/logo/full");
const docsPublicDir = resolve(repoRoot, "apps/docs/public");
const packageSvgDir = resolve(repoRoot, "apps/lazu-logo-package/svg");
const packagePngDir = resolve(repoRoot, "apps/lazu-logo-package/png");

// P1 Pure Neutral & Elevated Charcoal brand palette (LOCKED 2026-12-03).
// "graphite" = dark ink for light surfaces; "paper" = light ink for dark surfaces.
const COLORS = {
  graphite: "#111111",
  graphiteSignal: "#3D3D3D",
  graphiteEcho: "#B2B2B2",
  graphiteSlash: "#B2B2B2",
  graphiteSpace: "#525252",
  paper: "#EDEDED",
  paperSignal: "#C2C2C7",
  paperEcho: "#505056",
  paperSlash: "#505056",
  paperSpace: "#A1A1AA",
  darkTile: "#0A0A0B",
  lightTile: "#FFFFFF",
  lightBorder: "#E5E5E5",
};

const ICON_SIZES = [16, 32, 48, 64, 128, 150, 180, 192, 256, 512, 1024];
const REQUIRED_NATIVE_TOOLS = ["rsvg-convert", "magick"];

const assertNativeTools = () => {
  const missing = [];
  for (const command of REQUIRED_NATIVE_TOOLS) {
    try {
      execFileSync(command, ["--version"], { stdio: "ignore" });
    } catch {
      missing.push(command);
    }
  }
  if (missing.length > 0) {
    throw new Error(
      `Missing native logo-generation dependencies: ${missing.join(", ")}. Install librsvg and ImageMagick 7, then verify \`rsvg-convert --version\` and \`magick --version\`. No assets were changed.`,
    );
  }
};

// Fail before the first write so a missing native renderer can never leave
// fresh SVGs beside stale raster and ICO exports.
assertNativeTools();

const ensureDir = (path) => mkdirSync(path, { recursive: true });
const write = (path, content) => {
  ensureDir(dirname(path));
  writeFileSync(path, `${content.trim().replace(/[ \t]+$/gm, "")}\n`, "utf8");
};
const copy = (from, to) => {
  ensureDir(dirname(to));
  copyFileSync(from, to);
};

// K2 Matrix mark (LOCKED 2026-12-03). Drawn on a 64-unit grid with sharp 90°
// corners (rx=0), 13×13 blocks, 4-unit gutters, origin 8.5:
//   - 5 primary blocks forming the structural L
//   - 1 top-right signal block (tier 2 neutral)
//   - 1 inner-corner echo block (tier 3 neutral)
const k2Rects = ({ main, signal, echo, flat = false }) => {
  const sigAttr = flat ? `fill="${main}" fill-opacity="0.72"` : `fill="${signal}"`;
  const echoAttr = flat ? `fill="${main}" fill-opacity="0.28"` : `fill="${echo}"`;
  return `
    <rect x="8.5" y="8.5" width="13" height="13" fill="${main}"></rect>
    <rect x="8.5" y="25.5" width="13" height="13" fill="${main}"></rect>
    <rect x="8.5" y="42.5" width="13" height="13" fill="${main}"></rect>
    <rect x="25.5" y="42.5" width="13" height="13" fill="${main}"></rect>
    <rect x="42.5" y="42.5" width="13" height="13" fill="${main}"></rect>
    <rect x="25.5" y="25.5" width="13" height="13" ${echoAttr}></rect>
    <rect x="42.5" y="8.5" width="13" height="13" ${sigAttr}></rect>`;
};

// Frameless standalone K2 symbol (used in UI chrome, sidebars, and IC3 browser favicons).
const markSvg = (palette) => `
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none" role="img" aria-label="Lazu">
  ${k2Rects(palette)}
</svg>`;

// Single-ink monochrome K2 symbol for print, embossing, and stamping.
const flatIconSvg = (fill) => `
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none" role="img" aria-label="Lazu">
  ${k2Rects({ main: fill, flat: true })}
</svg>`;

// Paired inverse IC3 app icon / social avatar tiles (1024×1024 opaque canvas
// with 64% centered safe-zone K2 matrix so circular and squircle platform crops
// never clip the outer corners).
const appTileSvg = ({ background, palette, border = false }) => `
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024" fill="none" role="img" aria-label="Lazu">
  <rect width="1024" height="1024" fill="${background}"></rect>
  ${border ? `<rect x="2" y="2" width="1020" height="1020" fill="none" stroke="${COLORS.lightBorder}" stroke-width="4"></rect>` : ""}
  <g transform="translate(160 160) scale(11)">
    ${k2Rects(palette)}
  </g>
</svg>`;

// IC3 frameless adaptive SVG favicon: zero container box in browser tabs;
// automatically swaps dark-ink ↔ light-ink via prefers-color-scheme.
const adaptiveFaviconSvg = `
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none" role="img" aria-label="Lazu">
  <style>
    .l { fill: ${COLORS.graphite}; }
    .s { fill: ${COLORS.graphiteSignal}; }
    .e { fill: ${COLORS.graphiteEcho}; }
    @media (prefers-color-scheme: dark) {
      .l { fill: ${COLORS.paper}; }
      .s { fill: ${COLORS.paperSignal}; }
      .e { fill: ${COLORS.paperEcho}; }
    }
  </style>
  <rect class="l" x="8.5" y="8.5" width="13" height="13"></rect>
  <rect class="l" x="8.5" y="25.5" width="13" height="13"></rect>
  <rect class="l" x="8.5" y="42.5" width="13" height="13"></rect>
  <rect class="l" x="25.5" y="42.5" width="13" height="13"></rect>
  <rect class="l" x="42.5" y="42.5" width="13" height="13"></rect>
  <rect class="e" x="25.5" y="25.5" width="13" height="13"></rect>
  <rect class="s" x="42.5" y="8.5" width="13" height="13"></rect>
</svg>`;

// Bricolage Grotesque 600 opsz=42 outlines for "Lazu" (K2, LOCKED 2026-12-03),
// shaped once by extract-wordmark.py and frozen in wordmark-outlines.json so
// every export is independent of host fonts.
const OUTLINES = JSON.parse(
  readFileSync(resolve(scriptDir, "wordmark-outlines.json"), "utf8"),
);
const WORDMARK_EM = 92;
const WORDMARK_SCALE = WORDMARK_EM / OUTLINES.unitsPerEm;
const WORDMARK_BOUNDS = {
  minX: OUTLINES.bounds.minX * WORDMARK_SCALE,
  minY: -OUTLINES.bounds.maxY * WORDMARK_SCALE,
  maxX: OUTLINES.bounds.maxX * WORDMARK_SCALE,
  maxY: -OUTLINES.bounds.minY * WORDMARK_SCALE,
};
const WORDMARK_CLEARSPACE = 14;
const WORDMARK_VIEWBOX_WIDTH = Math.ceil(
  WORDMARK_BOUNDS.maxX - WORDMARK_BOUNDS.minX + WORDMARK_CLEARSPACE * 2,
);
const WORDMARK_VIEWBOX_HEIGHT = Math.ceil(
  WORDMARK_BOUNDS.maxY - WORDMARK_BOUNDS.minY + WORDMARK_CLEARSPACE * 2,
);

// Primary horizontal lockup on an 80-unit tall canvas:
//   - K2 symbol fills 0..80 (visible 7-block square spans x=10.6..69.4, y=10.6..69.4)
//   - Wordmark cap height = 60.72, baseline at y=69.4 (optically flush with K2 bottom)
const PRIMARY_CLEARSPACE = 10;
const PRIMARY_WORDMARK_X = 88;
const PRIMARY_BASELINE = 69.4;
const PRIMARY_VIEWBOX_WIDTH = Math.ceil(
  PRIMARY_CLEARSPACE +
    PRIMARY_WORDMARK_X +
    WORDMARK_BOUNDS.maxX +
    PRIMARY_CLEARSPACE,
);

// Font outlines are y-up; the canvas is y-down, so the group flips the y axis.
const wordmarkOutline = ({ fill, x = 0, y = 0, scale = 1 }) => `
  <g transform="translate(${x.toFixed(2)} ${y.toFixed(2)}) scale(${(scale * WORDMARK_SCALE).toFixed(6)} ${(-scale * WORDMARK_SCALE).toFixed(6)})" fill="${fill}">
    ${OUTLINES.glyphs
      .map(
        (glyph) =>
          `<path transform="translate(${glyph.x} 0)" d="${glyph.d}"></path>`,
      )
      .join("\n    ")}
  </g>`;

const wordmarkSvg = (fill) => `
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${WORDMARK_VIEWBOX_WIDTH} ${WORDMARK_VIEWBOX_HEIGHT}" role="img" aria-label="Lazu">
  ${wordmarkOutline({
    fill,
    x: WORDMARK_CLEARSPACE - WORDMARK_BOUNDS.minX,
    y: WORDMARK_CLEARSPACE - WORDMARK_BOUNDS.minY,
  })}
</svg>`;

const primarySvg = ({ palette, wordmark }) => `
<svg xmlns="http://www.w3.org/2000/svg" viewBox="-${PRIMARY_CLEARSPACE} 0 ${PRIMARY_VIEWBOX_WIDTH} 80" fill="none" role="img" aria-label="Lazu">
  <svg x="0" y="0" width="80" height="80" viewBox="0 0 64 64">
    ${k2Rects(palette)}
  </svg>
  ${wordmarkOutline({ fill: wordmark, x: PRIMARY_WORDMARK_X, y: PRIMARY_BASELINE })}
</svg>`;

// Scheme B Architectural Slash space lockup: [K2] Lazu / Docs
const DOCS_OUTLINES = OUTLINES.docs;
const DOCS_EM = 64;
const DOCS_SCALE = DOCS_EM / DOCS_OUTLINES.unitsPerEm;
const DOCS_SLASH_X = Math.round(PRIMARY_WORDMARK_X + WORDMARK_BOUNDS.maxX + 26);
const DOCS_LABEL_X = DOCS_SLASH_X + 34;
const DOCS_VIEWBOX_WIDTH = Math.ceil(
  PRIMARY_CLEARSPACE +
    DOCS_LABEL_X +
    DOCS_OUTLINES.bounds.maxX * DOCS_SCALE +
    PRIMARY_CLEARSPACE,
);

const docsLockupSvg = ({ palette, wordmark, slash, space }) => `
<svg xmlns="http://www.w3.org/2000/svg" viewBox="-${PRIMARY_CLEARSPACE} 0 ${DOCS_VIEWBOX_WIDTH} 80" fill="none" role="img" aria-label="Lazu / Docs">
  <svg x="0" y="0" width="80" height="80" viewBox="0 0 64 64">
    ${k2Rects(palette)}
  </svg>
  ${wordmarkOutline({ fill: wordmark, x: PRIMARY_WORDMARK_X, y: PRIMARY_BASELINE })}
  <line x1="${DOCS_SLASH_X + 12}" y1="15" x2="${DOCS_SLASH_X}" y2="71" stroke="${slash}" stroke-width="2.5" stroke-linecap="square"></line>
  <g transform="translate(${DOCS_LABEL_X} ${PRIMARY_BASELINE}) scale(${DOCS_SCALE.toFixed(6)} ${(-DOCS_SCALE).toFixed(6)})" fill="${space}">
    ${DOCS_OUTLINES.glyphs
      .map(
        (glyph) =>
          `<path transform="translate(${glyph.x} 0)" d="${glyph.d}"></path>`,
      )
      .join("\n    ")}
  </g>
</svg>`;

const STACKED_SCALE = 0.78;
const STACKED_WORDMARK_WIDTH =
  (WORDMARK_BOUNDS.maxX + WORDMARK_BOUNDS.minX) * STACKED_SCALE;
const stackedSvg = ({ palette, wordmark }) => `
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 240 248" fill="none" role="img" aria-label="Lazu">
  <svg x="64" y="20" width="112" height="112" viewBox="0 0 64 64">
    ${k2Rects(palette)}
  </svg>
  ${wordmarkOutline({
    fill: wordmark,
    x: (240 - STACKED_WORDMARK_WIDTH) / 2,
    y: 204,
    scale: STACKED_SCALE,
  })}
</svg>`;

const PALETTES = {
  graphite: {
    main: COLORS.graphite,
    signal: COLORS.graphiteSignal,
    echo: COLORS.graphiteEcho,
  },
  paper: {
    main: COLORS.paper,
    signal: COLORS.paperSignal,
    echo: COLORS.paperEcho,
  },
};

const appIcons = {
  // Dark tile (#0A0A0B) + light K2 matrix (primary app icon, iOS, GitHub, X)
  graphite: appTileSvg({
    background: COLORS.darkTile,
    palette: PALETTES.paper,
  }),
  // Light inverse tile (#FFFFFF + #E5E5E5 hairline) + dark K2 matrix
  paper: appTileSvg({
    background: COLORS.lightTile,
    palette: PALETTES.graphite,
    border: true,
  }),
};

const variants = {
  graphite: {
    icon: markSvg(PALETTES.graphite),
    primary: primarySvg({
      palette: PALETTES.graphite,
      wordmark: COLORS.graphite,
    }),
    stacked: stackedSvg({
      palette: PALETTES.graphite,
      wordmark: COLORS.graphite,
    }),
    wordmark: wordmarkSvg(COLORS.graphite),
  },
  paper: {
    icon: markSvg(PALETTES.paper),
    primary: primarySvg({
      palette: PALETTES.paper,
      wordmark: COLORS.paper,
    }),
    stacked: stackedSvg({
      palette: PALETTES.paper,
      wordmark: COLORS.paper,
    }),
    wordmark: wordmarkSvg(COLORS.paper),
  },
};

for (const [tone, assets] of Object.entries(variants)) {
  for (const [kind, svg] of Object.entries(assets)) {
    write(resolve(currentDir, `lazu-${kind}-${tone}.svg`), svg);
  }
}

const docsLockups = {
  graphite: docsLockupSvg({
    palette: PALETTES.graphite,
    wordmark: COLORS.graphite,
    slash: COLORS.graphiteSlash,
    space: COLORS.graphiteSpace,
  }),
  paper: docsLockupSvg({
    palette: PALETTES.paper,
    wordmark: COLORS.paper,
    slash: COLORS.paperSlash,
    space: COLORS.paperSpace,
  }),
};

write(resolve(currentDir, "lazu-docs-graphite.svg"), docsLockups.graphite);
write(resolve(currentDir, "lazu-docs-paper.svg"), docsLockups.paper);
write(resolve(currentDir, "lazu-app-icon-graphite.svg"), appIcons.graphite);
write(resolve(currentDir, "lazu-app-icon-paper.svg"), appIcons.paper);
write(
  resolve(currentDir, "lazu-icon-flat-black.svg"),
  flatIconSvg(COLORS.graphite),
);
write(
  resolve(currentDir, "lazu-icon-flat-white.svg"),
  flatIconSvg("#FFFFFF"),
);
write(resolve(currentDir, "lazu-icon-black.svg"), variants.graphite.icon);
write(resolve(currentDir, "lazu-icon-white.svg"), variants.paper.icon);
write(resolve(currentDir, "lazu-primary-black.svg"), variants.graphite.primary);
write(resolve(currentDir, "lazu-primary-white.svg"), variants.paper.primary);
write(resolve(currentDir, "lazu-stacked-black.svg"), variants.graphite.stacked);
write(resolve(currentDir, "lazu-stacked-white.svg"), variants.paper.stacked);
write(
  resolve(currentDir, "lazu-wordmark-black.svg"),
  variants.graphite.wordmark,
);
write(resolve(currentDir, "lazu-wordmark-white.svg"), variants.paper.wordmark);
write(resolve(currentDir, "lazu-apple-touch-icon.svg"), appIcons.graphite);
write(resolve(scriptDir, "favicon.svg"), adaptiveFaviconSvg);

const webAssetCopies = [
  ["lazu-icon-graphite.svg", variants.graphite.icon],
  ["lazu-icon-paper.svg", variants.paper.icon],
  ["lazu-primary-graphite.svg", variants.graphite.primary],
  ["lazu-primary-paper.svg", variants.paper.primary],
  ["lazu-stacked-graphite.svg", variants.graphite.stacked],
  ["lazu-stacked-paper.svg", variants.paper.stacked],
  ["lazu-wordmark-graphite.svg", variants.graphite.wordmark],
  ["lazu-wordmark-paper.svg", variants.paper.wordmark],
  ["lazu-icon-black.svg", variants.graphite.icon],
  ["lazu-icon-white.svg", variants.paper.icon],
  ["lazu-primary-black.svg", variants.graphite.primary],
  ["lazu-primary-white.svg", variants.paper.primary],
  ["lazu-stacked-black.svg", variants.graphite.stacked],
  ["lazu-stacked-white.svg", variants.paper.stacked],
  ["lazu-wordmark-black.svg", variants.graphite.wordmark],
  ["lazu-wordmark-white.svg", variants.paper.wordmark],
];

for (const [name, svg] of webAssetCopies) {
  write(resolve(webBrandDir, name), svg);
}

// IC3 web favicons: frameless transparent SVGs for crisp browser tabs
write(resolve(webPublicDir, "favicon.svg"), adaptiveFaviconSvg);
write(resolve(webPublicDir, "favicon-graphite.svg"), variants.graphite.icon);
write(resolve(webPublicDir, "favicon-paper.svg"), variants.paper.icon);
write(resolve(webPublicDir, "lazu-icon-graphite.svg"), variants.graphite.icon);
write(resolve(webPublicDir, "lazu-icon-paper.svg"), variants.paper.icon);
write(
  resolve(webPublicDir, "lazu-logo-graphite.svg"),
  variants.graphite.primary,
);
write(resolve(webPublicDir, "lazu-logo-paper.svg"), variants.paper.primary);

write(resolve(docsPublicDir, "favicon.svg"), adaptiveFaviconSvg);
write(resolve(docsPublicDir, "icon-graphite.svg"), variants.graphite.icon);
write(resolve(docsPublicDir, "icon-paper.svg"), variants.paper.icon);
write(resolve(docsPublicDir, "logo.svg"), docsLockups.graphite);
write(resolve(docsPublicDir, "logo-dark.svg"), docsLockups.paper);

const packageSvgCopies = [
  ["lazu-icon-graphite.svg", variants.graphite.icon],
  ["lazu-icon-paper.svg", variants.paper.icon],
  ["lazu-app-icon-graphite.svg", appIcons.graphite],
  ["lazu-app-icon-paper.svg", appIcons.paper],
  ["lazu-primary-graphite.svg", variants.graphite.primary],
  ["lazu-primary-paper.svg", variants.paper.primary],
  ["lazu-docs-graphite.svg", docsLockups.graphite],
  ["lazu-docs-paper.svg", docsLockups.paper],
  ["lazu-stacked-graphite.svg", variants.graphite.stacked],
  ["lazu-stacked-paper.svg", variants.paper.stacked],
  ["lazu-wordmark-graphite.svg", variants.graphite.wordmark],
  ["lazu-wordmark-paper.svg", variants.paper.wordmark],
  ["lazu-apple-touch-icon.svg", appIcons.graphite],
  ["favicon.svg", adaptiveFaviconSvg],
];

for (const [name, svg] of packageSvgCopies) {
  write(resolve(packageSvgDir, name), svg);
}

const renderSvg = (input, output, width, height = width) => {
  ensureDir(dirname(output));
  execFileSync("rsvg-convert", [
    "--output",
    output,
    "--width",
    String(width),
    "--height",
    String(height),
    input,
  ]);
};

// Render paired inverse IC3 app icon / avatar tiles across every size.
for (const tone of ["graphite", "paper"]) {
  const source = resolve(currentDir, `lazu-app-icon-${tone}.svg`);
  const outputDir = resolve(rasterDir, tone);
  for (const size of ICON_SIZES) {
    const output = resolve(outputDir, `lazu-${tone}-${size}.png`);
    renderSvg(source, output, size);
    copy(output, resolve(packagePngDir, `lazu-${tone}-${size}.png`));
  }
}

const graphiteRaster = (size) =>
  resolve(rasterDir, "graphite", `lazu-graphite-${size}.png`);

copy(graphiteRaster(16), resolve(webPublicDir, "favicon-16x16.png"));
copy(graphiteRaster(32), resolve(webPublicDir, "favicon-32x32.png"));
copy(graphiteRaster(48), resolve(webPublicDir, "favicon-48x48.png"));
copy(graphiteRaster(150), resolve(webPublicDir, "mstile-150x150.png"));
copy(graphiteRaster(192), resolve(webPublicDir, "android-chrome-192x192.png"));
copy(graphiteRaster(512), resolve(webPublicDir, "android-chrome-512x512.png"));

const appleTouchSource = resolve(currentDir, "lazu-apple-touch-icon.svg");
const appleTouchRaster = resolve(webPublicDir, "apple-touch-icon.png");
renderSvg(appleTouchSource, appleTouchRaster, 180);
copy(appleTouchRaster, resolve(packagePngDir, "apple-touch-icon.png"));

execFileSync("magick", [
  graphiteRaster(16),
  graphiteRaster(32),
  graphiteRaster(48),
  resolve(webPublicDir, "favicon.ico"),
]);
copy(
  resolve(webPublicDir, "favicon.ico"),
  resolve(packagePngDir, "favicon.ico"),
);

// Primary horizontal lockup rasters (1280w, preserving exact aspect ratio).
const PRIMARY_RASTER_WIDTH = 1280;
const PRIMARY_RASTER_HEIGHT = Math.round(
  (PRIMARY_RASTER_WIDTH * 80) / PRIMARY_VIEWBOX_WIDTH,
);
const primaryGraphite = resolve(currentDir, "lazu-primary-graphite.svg");
const primaryRaster = resolve(rasterDir, "lazu-primary-graphite-1280w.png");
renderSvg(
  primaryGraphite,
  primaryRaster,
  PRIMARY_RASTER_WIDTH,
  PRIMARY_RASTER_HEIGHT,
);
copy(primaryRaster, resolve(webPublicDir, "logo.png"));
copy(primaryRaster, resolve(webPublicDir, "lazu-email-logo.png"));
copy(graphiteRaster(128), resolve(webPublicDir, "lazu-email-mark.png"));
copy(primaryRaster, resolve(webFullDir, "logo-dark.png"));
copy(primaryRaster, resolve(packagePngDir, "lazu-primary-graphite-1280w.png"));

const primaryPaper = resolve(currentDir, "lazu-primary-paper.svg");
const primaryPaperRaster = resolve(rasterDir, "lazu-primary-paper-1280w.png");
renderSvg(
  primaryPaper,
  primaryPaperRaster,
  PRIMARY_RASTER_WIDTH,
  PRIMARY_RASTER_HEIGHT,
);
copy(primaryPaperRaster, resolve(webPublicDir, "lazu-email-logo-paper.png"));
copy(primaryPaperRaster, resolve(packagePngDir, "lazu-primary-paper-1280w.png"));

// Stacked vertical lockup rasters (512w) for square surfaces & press kit.
const stackedGraphite = resolve(currentDir, "lazu-stacked-graphite.svg");
const stackedGraphiteRaster = resolve(rasterDir, "lazu-stacked-graphite-512w.png");
renderSvg(stackedGraphite, stackedGraphiteRaster, 512, Math.round((512 * 248) / 240));
copy(stackedGraphiteRaster, resolve(packagePngDir, "lazu-stacked-graphite-512w.png"));

const stackedPaper = resolve(currentDir, "lazu-stacked-paper.svg");
const stackedPaperRaster = resolve(rasterDir, "lazu-stacked-paper-512w.png");
renderSvg(stackedPaper, stackedPaperRaster, 512, Math.round((512 * 248) / 240));
copy(stackedPaperRaster, resolve(packagePngDir, "lazu-stacked-paper-512w.png"));

// The share image is designed in social/lazu-og-1200x630.html and rendered to
// PNG by hand (see that file). After replacing it, set the new ?v= hash in
// internal/publicsite OGImagePath, apps/web/scripts/generate-static-pages.mjs
// and apps/docs/scripts/postbuild-geo.ts (TestShareImageVersion checks them).
// This script only distributes the committed PNG.
const ogRaster = resolve(socialDir, "lazu-og-1200x630.png");
copy(ogRaster, resolve(webPublicDir, "og-image.png"));
copy(ogRaster, resolve(packagePngDir, "lazu-og-1200x630.png"));

console.log(
  `Generated K2 + IC3 logo system: ${ICON_SIZES.length} sizes × 2 inverse tiles, frameless adaptive favicons, Web, Docs, download package, PWA and OG assets.`,
);
