#!/usr/bin/env node
// Documentation checks, run by `npm run test:docs` and CI:
//  1. every flag, environment variable and conf.json key defined in
//     src/bootstrap/config.go is documented in docs/configuration.md
//  2. relative links in README.md, docker/README.md and docs/*.md resolve
//     (also CHANGELOG.md; file exists, and #anchor exists in the target markdown file)
const fs = require('fs');
const path = require('path');

const root = path.resolve(__dirname, '..');
const errors = [];

function between(src, startRe, endRe) {
    const m = startRe.exec(src);
    if (!m) throw new Error('cannot find ' + startRe);
    const rest = src.slice(m.index + m[0].length);
    const e = endRe.exec(rest);
    if (!e) throw new Error('cannot find end ' + endRe);
    return rest.slice(0, e.index);
}

// ---- 1. configuration coverage -------------------------------------------
const configGo = fs.readFileSync(path.join(root, 'src/bootstrap/config.go'), 'utf8');
const doc = fs.readFileSync(path.join(root, 'docs/configuration.md'), 'utf8');

const flagsBlock = between(configGo, /type Flags struct \{/, /\n\}/);
const configBlock = between(configGo, /type Config struct \{/, /\n\}/);

const wanted = [];
for (const m of flagsBlock.matchAll(/`([^`]*)`/g)) {
    const tag = m[1];
    const long = /long:"([^"]+)"/.exec(tag);
    const env = /env:"([^"]+)"/.exec(tag);
    if (long) wanted.push({kind: 'flag', text: '--' + long[1]});
    if (env) wanted.push({kind: 'environment variable', text: env[1]});
}
for (const m of configBlock.matchAll(/`json:"([^",]+)[^"]*"`/g)) {
    if (m[1] === '-') continue;
    wanted.push({kind: 'conf.json key', text: m[1]});
}
if (wanted.length < 30) {
    errors.push(`parsed only ${wanted.length} settings from config.go, the parser needs an update`);
}
for (const w of wanted) {
    // must appear as inline code: `text`
    if (!doc.includes('`' + w.text + '`')) {
        errors.push(`docs/configuration.md: missing ${w.kind} \`${w.text}\` (defined in src/bootstrap/config.go)`);
    }
}

// ---- 2. relative links -----------------------------------------------------
function walk(dir) {
    return fs.readdirSync(dir, {withFileTypes: true}).flatMap(e =>
        e.isDirectory() ? walk(path.join(dir, e.name)) : [path.join(dir, e.name)]);
}
const mdFiles = [path.join(root, 'README.md'), path.join(root, 'docker/README.md'), path.join(root, 'CHANGELOG.md'),
    ...walk(path.join(root, 'docs')).filter(f => f.endsWith('.md'))];

function slug(heading) {
    return heading.trim().toLowerCase()
        .replace(/`/g, '')
        .replace(/[^\p{L}\p{N}\s_-]/gu, '')
        .replace(/\s/g, '-');
}
const anchorCache = {};
function anchors(file) {
    if (!anchorCache[file]) {
        const set = new Set();
        let fence = false;
        for (const line of fs.readFileSync(file, 'utf8').split(/\r?\n/)) {
            if (/^\s*```/.test(line)) { fence = !fence; continue; }
            const m = !fence && /^#{1,6}\s+(.*)$/.exec(line);
            if (m) set.add(slug(m[1]));
        }
        anchorCache[file] = set;
    }
    return anchorCache[file];
}

for (const file of mdFiles) {
    let text = fs.readFileSync(file, 'utf8').replace(/```[\s\S]*?```/g, '');
    text = text.replace(/`[^`\n]*`/g, '');
    for (const m of text.matchAll(/\]\(([^)\s]+)\)/g)) {
        const target = m[1];
        if (/^[a-z][a-z0-9+.-]*:/i.test(target)) continue; // http:, mailto:
        const [p, hash] = target.split('#');
        const resolved = p === '' ? file : path.resolve(path.dirname(file), p);
        const rel = path.relative(root, file);
        if (!fs.existsSync(resolved)) {
            errors.push(`${rel}: broken link (${target}): ${path.relative(root, resolved)} does not exist`);
            continue;
        }
        if (hash && resolved.endsWith('.md') && !anchors(resolved).has(hash.toLowerCase())) {
            errors.push(`${rel}: broken anchor (${target}): no such heading in ${path.relative(root, resolved)}`);
        }
    }
}

if (errors.length) {
    console.error(`docs check failed (${errors.length} problems):`);
    for (const e of errors) console.error('  - ' + e);
    process.exit(1);
}
console.log(`docs check ok: ${wanted.length} settings documented, links in ${mdFiles.length} files resolve`);
