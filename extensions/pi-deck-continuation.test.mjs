import { test } from "node:test";
import assert from "node:assert/strict";
import register, { command, statusKey } from "./pi-deck-continuation.ts";

function harness(mode = "rpc") {
	const handlers = new Map();
	const commands = new Map();
	const statuses = [];
	const ctx = {
		mode,
		isIdle: () => true,
		hasPendingMessages: () => false,
		sessionManager: {
			getSessionId: () => "source-id",
			getSessionFile: () => "/sessions/source.jsonl",
		},
		ui: { setStatus(key, text) { statuses.push({ key, text }); } },
	};
	// Any transcript write, model request or private API access would fail:
	// the adapter only receives the documented registration and status methods.
	register({
		on(event, handler) { handlers.set(event, handler); },
		registerCommand(name, definition) { commands.set(name, definition); },
	});
	return {
		ctx, statuses,
		dispatch(event) { handlers.get(event)({}, ctx); },
		inspect(args = "continuation-1") { return commands.get(command).handler(args, ctx); },
	};
}

test("advertises only in RPC mode and clears availability on shutdown", async () => {
	const h = harness();
	h.dispatch("session_start");
	assert.deepEqual(h.statuses, [{ key: statusKey, text: JSON.stringify({ version: 1, kind: "available" }) }]);
	h.dispatch("session_shutdown");
	assert.deepEqual(h.statuses.at(-1), { key: statusKey, text: undefined });
	for (const mode of ["tui", "print", "json"]) {
		const other = harness(mode);
		other.dispatch("session_start");
		other.dispatch("session_shutdown");
		assert.deepEqual(other.statuses, []);
		await assert.rejects(other.inspect(), /Invalid PiDeck continuation/);
	}
});

test("inspection binds its reply to the request and current native identity", async () => {
	const h = harness();
	await h.inspect("continuation-123");
	assert.equal(h.statuses[0].key, statusKey);
	assert.deepEqual(JSON.parse(h.statuses[0].text), {
		version: 1, kind: "inspection", requestID: "continuation-123",
		sessionId: "source-id", sessionFile: "/sessions/source.jsonl",
		isIdle: true, hasPendingMessages: false, backgroundKnown: false, freezeSupported: false,
	});
	h.ctx.sessionManager.getSessionId = () => "replacement";
	h.ctx.sessionManager.getSessionFile = () => undefined;
	await h.inspect("continuation-124");
	assert.equal(JSON.parse(h.statuses.at(-1).text).sessionId, "replacement");
	assert.equal(JSON.parse(h.statuses.at(-1).text).sessionFile, null);
});

test("idle, running and pending observations never claim full background coverage", async () => {
	for (const idle of [true, false]) {
		for (const pending of [true, false]) {
			const h = harness();
			h.ctx.isIdle = () => idle;
			h.ctx.hasPendingMessages = () => pending;
			await h.inspect();
			const reply = JSON.parse(h.statuses[0].text);
			assert.equal(reply.isIdle, idle);
			assert.equal(reply.hasPendingMessages, pending);
			assert.equal(reply.backgroundKnown, false);
			assert.equal(reply.freezeSupported, false);
		}
	}
});

test("malformed requests and freeze attempts have no status or transcript side effects", async () => {
	const h = harness();
	for (const args of ["", "freeze", "continuation-0", "continuation-1 extra", " continuation-1", "continuation-1\n", "continuation-" + "1".repeat(21)]) {
		await assert.rejects(h.inspect(args), /Invalid PiDeck continuation/, args);
	}
	assert.deepEqual(h.statuses, []);
});
