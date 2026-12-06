import { test } from "node:test";
import assert from "node:assert/strict";
import childProcess from "node:child_process";
import { EventEmitter } from "node:events";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { syncBuiltinESMExports } from "node:module";
import { tmpdir } from "node:os";
import { join } from "node:path";

const { default: register } = await import("./pi-deck-trash-guard.ts");

test("the Windows trash guard runs PowerShell without a console window", { skip: process.platform !== "win32" }, async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "pideck-trash-test-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const target = join(dir, "note.txt");
  await writeFile(target, "keep this fixture");

  for (const [key, value] of Object.entries({
    PIDECK_TRASH_GUARD: "1",
    PIDECK_TRASH_GUARD_STAGING_DIR: join(dir, "staging"),
  })) {
    const previous = process.env[key];
    process.env[key] = value;
    t.after(() => previous === undefined ? delete process.env[key] : process.env[key] = previous);
  }

  // Capture the actual launch options without touching the OS recycle bin.
  const spawn = t.mock.method(childProcess, "spawn", () => {
    const child = new EventEmitter();
    queueMicrotask(() => child.emit("close", 0));
    return child;
  });
  syncBuiltinESMExports();
  t.after(() => {
    spawn.mock.restore();
    syncBuiltinESMExports();
  });

  let onToolCall;
  await register({ on: (event, handler) => { assert.equal(event, "tool_call"); onToolCall = handler; } });
  await onToolCall({ toolName: "bash", input: { command: `rm -- "${target.replaceAll("\\", "/")}"` } });

  assert.equal(spawn.mock.callCount(), 1);
  const [file, , options] = spawn.mock.calls[0].arguments;
  assert.equal(file, "powershell.exe");
  assert.equal(options.windowsHide, true);
});
