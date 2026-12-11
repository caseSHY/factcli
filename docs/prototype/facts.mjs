// facts.mjs — 原型：一份事实表 → 多个文件的同名字段保持一致
// 用法: node facts.mjs facts.json [--check] [--dry-run]
// 关键点：不重新序列化文件，而是"定位字节区间 + 原地替换"，因此注释/缩进/顺序全保留
import { readFile, writeFile } from 'node:fs/promises';
import path from 'node:path';

const argv = process.argv.slice(2);
const MODE = argv.includes('--check') ? 'check' : argv.includes('--dry-run') ? 'dry-run' : 'write';
const cfgPath = path.resolve(argv.find((a) => !a.startsWith('--')) ?? 'facts.json');
const cfg = JSON.parse(await readFile(cfgPath, 'utf8'));
const root = path.dirname(cfgPath);
const facts = cfg.facts ?? {};

/* ---------- 极简 JSON5 扫描器：只做定位，不做解析 ---------- */
const WS = /\s/;
function skipTrivia(t, i) {
  for (;;) {
    while (i < t.length && (WS.test(t[i]) || t[i] === '\uFEFF')) i++;
    if (t[i] === '/' && t[i + 1] === '/') {
      const n = t.indexOf('\n', i);
      if (n < 0) return t.length;
      i = n + 1;
    } else if (t[i] === '/' && t[i + 1] === '*') {
      const e = t.indexOf('*/', i + 2);
      if (e < 0) return t.length;
      i = e + 2;
    } else return i;
  }
}
function readString(t, i) {
  const q = t[i], start = i++;
  let out = '';
  while (i < t.length) {
    const c = t[i];
    if (c === '\\') {
      const n = t[i + 1];
      out += n === 'n' ? '\n' : n === 't' ? '\t' : n === 'u' ? String.fromCharCode(parseInt(t.slice(i + 2, i + 6), 16)) : n;
      i += n === 'u' ? 6 : 2;
      continue;
    }
    if (c === q) return { value: out, end: i + 1, quoted: true, quote: q, start };
    out += c; i++;
  }
  throw new Error(`unterminated string at ${start}`);
}
function readKey(t, i) {
  if (t[i] === '"' || t[i] === "'") return readString(t, i);
  const start = i;
  while (i < t.length && /[A-Za-z0-9_$]/.test(t[i])) i++;
  if (i === start) throw new Error(`bad key at ${start}`);
  return { value: t.slice(start, i), end: i };
}
function endOfPrimitive(t, i) {
  while (i < t.length && !/[,}\]\n\r]/.test(t[i])) {
    if (t[i] === '/' && (t[i + 1] === '/' || t[i + 1] === '*')) break;
    i++;
  }
  return i;
}
function skipValue(t, i) {
  i = skipTrivia(t, i);
  const c = t[i];
  if (c === '{' || c === '[') {
    const close = c === '{' ? '}' : ']';
    let depth = 0;
    while (i < t.length) {
      const ch = t[i];
      if (ch === '"' || ch === "'") { i = readString(t, i).end; continue; }
      if (ch === '/' && (t[i + 1] === '/' || t[i + 1] === '*')) { i = skipTrivia(t, i); continue; }
      if (ch === c) depth++;
      else if (ch === close) { depth--; if (depth === 0) return i + 1; }
      i++;
    }
    return t.length;
  }
  if (c === '"' || c === "'") return readString(t, i).end;
  return endOfPrimitive(t, i);
}

