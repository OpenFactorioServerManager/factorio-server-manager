#!/usr/bin/env node
// Checks that the version strings agree across the files that carry one:
//   package.json, package-lock.json (root + packages[""]), docker/Dockerfile (MANAGER_VERSION)
//   and the newest "## [x.y.z]" heading of CHANGELOG.md.
// Usage: node scripts/check-version.js [expected-version-or-tag]
// The optional argument (e.g. the pushed tag in the release workflow) must equal that version too.
const fs = require('fs');
const path = require('path');

const root = path.resolve(__dirname, '..');
const read = f => fs.readFileSync(path.join(root, f), 'utf8');
const found = {};

const pkg = JSON.parse(read('package.json'));
found['package.json'] = pkg.version;
const lock = JSON.parse(read('package-lock.json'));
found['package-lock.json'] = lock.version;
found['package-lock.json (packages[""])'] = lock.packages && lock.packages[''] && lock.packages[''].version;

const docker = /^\s*MANAGER_VERSION=([^\s\\]+)/m.exec(read('docker/Dockerfile'));
found['docker/Dockerfile (MANAGER_VERSION)'] = docker && docker[1];

const changelog = /^## \[(\d+\.\d+\.\d+[^\]]*)\]/m.exec(read('CHANGELOG.md'));
found['CHANGELOG.md (newest section)'] = changelog && changelog[1];

const expected = process.argv[2];
if (expected) found['expected (argument/tag)'] = expected.replace(/^refs\/tags\//, '').replace(/^v/, '');

const values = new Set(Object.values(found));
const semver = /^\d+\.\d+\.\d+$/;
let bad = values.size !== 1 || ![...values].every(v => typeof v === 'string' && semver.test(v));
for (const [k, v] of Object.entries(found)) console.log(`${bad ? '  ' : ''}${k}: ${v}`);
if (bad) {
    console.error('version check failed: the version strings above do not agree (or are not x.y.z)');
    process.exit(1);
}
console.log(`version check ok: ${[...values][0]}`);
