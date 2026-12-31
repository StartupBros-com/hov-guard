// hooks/opencode.js, and what hooks/pi.js does another way than omp.js, with a stand-in for run.sh.
import assert from "node:assert/strict";
import { cpSync, existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, beforeEach, test } from "node:test";

const tmp = mkdtempSync(join(tmpdir(), "hov-guard-opencode-"));
after(() => rmSync(tmp, { recursive: true }));
for (const file of ["opencode.js", "pi.js", "omp.js", "ask.js"]) cpSync(new URL(`../plugin/hooks/${file}`, import.meta.url), join(tmp, file));
writeFileSync(join(tmp, "package.json"), '{"type": "module"}');
const log = join(tmp, "log");
const answers = (text, code = 0) =>
  writeFileSync(join(tmp, "run.sh"), `printf '%s %s ' "$1" "$HOV_GUARD_AGENT" >>'${log}'\ncat >>'${log}'\necho >>'${log}'\ncat <<'END'\n${text}\nEND\nexit ${code}\n`);
const asked = () =>
  (existsSync(log) ? readFileSync(log, "utf8").trim().split("\n") : []).map(line => {
    const [mode, agent, ...event] = line.split(" ");
    return { mode, agent, ...JSON.parse(event.join(" ")) };
  });
const deny = '{"hookSpecificOutput": {"permissionDecision": "deny", "permissionDecisionReason": "no"}}';
const change = '{"hookSpecificOutput": {"updatedInput": {"command": "new"}}}';
const tell = '{"hookSpecificOutput": {"additionalContext": "it took .env"}}';

process.env.XDG_DATA_HOME = join(tmp, "share");
delete process.env.HOV_GUARD_RM;
const { default: plugin, ...others } = await import(join(tmp, "opencode.js"));
const toasts = [];
const client = { tui: { showToast: async ({ body }) => toasts.push(body.message) } };
answers('{"systemMessage": "not on"}');
const on = await plugin({ client, directory: "/work" });
while (!toasts.length) await new Promise(done => setTimeout(done, 5));
const bash = { tool: "bash", sessionID: "ses_1", callID: "c" };

beforeEach(() => {
  rmSync(log, { force: true });
  answers("");
});

test("it exports the plugin and nothing else, which OpenCode would load as another one", () => assert.deepEqual(Object.keys(others), []));

test("a session that starts without the check is told so", () => assert.deepEqual(toasts, ["not on"]));

test("its shells find the stand-ins first", async () => {
  const output = { env: {} };
  await on["shell.env"]({ cwd: "/work" }, output);
  const [first, ...rest] = output.env.PATH.split(":");
  assert.match(first, /share\/hov-guard\/sessions\/shared-(linux|darwin)-(amd64|arm64)\/bin$/);
  assert.equal(rest.join(":"), process.env.PATH);
});

test("and on Windows, under the name the program has for it", async () => {
  const real = Object.getOwnPropertyDescriptor(process, "platform");
  Object.defineProperty(process, "platform", { ...real, value: "win32" });
  try {
    const { standInsFirst } = await import(join(tmp, "ask.js?windows"));
    assert.match(standInsFirst("x"), /shared-windows-amd64.bin/);
  } finally {
    Object.defineProperty(process, "platform", real);
  }
});

test("a command is handed over as Claude Code would, and runs as it is when nothing is said", async () => {
  const output = { args: { command: "ls", workdir: "sub", description: "x" } };
  await on["tool.execute.before"](bash, output);
  const [{ mode, agent, harness, hook_event_name, tool_name, tool_input, session_id, cwd }] = asked();
  assert.deepEqual(
    [mode, agent, harness, hook_event_name, tool_name, tool_input.command, session_id, cwd],
    ["--hook", "opencode", "opencode", "PreToolUse", "Bash", "ls", "ses_1", "/work/sub"],
  );
  assert.equal(output.args.command, "ls");
});

test("a refusal stops it, with the reason, and so does a check that breaks", async () => {
  answers(deny);
  await assert.rejects(on["tool.execute.before"](bash, { args: { command: "ls" } }), { message: "no" });
  answers("", 1);
  await assert.rejects(on["tool.execute.before"](bash, { args: { command: "ls" } }), /could not check/);
});

test("a changed command keeps its other settings", async () => {
  answers(change);
  const output = { args: { command: "old", timeout: 5 } };
  await on["tool.execute.before"](bash, output);
  assert.deepEqual(output.args, { command: "new", timeout: 5 });
});

test("a patch is asked about as one, and other tools are not", async () => {
  await on["tool.execute.before"]({ ...bash, tool: "apply_patch" }, { args: { patchText: "*** Begin Patch" } });
  await on["tool.execute.before"]({ ...bash, tool: "read" }, { args: { filePath: "a" } });
  assert.deepEqual(asked().map(event => [event.tool_name, event.tool_input.command]), [["apply_patch", "*** Begin Patch"]]);
});

test("what a command took is told with its result", async () => {
  answers(tell);
  const result = { output: "done", metadata: { exit: 1 } };
  await on["tool.execute.after"]({ ...bash, args: { command: "rm .env" } }, result);
  assert.equal(result.output, "done\n\nit took .env");
  const [event] = asked();
  assert.deepEqual([event.mode, event.hook_event_name, event.tool_input.command, event.tool_response], ["--after", "PostToolUse", "rm .env", "done"]);
});

test("a file that its own tools write is named", async () => {
  await on["tool.execute.after"]({ ...bash, tool: "write", args: { filePath: "a.txt" } }, { output: "" });
  await on["tool.execute.after"]({ ...bash, tool: "edit", args: { filePath: "/b.txt" } }, { output: "" });
  assert.deepEqual(asked().map(event => [event.tool_name, event.tool_input.file_path]), [["Write", "/work/a.txt"], ["Write", "/b.txt"]]);
});

test("Pi: a command is changed in place, and what it took stands after its output", async () => {
  const pi = {};
  (await import(join(tmp, "pi.js"))).default({ on: (name, run) => (pi[name] = run) });
  const ctx = { cwd: "/work", sessionManager: { getSessionId: () => "s-1" } };
  answers(change);
  const event = { toolName: "bash", input: { command: "old", timeout: 5 } };
  assert.equal(await pi.tool_call(event, ctx), undefined);
  assert.deepEqual(event.input, { command: "new", timeout: 5 });
  assert.equal(asked()[0].agent, "pi");
  answers(deny);
  assert.deepEqual(await pi.tool_call(event, ctx), { block: true, reason: "no" });
  answers(tell);
  const content = [{ type: "text", text: "done" }];
  const { content: now, structuredContent } = await pi.tool_result({ ...event, content, structuredContent: { exit_code: 0 } }, ctx);
  assert.deepEqual(now, [...content, { type: "text", text: "it took .env" }]);
  assert.deepEqual(structuredContent, { exit_code: 0 });
});
