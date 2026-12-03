import { access, copyFile, mkdir, readFile, writeFile } from "node:fs/promises";
import { relative, resolve } from "node:path";
import process from "node:process";

const docsRoot = resolve(import.meta.dirname, "..");
const repoRoot = resolve(docsRoot, "../..");
const sources = ["colors.css", "data-viz.css", "ui.css", "public-web.css"].map(
  (file) => resolve(repoRoot, "brand/tokens", file),
);
const output = resolve(docsRoot, "public/brand.generated.css");
const publicFonts = resolve(docsRoot, "public/fonts");
const fonts = [
  {
    source: resolve(
      repoRoot,
      "brand/assets/fonts/geist-latin-wght-normal.woff2",
    ),
    output: "geist-latin-wght-normal.woff2",
  },
  {
    source: resolve(
      repoRoot,
      "brand/assets/fonts/geist-mono-latin-wght-normal.woff2",
    ),
    output: "geist-mono-latin-wght-normal.woff2",
  },
];
const chunks = await Promise.all(sources.map((file) => readFile(file, "utf8")));
// Font URLs stay relative: they resolve against this stylesheet's own URL
// (/docs/brand.generated.css), so the docs work under the /docs base path.
const generated = [
  "/* GENERATED from brand/tokens. Run npm run brand:sync; do not edit. */",
  '@font-face{font-family:"Geist";font-style:normal;font-display:swap;font-weight:100 900;src:url("fonts/geist-latin-wght-normal.woff2") format("woff2-variations")}',
  '@font-face{font-family:"Geist Mono";font-style:normal;font-display:swap;font-weight:100 900;src:url("fonts/geist-mono-latin-wght-normal.woff2") format("woff2-variations")}',
  ...chunks.map(
    (chunk, index) =>
      `\n/* source: ${relative(repoRoot, sources[index])} */\n${chunk.trim()}\n`,
  ),
].join("\n");

if (process.argv.includes("--check")) {
  const current = await readFile(output, "utf8").catch(() => "");
  if (current !== generated) {
    console.error(
      `Brand token drift: ${relative(repoRoot, output)}. Run \`cd apps/docs && npm run brand:sync\` and commit the result.`,
    );
    process.exit(1);
  }
  await Promise.all(
    fonts.map((font) => access(resolve(publicFonts, font.output))),
  );
  console.log("Docs Brand token check passed.");
} else {
  await mkdir(publicFonts, { recursive: true });
  await Promise.all(
    fonts.map((font) =>
      copyFile(font.source, resolve(publicFonts, font.output)),
    ),
  );
  await writeFile(output, generated);
  console.log(`Synced Brand tokens to ${relative(repoRoot, output)}.`);
}
