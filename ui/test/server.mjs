import {
  mkdtempSync,
  writeFileSync,
  rmSync,
  mkdirSync,
  copyFileSync
} from 'node:fs';
import { tmpdir } from 'node:os';
import { resolve, join } from 'node:path';
import { spawn, execFileSync } from 'node:child_process';

const dir = mkdtempSync(join(tmpdir(), 'acalc-ui-test-'));
const service = join(dir, 'acalc-engine');
copyFileSync(
  resolve(process.env.ACALC_UI_TEST_SERVICE || '../bin/acalc-engine'),
  service
);
mkdirSync(join(dir, 'engines'));
for (const [family, filename, version] of [
  ['iso', '1.0.0', '4.5.6'],
  ['iso', '2.0.0', '7.8.9'],
  ['room', '1.0.0', '4.5.6'],
  ['room', '2.0.0', '7.8.9']
]) {
  execFileSync(process.env.ACALC_UI_TEST_GO || 'go', [
    'build',
    '-ldflags',
    `-X main.version=${version} -X main.family=${family}`,
    '-o',
    join(dir, 'engines', `engine-${family}-${filename}`),
    './test/fixtures/engine'
  ]);
}
const controlFile = join(tmpdir(), 'acalc-ui-test-control-18342.json');
writeFileSync(controlFile, JSON.stringify({ pid: process.pid, dir }));
const brokenEngine = join(dir, 'broken-engine');
writeFileSync(brokenEngine, 'not a program', { mode: 0o755 });
writeFileSync(
  join(dir, 'settings.json'),
  JSON.stringify({
    engines: [
      {
        name: 'mock',
        path: resolve(
          process.env.ACALC_UI_TEST_MOCK || '../bin/acalc-mock-engine'
        ),
        args: [],
        enabled: true,
        threads: 2
      },
      {
        name: 'broken',
        path: brokenEngine,
        args: [],
        enabled: true
      },
      {
        name: 'absent',
        path: join(dir, 'not-installed', 'engine-absent'),
        args: [],
        enabled: true
      }
    ],
  })
);
writeFileSync(join(dir, 'acalc-engine.toml'), '');
/** @type {import('node:child_process').ChildProcess | undefined} */
let child;
let restarting = false;
function start() {
  child = spawn(
    service,
    [
      '--config',
      join(dir, 'acalc-engine.toml'),
      '--data-dir',
      dir,
      '--admin-host',
      '127.0.0.1',
      '--admin-port',
      '18342',
      '--api-host',
      '127.0.0.1',
      '--api-port',
      '18343'
    ],
    { stdio: 'inherit' }
  );
  child.on('error', (err) => {
    console.error(err);
    rmSync(dir, { recursive: true, force: true });
    process.exit(1);
  });
  child.on('exit', (code) => {
    if (restarting) {
      restarting = false;
      start();
      return;
    }
    rmSync(dir, { recursive: true, force: true });
    rmSync(controlFile, { force: true });
    process.exit(code ?? 0);
  });
}
process.on('SIGINT', () => child?.kill('SIGINT'));
process.on('SIGTERM', () => child?.kill('SIGTERM'));
process.on('SIGUSR2', () => {
  restarting = true;
  child?.kill('SIGTERM');
});
start();
