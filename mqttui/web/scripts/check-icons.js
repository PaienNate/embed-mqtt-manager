#!/usr/bin/env node
// Fail fast when a template uses an Element UI icon class that the prebuilt
// Element theme (public/static/theme/*/index.css, copied from redisui/ARDM)
// does not carry. Without this check the button silently renders as an empty
// square (that is how el-icon-s-grid and el-icon-switch-button slipped in).
const fs = require('fs');
const path = require('path');

const ROOT = path.join(__dirname, '..');
const SRC = path.join(ROOT, 'src');
const THEME_CSS = path.join(ROOT, 'public/static/theme/light/index.css');

function walk(dir, exts, out) {
  fs.readdirSync(dir, { withFileTypes: true }).forEach((entry) => {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      walk(full, exts, out);
      return;
    }
    if (exts.some((ext) => entry.name.endsWith(ext))) {
      out.push(full);
    }
  });
  return out;
}

const files = walk(SRC, ['.vue', '.js'], []);
const used = new Set();
files.forEach((file) => {
  const text = fs.readFileSync(file, 'utf8');
  const matches = text.match(/el-icon-[a-z0-9-]+/g) || [];
  matches.forEach((name) => used.add(name.replace('el-icon-', '')));
});

const theme = fs.readFileSync(THEME_CSS, 'utf8');
const available = new Set((theme.match(/\.el-icon-([a-z0-9-]+):before/g) || []).map((m) => m.split('.el-icon-')[1].replace(':before', '')));

const missing = [...used].filter((name) => !available.has(name)).sort();
if (missing.length) {
  console.error('Icon classes without a glyph in the Element theme:');
  missing.forEach((name) => console.error('  - el-icon-' + name));
  console.error('Use an inline SVG or one of: ' + [...available].sort().join(', '));
  process.exit(1);
}
console.log('check-icons: ' + used.size + ' icons, all available');
