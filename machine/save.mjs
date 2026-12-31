// Starts the machine from its kernel and files, warms it up, and saves it as it stands.
// node save.mjs <folder with vmlinuz, initrd.gz, seabios.bin and vgabios.bin>
import fs from 'node:fs';
import { gunzipSync } from 'node:zlib';
import { start } from './drive.mjs';

const dir = process.argv[2];
const began = Date.now();
const vm = start({ bios: `${dir}/seabios.bin`, vgaBios: `${dir}/vgabios.bin`, kernel: `${dir}/vmlinuz`, files: `${dir}/initrd.gz` });
await vm.line((text) => text.endsWith('ready'));
console.log(`started in ${Date.now() - began} ms`);
const session = await vm.session();
if (session.code) throw new Error(session.text);
for (const command of ['ls', 'git status --short', 'make -n clean']) console.log(command, JSON.stringify(await vm.agent(command)));
const all = await vm.scan();
const missing = Object.keys(all).filter((k) => all[k] !== '1');
if (Object.keys(all).length !== 10 || missing.length) throw new Error(`not on the machine: ${missing} ${JSON.stringify(all)}`);
await vm.ask('run off ' + Buffer.from('sync; true').toString('base64'));
await new Promise((done) => setTimeout(done, 3000)); // hov-guard's own tidying ends
vm.machine.stop();
fs.writeFileSync(`${dir}/machine.bin`, Buffer.from(await vm.machine.save_state()));

// The same machine's files as text, for checker.mjs.
vm.machine.run();
const [names, own, contents] = gunzipSync(Buffer.from((await vm.ask('files', { raw: true })).text, 'base64')).toString().split('\n=\n');
const texts = new Map(contents.trim().split('\n').map((line) => line.split('|')));
const files = [...new Set(`/|41ed|0|'/'\n/proc|416d|0|'/proc'\n/proc/mounts|8124|0|'/proc/mounts'\n${names}\n${own}`.trim().split('\n'))].map((line) => {
  const [path, mode, owner, name] = line.split('|');
  const bits = parseInt(mode, 16);
  const file = { path, mode: bits, owner: Number(owner) };
  if ((bits & 0o170000) === 0o120000) file.link = name.split("' -> '")[1].slice(0, -1);
  else if ((bits & 0o170000) === 0o100000) {
    if (texts.has(path)) file.text = Buffer.from(texts.get(path), 'base64').toString();
    else file.program = true;
  }
  return file;
});
fs.writeFileSync(`${dir}/files.json`, JSON.stringify(files));
console.log(`${files.length} files written down`);
process.exit(0);
