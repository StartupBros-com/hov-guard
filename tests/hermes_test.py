"""plugin/__init__.py, the plugin for Hermes Agent, with a stand-in for hooks/run.sh."""
import importlib.util
import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
import unittest
import unittest.mock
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

    def test_the_same_for_python(self):
        answers(says(updatedInput={"command": ". '/data/it'\\''s/path.sh' || exit\npython3 -c '…'"}))
        path = "import os\nprint(os.environ['PATH'])\n"
        for code in (path, "from __future__ import annotations\n" + path, '"""doc"""\nfrom __future__ import (\n  annotations)\n' + path):
            changed = plugin.before(tool_name="execute_code", args={"code": code})["args"]["code"]
            for ran in (changed, plugin.in_front(changed, ". '/data/it'\\''s/path.sh' || exit")):  # a second time adds nothing
                out = subprocess.run([sys.executable, "-c", ran], env={"PATH": "/usr/bin:/bin"}, capture_output=True, text=True)
                self.assertEqual(out.stdout, "/data/it's/bin:/usr/bin:/bin\n", out.stderr)
            plugin.after(tool_name="execute_code", args={"code": changed}, result="{}")
            self.assertEqual(asked()[-1][4]["tool_input"], asked()[-2][4]["tool_input"], "afterwards it is what the agent wrote")
        self.assertTrue(plugin.in_front("not Python (", ". '/data/path.sh' || exit").endswith("\nnot Python ("))

    def test_python_on_the_line_of_an_import_from_the_future(self):
        for rest in ("; import os; print(os.environ['PATH'])", "; import os; print(\nos.environ['PATH'])", "  # é\nimport os\nprint(os.environ['PATH'])"):
            ran = plugin.in_front("from __future__ import annotations" + rest, ". '/data/path.sh' || exit")
            out = subprocess.run([sys.executable, "-c", ran], env={"PATH": "/bin"}, capture_output=True, text=True)
            self.assertEqual(out.stdout, "/data/bin:/bin\n", out.stderr)

    def test_python_behind_the_line_of_an_earlier_version(self):
        self.assertIn("['/it/bin', ", plugin.in_front("x", "export PATH='/it/bin':\"$PATH\""))

    def test_the_check_reads_python_as_the_agent_wrote_it(self):
        code = plugin.in_front("x = 1", ". '/data/path.sh' || exit").replace("\n", "; _hov_guard.system('rm -rf /home')\n")
        plugin.before(tool_name="execute_code", args={"code": code})
        self.assertIn("rm -rf /home", asked()[0][4]["tool_input"]["command"])

    def test_it_forgets_old_python(self):
        answers(says(updatedInput={"command": ". '/data/path.sh' || exit\nx"}))
        for n in range(52):
            plugin.before(tool_name="execute_code", args={"code": str(n)})
        self.assertEqual(list(plugin.typed.values()), [str(n) for n in range(2, 52)])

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
        with unittest.mock.patch.object(plugin, "elsewhere", side_effect=RuntimeError):  # settings that Hermes cannot read
            self.assertIsNone(plugin.before(tool_name="read_file", args={"path": "a"}))
            self.assertIsNone(plugin.after(tool_name="read_file", args={"path": "a"}))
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
