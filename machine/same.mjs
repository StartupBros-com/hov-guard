// Asks the machine's hov-guard and checker.mjs about the same commands, and fails when an answer
// differs. Nothing is run: node same.mjs <folder build.sh wrote> [commands.txt, one a line]
import { fork } from 'node:child_process';
import fs from 'node:fs';
import { fileURLToPath } from 'node:url';
import { createContext, runInContext } from 'node:vm';
import { zstdDecompressSync } from 'node:zlib';
import { ask } from './checker.mjs';

const [, , dir, list = fileURLToPath(new URL('commands.txt', import.meta.url)), part, parts = 4] = process.argv;
if (part === undefined) {
  const codes = await Promise.all(Array.from({ length: parts }, (_, i) => new Promise((done) => {
    fork(process.argv[1], [dir, list, i, parts]).on('exit', done);
  })));
  process.exit(codes.some((code) => code !== 0) ? 1 : 0);
}
const { start } = await import('./drive.mjs');
const state = `${dir}/.same-${part}.bin`;
fs.writeFileSync(state, zstdDecompressSync(fs.readFileSync(`${dir}/machine.bin.zst`)));
const vm = start({ state });
await new Promise((ready) => vm.machine.add_listener('emulator-ready', ready));
fs.rmSync(state);
// Go's runtime gets a global of its own, like a worker's: this program's has a real disk behind it.
const scope = { WebAssembly, Uint8Array, crypto, performance, TextEncoder, TextDecoder, console, setTimeout, clearTimeout };
runInContext(fs.readFileSync(`${dir}/wasm_exec.js`, 'utf8'), createContext(scope));
const module = await WebAssembly.compile(fs.readFileSync(`${dir}/checker.wasm`));
const files = JSON.parse(fs.readFileSync(`${dir}/files.json`));
// A browser has no Git to ask which commits no remote has, so only the machine can add that line.
const known = (text) => text.trim().replace(/\\nCareful: Git finds [^\\"]*/, '');
const encode = (text) => Buffer.from(text).toString('base64');
const mine = fs.readFileSync(list, 'utf8').split('\n').filter(Boolean).filter((_, i) => i % parts === Number(part));
let wrong = 0;
let took = 0;
let refused = 0;
for (const command of mine) {
  const event = { session_id: 'tab', hook_event_name: 'PreToolUse', cwd: '/home/you/code/shop', tool_name: 'Bash', tool_input: { command } };
  const real = known((await vm.ask(`check ${encode(JSON.stringify(event))}`)).text);
  const began = performance.now();
  const here = known(await ask({ module, Go: scope.Go, files, event, scope }));
  took = Math.max(took, performance.now() - began);
  if (here.includes('"deny"')) refused += 1;
  if (real === here) continue;
  wrong += 1;
  console.log(`${command}\n  machine: ${real}\n  here:    ${here}`);
}
console.log(`${mine.length} commands, ${refused} refused, ${wrong} different, slowest ${Math.round(took)} ms`);
process.exit(wrong ? 1 : 0);
