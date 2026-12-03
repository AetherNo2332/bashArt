"""Replay migration acceptance: real Compose/Worker smoke plus browser paths."""
import argparse
import importlib.util
import json
from pathlib import Path
import subprocess
import tempfile
import uuid

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("production_smoke", ROOT / "scripts/verify-production-agent-smoke.py")
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class ReplaySmoke(module.Smoke):
    def __init__(self, directory, output, chrome, playwright_module):
        super().__init__(directory, output)
        self.chrome, self.playwright_module = chrome, playwright_module
        self.env["CANVAS_AGENT_RESIDENT_LIMIT"] = "1"

    def configure_channel_model(self):
        # Exercise the model directory's actual Agent streaming requirement.
        super().configure_channel_model(streaming=True)

    def scenario(self, canvas, name, steps, permission="request_approval", gate=None):
        self.stub("control", {"scenario": name, "steps": steps, "gateStep": gate})
        return self.api("POST", "/agent/runs", {
            "canvasId": canvas, "prompt": "AGENT_PARITY_SCENARIO:" + name,
            "channelId": self.channel, "channelModelKey": "agent-parity-model",
            "permissionMode": permission, "reasoningMode": "off",
            "contextScope": ["canvas"], "skillIds": [],
            "budget": {"maxCredits": 1, "maxSteps": 12}, "idempotencyKey": str(uuid.uuid4()),
        })["run"]

    def dual_worker_fields(self):
        self.compose("up", "-d", "--wait", "--scale", "agent=2", "agent", timeout=240)
        module.wait(lambda: self.api("GET", "/agent/capabilities")["availability"]["readyWorkers"] >= 2)
        worker_ids = self.compose("ps", "-q", "agent").stdout.split()
        workers = json.loads(subprocess.check_output(["docker", "inspect", *worker_ids], text=True, timeout=30))
        hosts = [worker["Config"]["Hostname"] for worker in workers]
        self.check("two isolated Worker containers are running", len(hosts) == 2 and len(set(hosts)) == 2)
        for same_field in (False, True):
            canvas = self.canvas()
            project = self.api("GET", f"/canvas-projects/{canvas}")["project"]
            self.api("PATCH", f"/canvas-projects/{canvas}/operations", {
                "mutationId": str(uuid.uuid4()), "baseRevision": project["revision"],
                "clientCapabilities": ["canvas-reference-fields/v1"],
                "operations": [{"type": "create_node", "id": "shared", "node": {
                    "id": "shared", "type": "text", "title": "original",
                    "position": {"x": 0, "y": 0}, "metadata": {"content": "original"}}}],
            })
            names, runs = [], []
            for index in range(2):
                field = "content" if same_field or index == 0 else "title"
                name = "replay_race_" + uuid.uuid4().hex[:8]
                names.append(name)
                runs.append(self.scenario(canvas, name, [
                    {"tool": "canvas", "args": {"command": f"cat ./shared/{field}.txt"}},
                    {"tool": "canvas", "args": {"command": f"edit ./shared/{field}.txt writer-{index}"}},
                    {"tool": "finish_run", "args": {"summary": "race completed"}},
                ], permission="auto", gate=1))
            module.wait(lambda: set(names).issubset(self.stub("stats")["waiting"]))
            # Both model calls are blocked after their durable read checkpoint.
            # Read the real leases to prove two separate Worker containers own them.
            ids = ",".join("'" + run["id"].replace("'", "''") + "'" for run in runs)
            owners = self.compose("exec", "-T", "postgres", "psql", "-U", self.env["POSTGRES_USER"],
                                  "-d", self.env["POSTGRES_DB"], "-At", "-c",
                                  f"SELECT lease_owner FROM cloud_agent_executions WHERE id IN ({ids})").stdout.splitlines()
            # CanvasBridge stores identity:<last 15 slot characters>; its slot
            # may contain only the tail of Docker's hostname.
            slot_hosts = [owner.split(":")[-1].rsplit("-", 2)[0] for owner in owners]
            self.check("concurrent runs hold leases in distinct Worker containers",
                       len(owners) == 2 and len(set(slot_hosts)) == 2 and
                       all(any(len(slot) >= 8 and host.endswith(slot) for slot in slot_hosts) for host in hosts),
                       workerHosts=hosts, leaseOwners=owners)
            self.stub("control", {"release": names[0]})
            self.complete(runs[0])
            self.stub("control", {"release": names[1]})
            second = self.complete(runs[1])
            node = self.api("GET", f"/canvas-projects/{canvas}")["project"]["nodes"][0]
            failed_writes = [event for event in second.get("events", [])
                             if event["type"] == "tool_failed" and event.get("payload", {}).get("toolName") == "canvas"]
            if same_field:
                self.check("same-field stale write is rejected across two Workers",
                           node["metadata"]["content"] == "writer-0" and len(failed_writes) == 1)
            else:
                self.check("different-field writes both survive across two Workers",
                           node["metadata"]["content"] == "writer-0" and node["title"] == "writer-1" and not failed_writes)

    def execute(self):
        super().execute()
        self.dual_worker_fields()
        self.browser_scenarios()

    def browser_scenarios(self):
        minimal = self.canvas()
        document = self.api("GET", f"/canvas-projects/{minimal}")["project"]
        self.check("minimal API fixture omits editor chat collections", "chatSessions" not in document)
        form_canvas, form_name = self.canvas(), "replay_form_" + uuid.uuid4().hex[:8]
        form = self.scenario(form_canvas, form_name, [
            {"tool": "ask_user", "args": {"question": "填写验收说明", "fields": [
                {"id": "note", "title": "验收说明", "type": "textarea", "required": True}]}},
            {"tool": "finish_run", "args": {"summary": "Browser form received"}},
        ])
        module.wait(lambda: any(event["type"] == "user_question" for event in self.view(form).get("events", [])))
        approval_canvas, approval_name = self.canvas(), "replay_approval_" + uuid.uuid4().hex[:8]
        approval = self.scenario(approval_canvas, approval_name, [
            {"tool": "canvas_get_state", "args": {"view": "edit", "connections": "incident"}},
            {"tool": "canvas", "args": {"command": "new text ui-accepted --prompt approved; new text ui-skipped --prompt rejected"}},
            {"tool": "finish_run", "args": {"summary": "Browser operation choices received"}},
        ])
        pending = module.wait(lambda: (view if (view := self.view(approval))["status"] in {"waiting_approval", *module.TERMINAL} else None))
        self.check("browser operation scenario waits for approval", pending["status"] == "waiting_approval")
        browser_output = self.output.parent / (self.output.stem + "-browser")
        browser_output.mkdir(parents=True, exist_ok=True)
        config = {"base": self.base[:-4], "chrome": self.chrome, "playwrightModule": self.playwright_module,
                  "output": str(browser_output), "minimalCanvas": minimal,
                  "cookies": [{"name": cookie.name, "value": cookie.value} for cookie in self.cookiejar],
                  "form": {"canvas": form_canvas, "scenario": form_name, "run": form["id"]},
                  "approval": {"canvas": approval_canvas, "scenario": approval_name, "run": approval["id"]}}
        result = subprocess.run(["node", str(ROOT / "scripts/verify-replay-browser.mjs")],
                                input=json.dumps(config), capture_output=True, text=True, timeout=480)
        (browser_output / "runner.log").write_text(self.redact(result.stdout + result.stderr), encoding="utf-8")
        self.check("real browser Replay acceptance", result.returncode == 0)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--output", required=True)
    parser.add_argument("--chrome", required=True)
    parser.add_argument("--playwright-module", required=True)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="canvas-replay-smoke-") as directory:
        module.run_smoke(ReplaySmoke(directory, args.output, args.chrome, args.playwright_module))


if __name__ == "__main__":
    main()
