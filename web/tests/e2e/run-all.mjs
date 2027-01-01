import { spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const webDir = path.resolve(__dirname, '../..');
const cacheDir =
  process.env.NODE_COMPILE_CACHE || path.join(webDir, 'node_modules', '.cache', 'node-compile');
fs.mkdirSync(cacheDir, { recursive: true });

const env = { ...process.env, NODE_COMPILE_CACHE: cacheDir };
const suites = ['desktop-e2e.mjs', 'pairing-e2e.mjs'];

function runSuite(file) {
  return new Promise((resolve) => {
    const scriptPath = path.join(__dirname, file);
    const child = spawn(process.execPath, [scriptPath], {
      cwd: webDir,
      env,
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    const out = [];
    const err = [];
    child.stdout.on('data', (chunk) => out.push(chunk));
    child.stderr.on('data', (chunk) => err.push(chunk));
    child.on('exit', (code) => {
      resolve({
        file,
        code: code ?? 1,
        stdout: Buffer.concat(out).toString('utf8'),
        stderr: Buffer.concat(err).toString('utf8'),
      });
    });
  });
}

const results = await Promise.all(suites.map(runSuite));
let failed = false;
for (const r of results) {
  if (r.stdout) process.stdout.write(r.stdout);
  if (r.stderr) process.stderr.write(r.stderr);
  if (r.code !== 0) {
    failed = true;
    console.error(`[e2e] ${r.file} exited with code ${r.code}`);
  }
}
if (failed) {
  process.exit(1);
}