/* ---------- 路径定位：a.b、arr[0]、arr[key=value] ---------- */
function parsePath(p) {
  const out = [];
  for (const part of p.split('.')) {
    const m = /^([^[\]]+)(?:\[([^\]]*)\])?$/.exec(part);
    if (!m) throw new Error(`bad path segment: ${part}`);
    out.push({ name: m[1] });
    if (m[2] !== undefined) {
      const sel = m[2];
      const kv = /^([^=]+)=(.+)$/.exec(sel);
      if (kv) out.push({ match: kv[1].trim(), value: kv[2].trim() });
      else if (sel.startsWith('#')) out.push({ index: Number(sel.slice(1)) });
      else out.push({ match: 'name', value: sel }); // 裸名：匹配元素的 name 字段
    }
  }
  return out;
}
function rawOf(t, range) {
  let s = t.slice(range.start, range.end).trim();
  if ((s[0] === '"' || s[0] === "'") && s.at(-1) === s[0]) s = s.slice(1, -1);
  return s;
}
function locate(t, segs, i) {
  i = skipTrivia(t, i);
  const c = t[i];
  if (c === '{') {
    i++;
    for (;;) {
      i = skipTrivia(t, i);
      if (t[i] === '}') return null;
      const k = readKey(t, i);
      i = skipTrivia(t, k.end);
      if (t[i] !== ':') throw new Error(`expected ':' near ${i}`);
      i = skipTrivia(t, i + 1);
      if (k.value === segs[0].name) {
        const hit = segs.length === 1 ? { start: i, end: skipValue(t, i) } : locate(t, segs.slice(1), i);
        if (hit) return hit;
      }
      i = skipTrivia(t, skipValue(t, i));
      if (t[i] === ',') i++;
    }
  }
  if (c === '[') {
    const sel = segs[0];
    if (sel.match) {
      i++;
      for (;;) {
        i = skipTrivia(t, i);
        if (t[i] === ']') return null;
        const probe = locate(t, [{ name: sel.match }], i);
        if (probe && rawOf(t, probe) === sel.value) {
          const hit = segs.length === 1 ? { start: i, end: skipValue(t, i) } : locate(t, segs.slice(1), i);
          if (hit) return hit;
        }
        i = skipTrivia(t, skipValue(t, i));
        if (t[i] === ',') i++;
      }
    }
    if (sel.index !== undefined) {
      i++;
      let n = 0;
      for (;;) {
        i = skipTrivia(t, i);
        if (t[i] === ']') return null;
        if (n === sel.index) return segs.length === 1 ? { start: i, end: skipValue(t, i) } : locate(t, segs.slice(1), i);
        i = skipTrivia(t, skipValue(t, i));
        if (t[i] === ',') i++;
        n++;
      }
    }
  }
  return null;
}

/* ---------- 解析值 + 生成替换文本 ---------- */
function resolve(v) {
  if (typeof v !== 'string') return v;
  return v.replace(/\$([A-Za-z_][A-Za-z0-9_]*)/g, (m, k) => (k in facts ? String(facts[k]) : m));
}
function serialize(value, quote) {
  if (typeof value === 'string') {
    const body = value.replace(/\\/g, '\\\\').replace(new RegExp(quote, 'g'), '\\' + quote);
    return quote + body + quote;
  }
  return String(value);
}

const results = [];
for (const t of cfg.targets) {
  const file = path.resolve(root, t.file);
  const text = await readFile(file, 'utf8');
  const edits = [];
  if (t.path) {
    const range = locate(text, parsePath(t.path), 0);
    if (!range) { results.push({ t, file, status: 'missing' }); continue; }
    const token = text.slice(range.start, range.end);
    const quote = /^['"]/.test(token) ? token[0] : '"';
    edits.push({ ...range, next: serialize(resolve(t.value), quote), prev: token });
  } else if (t.regex) {
    const re = new RegExp(t.regex, 'g');
    let m, found = 0;
    while ((m = re.exec(text))) {
      const g = m[1] !== undefined ? 1 : 0;
      const start = m.index + (g === 1 ? m[0].indexOf(m[1]) : 0);
      edits.push({ start, end: start + m[g].length, prev: m[g], next: String(resolve(t.value)) });
      found++;
      if (!re.global) break;
    }
    if (!found) { results.push({ t, file, status: 'missing' }); continue; }
  }
  edits.sort((a, b) => b.start - a.start);
  let next = text;
  for (const e of edits) next = next.slice(0, e.start) + e.next + next.slice(e.end);
  const changed = next !== text;
  results.push({ t, file, status: changed ? 'drift' : 'ok', next, prev: text, edits });
}

/* ---------- 输出 ---------- */
let bad = 0;
const files = new Map();
for (const r of results) {
  const rel = path.relative(root, r.file);
  if (r.status === 'missing') { console.log(`?? ${rel}  ${r.t.path ?? r.t.regex}  (未找到定位点)`); bad++; continue; }
  if (r.status === 'ok') continue;
  bad++;
  if (r.edits) for (const e of r.edits) console.log(`!= ${rel}  ${r.t.path ?? r.t.regex}\n     ${e.prev}  ->  ${e.next}`);
  files.set(r.file, r);
}
if (MODE === 'check') {
  console.log(bad ? `${bad} 处不一致（--check 失败）` : '所有字段一致');
  process.exit(bad ? 1 : 0);
}
for (const [file, r] of files) {
  if (MODE === 'write') { await writeFile(file, r.next, 'utf8'); console.log(`ok ${path.relative(root, file)}`); }
}
console.log(`${MODE === 'dry-run' ? 'dry-run: ' : ''}${files.size} 个文件需要更新，${results.length} 个目标`);
