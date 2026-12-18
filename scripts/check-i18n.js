#!/usr/bin/env node
// Checks the UI translations (run with `npm run test:i18n`, also part of CI):
//  - every language file has exactly the same keys as en.json
//  - every language uses the same {{placeholders}} as en.json
//  - no value is empty
//  - every key used in the source (t("...") / i18n.t("...") / i18nKey="...")
//    exists in en.json; keys must be string literals so they can be checked
//  - every language file is registered in ui/App/i18n.js
// Keys in en.json that the source never uses are reported as warnings.
const fs = require("fs");
const path = require("path");

const root = path.join(__dirname, "..");
const localesDir = path.join(root, "ui", "App", "locales");
const srcDir = path.join(root, "ui");
const errors = [];
const warnings = [];

const flatten = (obj, prefix = "", out = {}) => {
    for (const [k, v] of Object.entries(obj)) {
        const key = prefix ? `${prefix}.${k}` : k;
        if (v && typeof v === "object" && !Array.isArray(v)) {
            flatten(v, key, out);
        } else {
            out[key] = v;
        }
    }
    return out;
};

const placeholders = (s) => [...String(s).matchAll(/{{\s*([\w.]+)\s*}}/g)].map(m => m[1]).sort().join(",");

const tags = (s) => [...String(s).matchAll(/<\/?\s*(\w+)\s*\/?>/g)].map(m => m[0].replace(/\s+/g, "")).sort().join(",");

const files = fs.readdirSync(localesDir).filter(f => f.endsWith(".json")).sort();
if (!files.includes("en.json")) {
    console.error("ui/App/locales/en.json is missing");
    process.exit(1);
}

const locales = {};
for (const f of files) {
    try {
        locales[f.replace(/\.json$/, "")] = flatten(JSON.parse(fs.readFileSync(path.join(localesDir, f), "utf8")));
    } catch (e) {
        errors.push(`${f}: invalid JSON: ${e.message}`);
    }
}
const en = locales.en || {};

for (const [lang, dict] of Object.entries(locales)) {
    if (lang === "en") continue;
    for (const key of Object.keys(en)) {
        if (!(key in dict)) errors.push(`${lang}.json: missing key "${key}"`);
    }
    for (const key of Object.keys(dict)) {
        if (key in en && tags(dict[key]) !== tags(en[key])) {
            errors.push(`${lang}.json: "${key}" uses different markup tags (<0>, <code>, ...) than en.json`);
        }
    }
    for (const key of Object.keys(dict)) {
        if (!(key in en)) errors.push(`${lang}.json: key "${key}" does not exist in en.json`);
    }
    for (const key of Object.keys(dict)) {
        if (key in en && placeholders(dict[key]) !== placeholders(en[key])) {
            errors.push(`${lang}.json: "${key}" uses different {{placeholders}} than en.json`);
        }
    }
}
for (const [lang, dict] of Object.entries(locales)) {
    for (const [key, value] of Object.entries(dict)) {
        if (typeof value !== "string" || value.trim() === "") {
            errors.push(`${lang}.json: "${key}" is empty or not a string`);
        }
    }
}

// registered in i18n.js?
const i18nSource = fs.readFileSync(path.join(srcDir, "App", "i18n.js"), "utf8");
for (const lang of Object.keys(locales)) {
    if (!i18nSource.includes(`./locales/${lang}.json`)) {
        errors.push(`${lang}.json is not imported in ui/App/i18n.js`);
    }
}

// keys used in the source
const walk = (dir) => fs.readdirSync(dir, {withFileTypes: true}).flatMap(e => {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) return e.name === "locales" || e.name === "node_modules" ? [] : walk(p);
    return /\.(js|jsx)$/.test(e.name) ? [p] : [];
});

const used = new Map();
const literal = /(?<![\w$.])(?:i18n\.)?t\(\s*(["'])((?:(?!\1).)+)\1/g;
const literalMember = /\bi18n\.t\(\s*(["'])((?:(?!\1).)+)\1/g;
const i18nKeyAttr = /i18nKey=(["'])((?:(?!\1).)+)\1/g;
const dynamic = /(?<![\w$.])(?:i18n\.)?t\(\s*(?!["'])[^)\s]/g;
for (const file of walk(srcDir)) {
    const text = fs.readFileSync(file, "utf8");
    const rel = path.relative(root, file);
    for (const re of [literal, literalMember, i18nKeyAttr]) {
        for (const m of text.matchAll(re)) {
            if (!used.has(m[2])) used.set(m[2], rel);
        }
    }
    for (const m of text.matchAll(dynamic)) {
        const line = text.slice(0, m.index).split("\n").length;
        // t(`literal`) without ${} is fine, everything else cannot be checked
        const rest = text.slice(m.index, m.index + 200);
        if (/^[\w.]*t\(\s*`[^`$]*`/.test(rest)) {
            const k = rest.match(/`([^`$]*)`/)[1];
            if (!used.has(k)) used.set(k, rel);
            continue;
        }
        errors.push(`${rel}:${line}: t() called with a non-literal key; use string literals so the key can be checked`);
    }
}
for (const [key, file] of used) {
    if (!(key in en)) errors.push(`${file}: key "${key}" is used but missing in en.json`);
}
for (const key of Object.keys(en)) {
    if (!used.has(key)) warnings.push(`en.json: key "${key}" is not used in the source`);
}

warnings.forEach(w => console.warn(`warning: ${w}`));
if (errors.length > 0) {
    errors.forEach(e => console.error(`error: ${e}`));
    console.error(`\ni18n check failed: ${errors.length} problem(s)`);
    process.exit(1);
}
console.log(`i18n check passed: ${Object.keys(locales).length} languages (${Object.keys(locales).join(", ")}), ${Object.keys(en).length} keys, ${used.size} keys used in the source`);
