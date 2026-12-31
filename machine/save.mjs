// Starts the machine from its kernel and files, warms it up, and saves it as it stands.
// node save.mjs <folder with vmlinuz, initrd.gz, seabios.bin and vgabios.bin>
import fs from 'node:fs';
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
process.exit(0);
