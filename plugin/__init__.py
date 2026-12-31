"""hov-guard in Hermes Agent, which takes a plugin in Python.

It hands hooks/run.sh each command as Claude Code would, and applies the answer.
"""

import json
import logging
import os
import subprocess
import threading
from pathlib import Path

SCRIPT = Path(__file__).parent / "hooks" / "run.sh"
LIMIT = 25  # Hermes gives a hook 30 seconds, and then refuses every command for a minute
log = logging.getLogger(__name__)
notices = []  # what the agent is still to be told


def shell():
    """On Windows, the Bash that Hermes brings and runs commands with. Elsewhere the system has one."""
    if os.name == "nt":
        try:
            import pm.shell
            return str(pm.shell.bash() or "sh")
        except ImportError:
            pass
    return "sh"


def ask(mode, event, limit=LIMIT):
    """The answer of the check, and what went wrong with it."""
    share = os.environ.get("XDG_DATA_HOME") or Path.home() / ".local" / "share"
    env = {**os.environ, "CLAUDE_PLUGIN_DATA": str(Path(share) / "hov-guard"), "HOV_GUARD_AGENT": "hermes"}
    env.pop("PLUGIN_DATA", None)
    try:
        done = subprocess.run([shell(), str(SCRIPT), mode], input=json.dumps({**event, "harness": "hermes"}),
                              capture_output=True, text=True, encoding="utf-8", errors="replace", env=env, timeout=limit)
        if done.returncode:
            return {}, done.stderr.strip() or f"its check ended with status {done.returncode}"
        return (json.loads(done.stdout) if done.stdout.strip() else {}), ""
    except subprocess.TimeoutExpired:
        return {}, f"its check took more than {limit} seconds"
    except (OSError, ValueError) as error:
        return {}, str(error)


def elsewhere():
    """Whether commands run in a container or on another machine, which the check cannot look at."""
    try:
        from terminal_backends.terminal_scope import terminal_env as setting
    except ImportError:
        setting = os.environ.get
    return setting("TERMINAL_ENV", "local") not in ("", "local")


def folder(args, task_id):
    """The folder a command runs in: a cd lives on into the next one."""
    now = None
    try:
        from tools.terminal_tool import tool_session_cwd
        now = tool_session_cwd(task_id)
    except ImportError:
        pass
    if not now:
        try:
            from agent.runtime_cwd import resolve_agent_cwd
            now = resolve_agent_cwd()
        except ImportError:
            now = os.getcwd()
    return os.path.join(now, os.path.expanduser(args.get("workdir") or ""))


def event(name, tool, args, session_id, task_id):
    """A call of a tool that runs something in the words of Claude Code, None for any other tool."""
    if tool == "terminal" and isinstance(args.get("command"), str):
        given = {"command": args["command"], "run_in_background": bool(args.get("background"))}
    elif tool == "execute_code" and isinstance(args.get("code"), str):  # read as the command that would run it
        given = {"command": "python3 -c '" + args["code"].replace("'", "'\\''") + "'"}
    else:
        return None
    return {"hook_event_name": name, "session_id": session_id or task_id or "hermes", "cwd": folder(args, task_id),
            "tool_name": "Bash", "tool_input": given}


def before(tool_name="", args=None, session_id="", task_id="", **_):
    call = None if elsewhere() else event("PreToolUse", tool_name, args or {}, session_id, task_id)
    if call is None:
        return None
    answer, failed = ask("--hook", call)
    if failed:
        return {"action": "block", "message": f"hov-guard could not check this command: {failed}"}
    said = answer.get("hookSpecificOutput") or {}
    if said.get("permissionDecision") == "deny":
        return {"action": "block", "message": said.get("permissionDecisionReason") or "hov-guard refused this command."}
    changed = (said.get("updatedInput") or {}).get("command")
    if changed and tool_name == "terminal":
        return {"action": "modify", "args": {"command": changed}}
    return None


def after(tool_name="", args=None, result="", session_id="", task_id="", **_):
    if elsewhere():
        return None
    args = args or {}
    try:
        came = json.loads(result)
    except (TypeError, ValueError):
        came = None
    if not isinstance(came, dict):
        came = {}
    if tool_name in ("write_file", "patch"):
        for path in came.get("files_modified") or []:
            ask("--after", {"hook_event_name": "PostToolUse", "session_id": session_id or task_id or "hermes",
                            "cwd": folder({}, task_id), "tool_name": "Write", "tool_input": {"file_path": path}})
        return None
    call = event("PostToolUse", tool_name, args, session_id, task_id)
    if call is None:
        return None
    if str(came.get("session_id", "")).startswith("proc_"):  # it goes on in the background, asked for or not
        call["tool_input"]["run_in_background"] = True
    answer, _failed = ask("--after", {**call, "tool_response": str(came.get("output", result))})
    told = (answer.get("hookSpecificOutput") or {}).get("additionalContext")
    if not told:
        return None
    if not came:
        return f"{result}\n\n{told}"
    # What reads the result can be a program of the agent's, so it stays the JSON it was.
    came["output"] = f"{came.get('output') or ''}\n\n{told}".lstrip()
    return json.dumps(came, ensure_ascii=False)


def start(session_id="", **_):
    """Not waited for: the first one after an install downloads the program. A command waits for that."""
    def run():
        answer, failed = ask("--session-start", {"hook_event_name": "SessionStart", "session_id": session_id or "hermes",
                                                 "cwd": os.path.expanduser("~")}, 60)
        notice = answer.get("systemMessage") or (failed and f"hov-guard: {failed}")
        if notice:
            log.warning("%s", notice)
            notices[:] = [notice]
    threading.Thread(target=run, name="hov-guard", daemon=True).start()


def tell(**_):
    return {"context": notices.pop()} if notices else None


def register(ctx):
    ctx.register_hook("on_session_start", start)
    ctx.register_hook("pre_llm_call", tell)
    ctx.register_hook("pre_tool_call", before)
    ctx.register_hook("transform_tool_result", after)
    start()
