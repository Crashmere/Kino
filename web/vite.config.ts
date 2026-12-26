import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig, type Plugin } from 'vite';
import react from '@vitejs/plugin-react';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const jassubDist = path.resolve(__dirname, 'node_modules/jassub/dist');
const jassubPrefix = '/kino/jassub/';

const MIME_BY_EXT: Record<string, string> = {
  '.js': 'application/javascript; charset=utf-8',
  '.mjs': 'application/javascript; charset=utf-8',
  '.wasm': 'application/wasm',
  '.woff2': 'font/woff2',
  '.ttf': 'font/ttf',
  '.otf': 'font/otf',
};

function copyDirFiltered(srcDir: string, dstDir: string) {
  if (!fs.existsSync(srcDir)) return;
  fs.mkdirSync(dstDir, { recursive: true });
  for (const entry of fs.readdirSync(srcDir, { withFileTypes: true })) {
    if (entry.name.endsWith('.map') || entry.name.endsWith('.d.ts')) continue;
    const src = path.join(srcDir, entry.name);
    const dst = path.join(dstDir, entry.name);
    if (entry.isDirectory()) {
      copyDirFiltered(src, dst);
    } else if (entry.isFile()) {
      fs.copyFileSync(src, dst);
    }
  }
}

function jassubAssetsPlugin(): Plugin {
  let outDir = path.resolve(__dirname, 'dist');
  return {
    name: 'kino-jassub-assets',
    configResolved(config) {
      outDir = path.resolve(config.root, config.build.outDir);
    },
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const reqUrl = (req.url ?? '').split('?')[0];
        if (!reqUrl.startsWith(jassubPrefix)) {
          next();
          return;
        }
        const rel = reqUrl.slice(jassubPrefix.length);
        const candidate = path.resolve(jassubDist, rel);
        if (!candidate.startsWith(jassubDist + path.sep) || !fs.existsSync(candidate) || !fs.statSync(candidate).isFile()) {
          res.statusCode = 404;
          res.end('Not Found');
          return;
        }
        const ext = path.extname(candidate).toLowerCase();
        res.setHeader('Content-Type', MIME_BY_EXT[ext] ?? 'application/octet-stream');
        res.setHeader('Cache-Control', 'public, max-age=3600');
        fs.createReadStream(candidate).pipe(res);
      });
    },
    closeBundle() {
      const targetRoot = path.join(outDir, 'jassub');
      copyDirFiltered(jassubDist, targetRoot);
    },
  };
}

export default defineConfig({
  base: '/kino/',
  plugins: [react(), jassubAssetsPlugin()],
  server: {
    host: '127.0.0.1',
    port: 5173,
    strictPort: true,
    proxy: {
      '/kino/api': {
        target: 'http://127.0.0.1:18091',
        changeOrigin: false,
      },
      '/kino/ext': {
        target: 'http://127.0.0.1:18091',
        changeOrigin: false,
      },
      '/kino/healthz': {
        target: 'http://127.0.0.1:18091',
        changeOrigin: false,
      },
    },
  },
});
