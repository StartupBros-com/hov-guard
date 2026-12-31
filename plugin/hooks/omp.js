// hov-guard in omp and in Pi, which omp comes from: their extensions differ in how one changes a
// command and adds to what it printed.
import { readFileSync } from "node:fs";
import { homedir } from "node:os";
import { resolve } from "node:path";
import { ask, check, standInsFirst } from "./ask.js";

// A cell of Python or JavaScript is read as the command that would run it. A cell can also be
// one line for omp itself: %load <file> runs that file, and %bun <words> runs bun.
function asCommand({ language, code }, cwd) {
  let text = String(code ?? "");
  const [, magic, rest] = /^%(load|bun)[ \t]+([^\r\n]+)$/.exec(text.trim()) ?? [];
  if (magic === "bun" && language !== "py") return `bun ${rest}`;
  if (magic === "load") {
    const path = rest.trim().replace(/^(["'])(.*)\1$/, "$2").replace(/^file:\/\//, "").replace(/^~(?=\/)/, homedir());
    try {
      text = readFileSync(resolve(cwd, path), "utf8");
    } catch {
      // omp cannot read it either, or fetches it
    }
  }
  return `${language === "py" ? "python3 -c" : "node -e"} '${text.replaceAll("'", `'\\''`)}'`;
}

// The files an edit names: its path, or the [path#tag] lines of its patch.
function edited({ input, details }) {
  const patch = [input.input, input._input].filter(text => typeof text === "string").join("\n");
  const named = [...patch.matchAll(/^\[([^\]\n]+?)(?:#[0-9A-Fa-f]{4})?\]\s*$/gm)].map(line => line[1]);
  return [...new Set([details?.resolvedPath, input.path, ...named].filter(path => typeof path === "string"))];
}

export const extension = agent => pi => {
  process.env.PATH = standInsFirst(process.env.PATH);
  if (process.env.HOV_GUARD_RM !== "off") process.env.PI_DISABLE_RM_BUILTIN = "1"; // omp's shell has an rm of its own, ahead of PATH

  const about = ctx => ({
    session_id: ctx.sessionManager.getSessionId(),
    agent_id: ctx.agent?.kind === "sub" ? ctx.agent.id : undefined,
    cwd: ctx.cwd,
  });
  const command = (event, ctx) =>
    event.toolName === "bash"
      ? { command: event.input.command, run_in_background: Boolean(event.input.name) }
      : { command: asCommand(event.input, ctx.cwd) };
  const runs = event => event.toolName === "bash" || event.toolName === "eval";

  pi.on("session_start", (event, ctx) => {
    // Not waited for: the first session after an install downloads the program.
    ask(agent, "--session-start", { hook_event_name: "SessionStart", ...about(ctx) }).then(({ failed, systemMessage }) => {
      if (failed || systemMessage) ctx.ui?.notify?.(systemMessage || `hov-guard: ${failed}`, "warning");
    });
  });

  pi.on("tool_call", async (event, ctx) => {
    if (!runs(event)) return;
    const { refused, command: changed, told } = await check(agent, { tool_input: command(event, ctx), ...about(ctx) });
    if (refused) return { block: true, reason: refused };
    if (changed && event.toolName === "bash") {
      if (agent === "omp") return { input: { ...event.input, command: changed } };
      event.input.command = changed;
    } else if (told) return { additionalContext: told };
  });

  pi.on("tool_result", async (event, ctx) => {
    const after = { hook_event_name: "PostToolUse", ...about(ctx) };
    if (runs(event)) {
      const text = (event.content ?? []).map(part => part.text ?? "").join("\n");
      const answer = await ask(agent, "--after", { ...after, tool_name: "Bash", tool_input: command(event, ctx), tool_response: text });
      const told = answer.hookSpecificOutput?.additionalContext;
      if (!told) return;
      if (agent === "omp") return { additionalContext: told };
      return { content: [...(event.content ?? []), { type: "text", text: told }], structuredContent: event.structuredContent };
    }
    if (event.isError || (event.toolName !== "write" && event.toolName !== "edit")) return;
    for (const path of edited(event)) {
      await ask(agent, "--after", { ...after, tool_name: "Write", tool_input: { file_path: resolve(ctx.cwd, path) } });
    }
  });
};

export default extension("omp");
