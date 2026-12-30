import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const SRC_ROOT = path.resolve(__dirname, '../src');

type LayerName = 'core' | 'infra' | 'services' | 'hooks' | 'components' | 'entry';

const LAYER_RANK: Record<LayerName, number> = {
  core: 0,
  infra: 1,
  services: 2,
  hooks: 3,
  components: 4,
  entry: 5,
};

function classifyLayer(relPosix: string): LayerName {
  if (relPosix === 'types.ts' || relPosix === 'utils.ts') return 'core';
  if (
    relPosix === 'api.ts' ||
    relPosix === 'ws.ts' ||
    relPosix === 'db.ts' ||
    relPosix === 'accounts.ts' ||
    relPosix === 'desktop.ts'
  ) {
    return 'infra';
  }
  if (relPosix.startsWith('services/')) return 'services';
  if (relPosix.startsWith('hooks/')) return 'hooks';
  if (relPosix.startsWith('components/')) return 'components';
  return 'entry';
}

function walkSourceFiles(dir: string): string[] {
  const out: string[] = [];
  for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, ent.name);
    if (ent.isDirectory()) {
      out.push(...walkSourceFiles(full));
    } else if (ent.isFile() && /\.(ts|tsx)$/.test(ent.name)) {
      out.push(full);
    }
  }
  return out;
}

function resolveImport(fromFile: string, spec: string): string | null {
  if (!spec.startsWith('.')) return null;
  const base = path.resolve(path.dirname(fromFile), spec);
  const candidates = [
    base,
    `${base}.ts`,
    `${base}.tsx`,
    path.join(base, 'index.ts'),
    path.join(base, 'index.tsx'),
  ];
  for (const c of candidates) {
    if (fs.existsSync(c) && fs.statSync(c).isFile()) {
      return path.relative(SRC_ROOT, c).split(path.sep).join('/');
    }
  }
  return null;
}

function parseLocalImports(filePath: string, content: string): string[] {
  const specs: string[] = [];
  const patterns = [
    /(?:import|export)\s+(?:type\s+)?(?:[\s\S]*?\s+from\s+)?['"](\.[^'"]+)['"]/g,
    /import\(\s*['"](\.[^'"]+)['"]\s*\)/g,
  ];
  for (const re of patterns) {
    let m: RegExpExecArray | null;
    while ((m = re.exec(content)) !== null) {
      const resolved = resolveImport(filePath, m[1]);
      if (resolved) specs.push(resolved);
    }
  }
  return Array.from(new Set(specs));
}

describe('Web architecture DAG & layer boundaries', () => {
  const files = walkSourceFiles(SRC_ROOT);
  const graph = new Map<string, string[]>();
  const contents = new Map<string, string>();

  for (const full of files) {
    const rel = path.relative(SRC_ROOT, full).split(path.sep).join('/');
    const txt = fs.readFileSync(full, 'utf8');
    contents.set(rel, txt);
    graph.set(rel, parseLocalImports(full, txt));
  }

  it('enforces strict unidirectional layer hierarchy (core -> infra -> services -> hooks -> components -> entry)', () => {
    const violations: string[] = [];
    for (const [src, deps] of graph.entries()) {
      const srcLayer = classifyLayer(src);
      for (const dep of deps) {
        const depLayer = classifyLayer(dep);
        if (LAYER_RANK[depLayer] > LAYER_RANK[srcLayer]) {
          violations.push(`${src} (${srcLayer}) must not import higher layer ${dep} (${depLayer})`);
        }
      }
    }
    assert.deepEqual(violations, []);
  });

  it('forbids UI components, hooks, and App.tsx from bypassing services/ to call infra (api/db/ws/accounts/desktop) or raw fetch()', () => {
    const violations: string[] = [];
    for (const [src, deps] of graph.entries()) {
      const layer = classifyLayer(src);
      if (layer !== 'components' && layer !== 'hooks' && src !== 'App.tsx') continue;

      for (const dep of deps) {
        if (classifyLayer(dep) === 'infra') {
          violations.push(`${src} must import from services/ instead of direct infra module ${dep}`);
        }
      }
      const txt = contents.get(src) || '';
      if (/\bfetch\s*\(/.test(txt)) {
        violations.push(`${src} contains raw fetch(); move HTTP/blob fetching into services/`);
      }
    }
    assert.deepEqual(violations, []);
  });

  it('has zero circular dependencies across web/src', () => {
    const state = new Map<string, 0 | 1 | 2>();
    const cycles: string[] = [];
    const stack: string[] = [];

    const dfs = (node: string) => {
      state.set(node, 1);
      stack.push(node);
      for (const nxt of graph.get(node) || []) {
        const st = state.get(nxt) || 0;
        if (st === 1) {
          const idx = stack.indexOf(nxt);
          cycles.push([...stack.slice(idx), nxt].join(' -> '));
        } else if (st === 0) {
          dfs(nxt);
        }
      }
      stack.pop();
      state.set(node, 2);
    };

    for (const node of graph.keys()) {
      if ((state.get(node) || 0) === 0) dfs(node);
    }
    assert.deepEqual(cycles, []);
  });
});
