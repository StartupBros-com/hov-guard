// hov-guard in OpenCode.
import { resolve } from "node:path";
import { ask, check, standInsFirst } from "./ask.js";

const agent = "opencode";

export default async ({ client, directory }) => {
  const about = (tool, args) => ({ session_id: tool.sessionID, cwd: resolve(directory, args.workdir || ".") });
  const runs = { bash: args => ["Bash", args.command], apply_patch: args => ["apply_patch", args.patchText] };

  // Not waited for: the first session after an install downloads the program.
  ask(agent, "--session-start", { hook_event_name: "SessionStart", cwd: directory }).then(({ failed, systemMessage }) => {
    const message = systemMessage || (failed && `hov-guard: ${failed}`);
    if (message) client.tui.showToast({ body: { message, variant: "warning", duration: 15000 } }).catch(() => {});
  });

  return {
    "shell.env": async (_, { env }) => {
      env.PATH = standInsFirst(env.PATH ?? process.env.PATH);
    },

    "tool.execute.before": async (tool, { args }) => {
      const [name, typed] = runs[tool.tool]?.(args) ?? [];
      if (!name) return;
      const { refused, command } = await check(agent, { ...about(tool, args), tool_name: name, tool_input: { command: typed } });
      if (refused) throw new Error(refused);
      if (command && name === "Bash") args.command = command;
    },

    "tool.execute.after": async (tool, result) => {
      const args = tool.args ?? {};
      const after = { hook_event_name: "PostToolUse", ...about(tool, args) };
      if (tool.tool === "write" || tool.tool === "edit") {
        await ask(agent, "--after", { ...after, tool_name: "Write", tool_input: { file_path: resolve(directory, args.filePath) } });
        return;
      }
      const [name, typed] = runs[tool.tool]?.(args) ?? [];
      if (!name) return;
      const answer = await ask(agent, "--after", { ...after, tool_name: name, tool_input: { command: typed }, tool_response: result.output });
      const told = answer.hookSpecificOutput?.additionalContext;
      if (told) result.output = `${result.output ?? ""}\n\n${told}`;
    },
  };
};
