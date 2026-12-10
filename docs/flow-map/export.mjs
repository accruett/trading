// Exports flow-map.html to a static flow-map.svg for the README.
// Run from the repo root: node docs/flow-map/export.mjs (or make flowmap)
// Needs web/node_modules (npm install in web/) for jsdom.
import { readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";

const require = createRequire(new URL("../../web/package.json", import.meta.url));
const { JSDOM } = require("jsdom");

const dir = new URL(".", import.meta.url);
const html = readFileSync(new URL("flow-map.html", dir), "utf8");
const dom = new JSDOM(html, { runScripts: "dangerously" });
const doc = dom.window.document;

const svg = doc.getElementById("map");
const style = doc.createElementNS("http://www.w3.org/2000/svg", "style");
style.textContent = doc.querySelector("style").textContent;
const bg = doc.createElementNS("http://www.w3.org/2000/svg", "rect");
bg.setAttribute("width", "100%");
bg.setAttribute("height", "100%");
bg.setAttribute("style", "fill: var(--bg)");
svg.prepend(bg);
svg.prepend(style);
svg.setAttribute("xmlns", "http://www.w3.org/2000/svg");

writeFileSync(new URL("flow-map.svg", dir), svg.outerHTML + "\n");
console.log("wrote docs/flow-map/flow-map.svg");
