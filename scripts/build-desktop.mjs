import fs from 'fs';
import path from 'path';
import crypto from 'crypto';
import { execFileSync } from 'child_process';
import { fileURLToPath } from 'url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const ROOT = path.resolve(__dirname, '..');
const DIST_DIR = path.join(ROOT, 'dist');
const DESKTOP_DIR = path.join(ROOT, 'desktop');
const DESKTOP_EMBED_DIST = path.join(DESKTOP_DIR, 'dist');
const DESKTOP_DIST_DIR = path.join(ROOT, 'desktop-dist');
const KIT_DIR = path.join(DESKTOP_DIR, 'github-kit');

const GO_BIN = process.env.GO_BIN || (fs.existsSync('/tmp/go/bin/go') ? '/tmp/go/bin/go' : 'go');
const GOPATH = process.env.GOPATH || '/tmp/gopath';
const WINRES_BIN = process.env.WINRES_BIN || (fs.existsSync(path.join(GOPATH, 'bin', 'go-winres')) ? path.join(GOPATH, 'bin', 'go-winres') : 'go-winres');

function sha256File(filePath) {
  const hash = crypto.createHash('sha256');
  const fd = fs.openSync(filePath, 'r');
  const buf = Buffer.alloc(1024 * 1024);
  try {
    let n = 0;
    while ((n = fs.readSync(fd, buf, 0, buf.length, null)) > 0) {
      hash.update(buf.subarray(0, n));
    }
  } finally {
    fs.closeSync(fd);
  }
  return hash.digest('hex');
}

function fileInfo(filename) {
  const p = path.join(DESKTOP_DIST_DIR, filename);
  if (!fs.existsSync(p)) return null;
  const st = fs.statSync(p);
  return {
    filename,
    sizeBytes: st.size,
    sha256: sha256File(p),
  };
}

console.log('1. Building Vite production bundle...');
execFileSync('npx', ['vite', 'build'], { cwd: ROOT, stdio: 'inherit' });

if (!fs.existsSync(path.join(DIST_DIR, 'index.html'))) {
  throw new Error('Vite build did not produce dist/index.html');
}

console.log('2. Copying dist/ into desktop/dist/ for embedding...');
fs.rmSync(DESKTOP_EMBED_DIST, { recursive: true, force: true });
fs.cpSync(DIST_DIR, DESKTOP_EMBED_DIST, { recursive: true, force: true });
fs.mkdirSync(DESKTOP_DIST_DIR, { recursive: true });

const goEnv = {
  ...process.env,
  GOPATH,
  CGO_ENABLED: '0',
  GOOS: 'windows',
  GOARCH: 'amd64',
};

console.log('3. Generating Windows icon & version resources...');
execFileSync(WINRES_BIN, ['make', '--in', 'winres/winres.json', '--arch', 'amd64'], {
  cwd: DESKTOP_DIR,
  env: goEnv,
  stdio: 'inherit',
});

console.log('4. Fetching Go modules & compiling GTA-SELP.exe (Windows x64)...');
execFileSync(GO_BIN, ['mod', 'tidy'], { cwd: DESKTOP_DIR, env: { ...process.env, GOPATH }, stdio: 'inherit' });

const exeOut = path.join(DESKTOP_DIST_DIR, 'GTA-SELP.exe');
execFileSync(
  GO_BIN,
  ['build', '-trimpath', '-ldflags=-H windowsgui -s -w', '-o', exeOut, '.'],
  { cwd: DESKTOP_DIR, env: goEnv, stdio: 'inherit' },
);

console.log('5. Creating GTA-SELP-win64.zip & GTA-SELP-github-kit.zip...');
const readmeWin = path.join(DESKTOP_DIST_DIR, 'README_WIN.txt');
fs.writeFileSync(
  readmeWin,
  [
    'GTA: SELPO — KAMEN NA OBI EDITION (Windows 10/11 64-bit)',
    '==========================================================',
    '',
    'Запуск:',
    '1. Распакуйте архив в любую папку (или запускайте GTA-SELP.exe напрямую).',
    '2. Дважды кликните по GTA-SELP.exe.',
    '3. Все сохранения хранятся локально в профиле Windows (%LOCALAPPDATA%\\GTA-Selpo).',
    '',
    'Управление:',
    '- F11: полноэкранный режим / оконный режим',
    '- WASD / Стрелки: ходьба и вождение',
    '- E: взаимодействие / посадка в транспорт',
    '- Пробел / ЛКМ: удар, бросок Камня на Оби, выстрел',
    '- ПКМ: прицел',
    '- ESC / TAB: инвентарь и меню',
    '',
  ].join('\r\n'),
  'utf8',
);

execFileSync(
  'python3',
  [
    '-c',
    `
import os, zipfile, sys
dist_dir, kit_dir, exe_path, readme_path = sys.argv[1:5]
with zipfile.ZipFile(os.path.join(dist_dir, 'GTA-SELP-win64.zip'), 'w', zipfile.ZIP_DEFLATED, compresslevel=6) as zf:
    zf.write(exe_path, 'GTA-SELP/GTA-SELP.exe')
    zf.write(readme_path, 'GTA-SELP/README_WIN.txt')
with zipfile.ZipFile(os.path.join(dist_dir, 'GTA-SELP-github-kit.zip'), 'w', zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
    for root, _, files in os.walk(kit_dir):
        for name in sorted(files):
            full = os.path.join(root, name)
            arc = os.path.relpath(full, kit_dir)
            zf.write(full, arc)
`,
    DESKTOP_DIST_DIR,
    KIT_DIR,
    exeOut,
    readmeWin,
  ],
  { stdio: 'inherit' },
);
fs.rmSync(readmeWin, { force: true });

console.log('6. Writing desktop-dist/manifest.json...');
const manifest = {
  version: '0.3.1',
  platform: 'Windows 10 / 11 (64-bit)',
  builtAt: new Date().toISOString(),
  exe: fileInfo('GTA-SELP.exe'),
  zip: fileInfo('GTA-SELP-win64.zip'),
  kit: fileInfo('GTA-SELP-github-kit.zip'),
};
fs.writeFileSync(path.join(DESKTOP_DIST_DIR, 'manifest.json'), JSON.stringify(manifest, null, 2));
console.log('Desktop build complete:', JSON.stringify(manifest, null, 2));
