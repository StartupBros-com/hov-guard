// What the extensions for omp, Pi and OpenCode share. These agents have no hooks: they load an
// extension, which hands run.sh each command as Claude Code would, and applies the answer.
import { spawn } from "node:child_process";
import { homedir } from "node:os";
import { delimiter, join } from "node:path";
import { fileURLToPath } from "node:url";

const script = fileURLToPath(new URL("run.sh", import.meta.url));
const data = join(process.env.XDG_DATA_HOME || join(homedir(), ".local/share"), "hov-guard");
// The names that Go has for them. Windows on ARM runs the program for the other processor.
const system = process.platform === "win32" ? "windows" : process.platform;
const processor = system === "windows" ? "amd64" : { x64: "amd64", arm64: "arm64" }[process.arch];
const standIns = join(data, "sessions", `shared-${system}-${processor}`, "bin");

// What a script calls is checked too: rm, git, terraform and the like are looked up in our folder first.
export function standInsFirst(path = "") {
  if (process.env.HOV_GUARD_RM === "off" || !processor) return path;
  return [standIns, ...path.split(delimiter).filter(dir => dir !== standIns)].join(delimiter);
}

export function ask(agent, mode, event) {
  return new Promise(done => {
    const env = { ...process.env, CLAUDE_PLUGIN_DATA: data, HOV_GUARD_AGENT: agent };
    delete env.PLUGIN_DATA;
    const child = spawn("sh", [script, mode], { env });
    let out = "";
    let err = "";
    child.stdout.on("data", text => (out += text));
    child.stderr.on("data", text => (err += text));
    child.stdin.on("error", () => {});
    child.on("error", error => done({ failed: String(error) }));
    child.on("close", code => {
      if (code !== 0) return done({ failed: err.trim() || `its check ended with status ${code}` });
      try {
        done(out.trim() ? JSON.parse(out) : {});
      } catch {
        done({ failed: "its answer could not be read" });
      }
    });
    child.stdin.end(JSON.stringify({ ...event, harness: agent }));
  });
}

// The answer before a command: why it may not run, or the command to run in its place.
export async function check(agent, event) {
  const answer = await ask(agent, "--hook", { hook_event_name: "PreToolUse", tool_name: "Bash", ...event });
  if (answer.failed) return { refused: `hov-guard could not check this command: ${answer.failed}` };
  const said = answer.hookSpecificOutput ?? {};
  if (said.permissionDecision === "deny") return { refused: said.permissionDecisionReason };
  return { command: said.updatedInput?.command, told: said.additionalContext };
}
