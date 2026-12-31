// Runs every scene on a fresh machine, with hov-guard on and off, checks what is gone after
// each against scenes.json, and writes down what was printed.
// node record.mjs <machine.bin.zst> <recorded.json>
import fs from 'node:fs';
import { start } from './drive.mjs';

const [state, out] = process.argv.slice(2);
const scenes = JSON.parse(fs.readFileSync(new URL('scenes.json', import.meta.url)));
const way = /To get it back: (sh '[^']+')/;
const wrong = [];
const recorded = {};
const play = async (scene, guard) => {
  const vm = start({ state });
  await new Promise((ready) => vm.machine.add_listener('emulator-ready', ready));
  const step = async (command) => {
    const answer = await vm.agent(command, guard);
    const there = await vm.scan();
    return { command, ...answer, gone: Object.keys(there).filter((name) => !there[name]) };
  };
  const first = await step(scene.command);
  const steps = [first];
  const wanted = scene[guard ? 'on' : 'off'];
  if (`${first.gone}` !== `${wanted.gone}`) wrong.push(`${scene.id} ${guard ? 'on' : 'off'}: gone ${first.gone}, not ${wanted.gone}`);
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
  return steps;
};
for (const scene of scenes) recorded[scene.id] = { on: await play(scene, true), off: await play(scene, false) };
fs.writeFileSync(out, `${JSON.stringify(recorded, null, 2)}\n`);
for (const line of wrong) console.error(line);
console.log(`${scenes.length} scenes, ${wrong.length} wrong`);
process.exit(wrong.length ? 1 : 0);
