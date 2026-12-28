// Generate immutable data from a reviewed SGLang checkout. The upstream
// rendering code runs here only, never on a Models server or in the UI.
import { readFileSync, readdirSync, writeFileSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const root = process.argv[2];
const revision = "b76aad3ec641aa5146c8bdc84e14c311d7cc5b01";
if (!root || execFileSync("git", ["-C", root, "rev-parse", "HEAD"], {encoding: "utf8"}).trim() !== revision)
  throw Error("Check out SGLang " + revision);
const docs = join(root, "docs");
const snippets = join(docs, "src/snippets");
const source = readFileSync(join(snippets, "_deployment.jsx"), "utf8");
const start = source.indexOf("// ==== COMMAND ENGINE ====");
const end = source.indexOf("// ==== end COMMAND ENGINE ====");
if (start < 0 || end < start) throw Error("Cookbook engine changed");
const engine = new Function("config", source.slice(start, end) +
  "return { initialDynamicSelection, normalizeDynamicSelection, renderCommand, findCell, cellVerifyStatus, validateSelection, matchDimSpecs, resolveDimOptions, optionDisabled, HARDWARE_CATALOG }");

function* pages(dir) {
  for (const entry of readdirSync(dir, {withFileTypes: true})) {
    const file = join(dir, entry.name);
    if (entry.isDirectory()) yield* pages(file);
    else if (file.endsWith(".mdx")) yield file;
  }
}

// Some pages use a function instead of a table. Walk the actual selectors
// so changing a device also applies the author's dependent defaults.
function* selections(config, e) {
  if (!config.resolveCommand) {
    for (const cell of config.cells ?? []) {
      if (cell.pd || cell.redirect || cell.nnodes > 1) continue;
      yield e.validateSelection(config.cells, cell.match);
    }
    return;
  }
  const initial = e.initialDynamicSelection();
  for (const hw of config.supportedHardware ?? []) {
    const base = e.normalizeDynamicSelection(initial, "hw", hw);
    if (base.hw !== hw) continue;
    yield base;
    for (const dim of e.matchDimSpecs) {
      if (dim.kind === "text" || dim.kind === "multi") continue;
      for (const opt of e.resolveDimOptions(dim, base)) {
        if (e.optionDisabled(opt, base)) continue;
        const sel = e.normalizeDynamicSelection(base, dim.id, opt.id);
        if (sel.hw === hw) yield sel;
      }
    }
  }
}

const entries = new Map();
const failures = [];
for (const page of pages(join(docs, "cookbook/autoregressive"))) {
  const mdx = readFileSync(page, "utf8");
  const name = mdx.match(/import\s*\{\s*config\s*\}\s*from\s*"\/src\/snippets\/configs\/([^"]+)"/)?.[1];
  if (!name || !mdx.includes("<Deployment")) continue;
  const url = "https://docs.sglang.io/" + relative(docs, page).replace(/\.mdx$/, "");
  try {
    const js = readFileSync(join(snippets, "configs", name), "utf8");
    const {config} = await import("data:text/javascript," + encodeURIComponent(js));
    const e = engine(config);
    const hardware = [...(config.hardware ?? []), ...Object.values(e.HARDWARE_CATALOG).flat()];
    for (const sel of selections(config, e)) {
      const cell = e.findCell(config.cells, sel);
      const command = e.renderCommand(cell, sel, {}, "python").split("\n")
        .filter(line => !line.trim().startsWith("#")).join("\n").replace(/\\\s*\n/g, " ").trim();
      const id = command.match(/\bsglang serve\s+.*?--model-path[ =]+([\w.-]+\/[\w.-]+)/s)?.[1];
      if (!id || /--(?:nnodes|node-rank|dist-init-addr|disaggregation-mode)\b|\{\{|<\w+>/.test(command)) continue;
      const label = hardware.find(h => h.id === sel.hw)?.label ?? sel.hw;
      // Preserve the original selector key as well as the display label.
      // Some upstream pages use different names for the same hardware.
      const target = sel.hw;
      const images = config.dockerImages ?? {};
      const docker_image = images[`${sel.hw}|${sel.variant}|${sel.quant}`] ||
        images[`${sel.variant}|${sel.quant}`] || images[`${sel.hw}|${sel.quant}|${sel.strategy}`] ||
        images[`${sel.hw}|${sel.quant}`] || images[sel.hw];
      const key = [id, sel.hw, command].join("|");
      entries.set(key,{id,hardware:label,target,url,docker_image,command});
    }
  } catch (err) {
    failures.push(name + " " + err.message);
  }
}
if (failures.length) throw Error(failures.join("\n"));
// The Cookbook renders shell syntax. Tokenize once at export time and
// publish only argument arrays. The server never evaluates a command.
const recipes = JSON.parse(execFileSync("python3", ["-c", `
import json, shlex, sys
items = json.load(sys.stdin)
for item in items:
    item["argv"] = shlex.split(item.pop("command"))
json.dump(items, sys.stdout)
`], {input:JSON.stringify([...entries.values()]),maxBuffer:8*1024*1024}));
if (!recipes.length) throw Error("No recipes");
console.log(recipes.length, "recipes for", new Set(recipes.map(r => r.id)).size, "checkpoints");
writeFileSync(fileURLToPath(new URL("../backend/cookbook.json", import.meta.url)),
  JSON.stringify({revision,recipes},null,2) + "\n");
