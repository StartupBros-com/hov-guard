// Starts the machine in Node, and asks it things the way the page does.
import fs from 'node:fs';
import { fileURLToPath } from 'node:url';
import { V86 } from 'v86';

const file = (path) => {
  const bytes = fs.readFileSync(path);
  return { buffer: bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.length) };
};
export const memory = 96 << 20;
const encode = (text) => Buffer.from(text).toString('base64');

export function start(from) {
  const machine = new V86({
    wasm_path: fileURLToPath(new URL('build/v86.wasm', import.meta.resolve('v86'))).replace('/build/build/', '/build/'),
    memory_size: memory,
    vga_memory_size: 1 << 20,
    disable_keyboard: true,
    disable_mouse: true,
    disable_speaker: true,
    autostart: true,
    ...(from.state ? { initial_state: file(from.state) } : {
      bios: file(from.bios), vga_bios: file(from.vgaBios), bzimage: file(from.kernel), initrd: file(from.files),
      cmdline: 'console=ttyS0 quiet tsc=reliable mitigations=off random.trust_cpu=on init_on_free=1',
    }),
  });
  let heard = '';
  let waiting;
  machine.add_listener('serial0-output-byte', (byte) => {
    if (byte !== 10) return void (heard += String.fromCharCode(byte));
    const line = heard.trim();
    heard = '';
    if (waiting?.(line)) waiting = undefined;
  });
  const line = (wanted, limit = 60_000) => new Promise((resolve, reject) => {
    const late = setTimeout(() => reject(new Error(`no answer; heard ${heard.slice(-300)}`)), limit);
    waiting = (text) => wanted(text) && (clearTimeout(late), resolve(text), true);
  });
  const ask = async (request, { raw = false } = {}) => {
    const answer = line((text) => /^\d+ ?[A-Za-z0-9+/=]*$/.test(text));
    machine.serial0_send(`${request}\n`);
    const [code, text = ''] = (await answer).split(' ');
    return { code: Number(code), text: raw ? text : Buffer.from(text, 'base64').toString() };
  };
  // Claude Code hands the hook what the command printed, errors included, as stdout.
  const event = (name, command, folder, stdout) => encode(JSON.stringify({
    session_id: 'tab', hook_event_name: name, cwd: folder, tool_name: 'Bash', tool_input: { command },
    ...(stdout === undefined ? {} : { tool_response: { stdout, stderr: '', interrupted: false, isImage: false } }),
  }));
  const said = (text) => { try { return JSON.parse(text).hookSpecificOutput ?? {}; } catch { return {}; } };
  return {
    machine, line, ask,
    session: () => ask(`session ${event('SessionStart', '', '/home/you/code/shop')}`),
    scan: async () => Object.fromEntries((await ask('scan')).text.trim().split('\n').map((l) => { const [k, v] = l.split(' '); return [k, v]; })), // 1, 0 or copy
    // What an agent does with one command: ask, run it unless it was refused, ask what it took.
    async agent(command, guard = true) {
      const folder = (await ask('folder')).text.trim();
      if (guard) {
        const before = said((await ask(`check ${event('PreToolUse', command, folder)}`)).text);
        if (before.permissionDecision === 'deny') return { refused: before.permissionDecisionReason };
      }
      const ran = await ask(`run ${guard ? 'on' : 'off'} ${encode(command)}`);
      const after = guard ? said((await ask(`check ${event('PostToolUse', command, folder, ran.text)}`)).text) : {};
      return { code: ran.code, output: ran.text, notice: after.additionalContext };
    },
  };
}
