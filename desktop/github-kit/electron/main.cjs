const { app, BrowserWindow, globalShortcut } = require('electron');
const http = require('http');
const fs = require('fs');
const path = require('path');

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.mjs': 'application/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.wasm': 'application/wasm',
  '.ico': 'image/x-icon',
};

function startDistServer(distDir) {
  const server = http.createServer((req, res) => {
    const cleanUrl = (req.url || '/').split('?')[0];
    const rel = cleanUrl === '/' ? 'index.html' : cleanUrl.replace(/^\/+/, '');
    let filePath = path.resolve(distDir, rel);
    if (!filePath.startsWith(distDir + path.sep) || !fs.existsSync(filePath) || fs.statSync(filePath).isDirectory()) {
      filePath = path.join(distDir, 'index.html');
    }
    const ext = path.extname(filePath).toLowerCase();
    res.setHeader('Content-Type', MIME[ext] || 'application/octet-stream');
    fs.createReadStream(filePath).pipe(res);
  });

  return new Promise((resolve) => {
    server.listen(47831, '127.0.0.1', () => {
      resolve({ server, url: 'http://127.0.0.1:47831/' });
    });
  });
}

app.whenReady().then(async () => {
  const distDir = path.join(__dirname, '..', 'dist');
  const { server, url } = await startDistServer(distDir);

  const win = new BrowserWindow({
    width: 1366,
    height: 820,
    title: 'GTA: Selpo — Kamen na Obi Edition',
    backgroundColor: '#141210',
    autoHideMenuBar: true,
    webPreferences: {
      contextIsolation: true,
      nodeIntegration: false,
    },
  });

  win.webContents.setUserAgent(win.webContents.getUserAgent() + ' GTA-SELP-Desktop');
  win.loadURL(url);

  globalShortcut.register('F11', () => {
    win.setFullScreen(!win.isFullScreen());
  });

  app.on('window-all-closed', () => {
    server.close();
    app.quit();
  });
});
