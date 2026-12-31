"""plugin/__init__.py, the plugin for Hermes Agent, with a stand-in for hooks/run.sh."""
import importlib.util
import json
import os
import shutil
import sys
import tempfile
import time
import unittest
from pathlib import Path

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parent.parent
TMP = Path(tempfile.mkdtemp(prefix="hov-guard-hermes-"))
unittest.addModuleCleanup(shutil.rmtree, TMP)
(TMP / "hooks").mkdir()
(TMP / "work").mkdir()
shutil.copy(ROOT / "plugin" / "__init__.py", TMP)
LOG = TMP / "log"
os.environ.pop("TERMINAL_ENV", None)
os.environ["XDG_DATA_HOME"] = str(TMP / "share")
os.environ["PLUGIN_DATA"] = "/of/another/agent"
os.chdir(TMP / "work")

spec = importlib.util.spec_from_file_location("hov_guard", TMP / "__init__.py")
plugin = importlib.util.module_from_spec(spec)
spec.loader.exec_module(plugin)


def answers(text="", code=0, first=""):
    (TMP / "hooks" / "run.sh").write_text(
        f"{first}\nprintf '%s %s %s %s ' \"$1\" \"$HOV_GUARD_AGENT\" \"$CLAUDE_PLUGIN_DATA\" \"${{PLUGIN_DATA-none}}\" >>'{LOG}'\n"
        f"cat >>'{LOG}'\necho >>'{LOG}'\ncat <<'END'\n{text}\nEND\nexit {code}\n")


def asked():
    lines = LOG.read_text().splitlines() if LOG.exists() else []
    return [(*line.split(" ", 4)[:4], json.loads(line.split(" ", 4)[4])) for line in lines]


def says(**said):
    return json.dumps({"hookSpecificOutput": said})


class Hermes(unittest.TestCase):
    def setUp(self):
        LOG.unlink(missing_ok=True)
        plugin.notices.clear()
        answers()

    def test_the_hooks_it_names_are_the_ones_it_has(self):
        names = []
        plugin.register(type("Context", (), {"register_hook": lambda _, name, call: names.append(name)})())
        while not asked():  # the start, which nothing waits for
            time.sleep(0.01)
        manifest = (ROOT / "plugin" / "plugin.yaml").read_text()
        self.assertEqual(names, [line[4:] for line in manifest.splitlines() if line.startswith("  - ")])

    def test_a_command_is_asked_about_in_the_words_of_claude_code(self):
        self.assertIsNone(plugin.before(tool_name="terminal", args={"command": "ls", "background": True}, session_id="s", task_id="t"))
        [(mode, agent, data, other, event)] = asked()
        self.assertEqual((mode, agent, data, other), ("--hook", "hermes", str(TMP / "share" / "hov-guard"), "none"))
        self.assertEqual(event, {
            "hook_event_name": "PreToolUse", "session_id": "s", "cwd": os.path.join(os.getcwd(), ""), "tool_name": "Bash",
            "tool_input": {"command": "ls", "run_in_background": True}, "harness": "hermes"})

    def test_a_folder_of_its_own(self):
        for workdir, wanted in (("sub", os.path.join(os.getcwd(), "sub")), ("/srv", "/srv"), ("~", os.path.expanduser("~"))):
            plugin.before(tool_name="terminal", args={"command": "ls", "workdir": workdir})
            self.assertEqual(asked()[-1][4]["cwd"], wanted)

    def test_a_refusal(self):
        answers(says(permissionDecision="deny", permissionDecisionReason="no"))
        self.assertEqual(plugin.before(tool_name="terminal", args={"command": "x"}), {"action": "block", "message": "no"})

    def test_a_line_in_front(self):
        answers(says(updatedInput={"command": "new"}))
        self.assertEqual(plugin.before(tool_name="terminal", args={"command": "x"}), {"action": "modify", "args": {"command": "new"}})
        self.assertIsNone(plugin.before(tool_name="execute_code", args={"code": "x"}), "code is not a command that could have one")

    def test_code_is_read_as_the_command_that_runs_it(self):
        plugin.before(tool_name="execute_code", args={"code": "print('a')"})
        self.assertEqual(asked()[0][4]["tool_input"]["command"], "python3 -c 'print('\\''a'\\'')'")

    def test_a_check_that_fails_refuses(self):
        for text, code in (("", 1), ("not JSON", 0)):
            answers(text, code)
            self.assertEqual(plugin.before(tool_name="terminal", args={"command": "x"})["action"], "block")

    def test_a_check_that_hangs_is_ended(self):
        answers(first="exec sleep 30")
        answer, failed = plugin.ask("--hook", {}, 0.2)
        self.assertEqual((answer, failed), ({}, "its check took more than 0.2 seconds"))

    def test_other_tools_and_other_machines_are_left_alone(self):
        self.assertIsNone(plugin.before(tool_name="read_file", args={"path": "a"}))
        os.environ["TERMINAL_ENV"] = "docker"
        self.addCleanup(os.environ.pop, "TERMINAL_ENV")
        self.assertIsNone(plugin.before(tool_name="terminal", args={"command": "x"}))
        self.assertIsNone(plugin.after(tool_name="terminal", args={"command": "x"}, result="{}"))
        self.assertEqual(asked(), [])

    def test_a_loss_is_told_inside_the_result(self):
        answers(says(additionalContext="it took .env"))
        told = plugin.after(tool_name="terminal", args={"command": "x"}, result='{"output": "é", "exit_code": 1}')
        self.assertEqual(json.loads(told), {"output": "é\n\nit took .env", "exit_code": 1})
        told = plugin.after(tool_name="terminal", args={"command": "x"}, result='{"output": null}')
        self.assertEqual(json.loads(told), {"output": "it took .env"})
        self.assertEqual(plugin.after(tool_name="terminal", args={"command": "x"}, result="text"), "text\n\nit took .env")
        answers()
        self.assertIsNone(plugin.after(tool_name="terminal", args={"command": "x"}, result='{"output": "a"}'))

    def test_a_command_that_went_to_the_background(self):
        plugin.after(tool_name="terminal", args={"command": "x"}, result='{"output": "started", "session_id": "proc_1"}')
        self.assertTrue(asked()[0][4]["tool_input"]["run_in_background"])

    def test_a_file_the_agent_wrote_is_its_own(self):
        self.assertIsNone(plugin.after(tool_name="patch", args={}, result='{"files_modified": ["/work/a", "/work/b"]}'))
        self.assertEqual([(event["tool_name"], event["tool_input"]["file_path"]) for *_, event in asked()], [("Write", "/work/a"), ("Write", "/work/b")])

    def test_a_session_without_the_check_tells_the_agent_once(self):
        answers('{"systemMessage": "not on"}')
        with self.assertLogs(plugin.log, "WARNING"):
            plugin.start(session_id="s")
            while not plugin.notices:
                time.sleep(0.01)
        self.assertEqual(plugin.tell(), {"context": "not on"})
        self.assertIsNone(plugin.tell())


if __name__ == "__main__":
    unittest.main()
