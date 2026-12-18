// Build script: bundles the browser app with esbuild and copies the static
// shell into web_dist, which the Go server embeds (//go:embed all:web_dist).
import { build, context } from 'esbuild';
import { cp, mkdir, rm, readdir, stat } from 'node:fs/promises';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = dirname(fileURLToPath(import.meta.url));
const outDir = join(root, 'internal', 'server', 'web_dist');
const watch = process.argv.includes('--watch');

async function copyStatic() {
  await mkdir(join(outDir, 'assets'), { recursive: true });
  await cp(join(root, 'web', 'index.html'), join(outDir, 'index.html'));
  await cp(join(root, 'web', 'assets', 'app.css'), join(outDir, 'assets', 'app.css'));
}

const options = {
  entryPoints: [join(root, 'web', 'src', 'main.ts')],
  bundle: true,
  format: 'esm',
  target: ['es2022', 'chrome100', 'firefox100'],
  outfile: join(outDir, 'assets', 'app.js'),
  minify: !watch,
  sourcemap: watch ? 'inline' : false,
  legalComments: 'none',
  logLevel: 'info',
};

await rm(outDir, { recursive: true, force: true });
await mkdir(outDir, { recursive: true });
await copyStatic();

if (watch) {
  const ctx = await context(options);
  await ctx.watch();
  console.log('[build] watching web/src … (run the Go server with -static internal/server/web_dist)');
} else {
  await build(options);
  let total = 0;
  const files = [];
  async function walk(dir) {
    for (const e of await readdir(dir, { withFileTypes: true })) {
      const p = join(dir, e.name);
      if (e.isDirectory()) await walk(p);
      else {
        const s = await stat(p);
        total += s.size;
        files.push(`${(s.size / 1024).toFixed(1)} KB  ${p.slice(outDir.length + 1)}`);
      }
    }
  }
  await walk(outDir);
  console.log('[build] web_dist ready:\n  ' + files.join('\n  ') + `\n  total ${(total / 1024).toFixed(1)} KB`);
}
