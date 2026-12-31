// Runs every scene on a fresh machine, with hov-guard on and off, checks what is gone after
// each against scenes.json, and writes down what was printed if all of it was right.
// node record.mjs <machine.bin.zst> <recorded.json>
import { execFile } from 'node:child_process';
import fs from 'node:fs';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import { start } from './drive.mjs';

const [state, out, only] = process.argv.slice(2);
const scenes = JSON.parse(fs.readFileSync(new URL('scenes.json', import.meta.url)));
const way = /To get it back: (sh '[^']+')/;

/** Plays one scene and says what went otherwise than scenes.json has it. */
async function play(scene, guard) {
  const vm = start({ state });
  await new Promise((ready) => vm.machine.add_listener('emulator-ready', ready));
  const step = async (command) => {
    const answer = await vm.agent(command, guard);
    const there = await vm.scan();
    const gone = Object.keys(there).filter((name) => there[name] !== '1');
    // hov-guard's first copies were made before the machine was saved. Off, they don't count.
    return { command, ...answer, gone, kept: gone.filter((name) => guard && there[name] === 'copy') };
  };
  const wanted = scene[guard ? 'on' : 'off'];
  const wrong = [];
  const first = await step(scene.command);
  const steps = [first];
  if (`${first.gone}` !== `${wanted.gone}`) wrong.push(`${scene.id} ${guard ? 'on' : 'off'}: gone ${first.gone}, not ${wanted.gone}`);
  // What a way back is printed for has to be in hov-guard's keeping, and nothing else.
  if (`${first.kept}` !== `${wanted.back ? wanted.gone : ''}`) wrong.push(`${scene.id} ${guard ? 'on' : 'off'}: kept ${first.kept}`);
  if (wanted.back) {
    const [, back] = `${first.output} ${first.notice ?? ''}`.match(way) ?? [];
    if (!back) wrong.push(`${scene.id}: no way back was printed`);
    else {
      const second = await step(back);
      steps.push(second);
      if (`${second.gone}` !== `${wanted.back}`) wrong.push(`${scene.id}: after the way back, gone ${second.gone}`);
    }
  }
  vm.machine.destroy();
  return { steps, wrong };
}

if (only) {
  const scene = scenes.find(({ id }) => id === only);
  const [on, off] = [await play(scene, true), await play(scene, false)];
  fs.writeSync(1, JSON.stringify({ on: on.steps, off: off.steps, wrong: [...on.wrong, ...off.wrong] }));
  process.exit(0);
}
// Four at a time, each in a process of its own: a machine keeps one busy.
const run = promisify(execFile);
const recorded = {};
const wrong = [];
const left = scenes.map(({ id }) => id);
await Promise.all(Array.from({ length: 4 }, async () => {
  for (let id = left.shift(); id; id = left.shift()) {
    const { stdout } = await run(process.execPath, [fileURLToPath(import.meta.url), state, out, id], { maxBuffer: 1 << 26 });
    const { wrong: here, ...steps } = JSON.parse(stdout);
    recorded[id] = steps;
    wrong.push(...here);
  }
}));
if (wrong.length === 0) fs.writeFileSync(out, `${JSON.stringify(Object.fromEntries(scenes.map(({ id }) => [id, recorded[id]])), null, 2)}\n`);
for (const line of wrong) console.error(line);
console.log(`${scenes.length} scenes, ${wrong.length} wrong`);
process.exit(wrong.length ? 1 : 0);
