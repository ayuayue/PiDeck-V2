/**
 * Read-only continuation preflight over pi's public extension API.
 *
 * Idle and pending-message observations do not cover other extensions' timers,
 * child processes or direct session writes. This adapter never grants a freeze.
 */
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

export const command = "pideck-continuation";
export const statusKey = "pideck:continuation";

export default function register(pi: ExtensionAPI): void {
	pi.on("session_start", (_event, ctx) => {
		if (ctx.mode === "rpc") {
			ctx.ui.setStatus(statusKey, JSON.stringify({ version: 1, kind: "available" }));
		}
	});
	pi.on("session_shutdown", (_event, ctx) => {
		if (ctx.mode === "rpc") ctx.ui.setStatus(statusKey, undefined);
	});
	pi.registerCommand(command, {
		description: "Inspect PiDeck continuation foreground state without freezing the session",
		handler: async (args, ctx) => {
			if (ctx.mode !== "rpc" || args !== args.trim() || !/^continuation-[1-9]\d{0,19}$/.test(args)) {
				throw new Error("Invalid PiDeck continuation inspection request.");
			}
			ctx.ui.setStatus(statusKey, JSON.stringify({
				version: 1,
				kind: "inspection",
				requestID: args,
				sessionId: ctx.sessionManager.getSessionId(),
				sessionFile: ctx.sessionManager.getSessionFile() ?? null,
				isIdle: ctx.isIdle(),
				hasPendingMessages: ctx.hasPendingMessages(),
				backgroundKnown: false,
				freezeSupported: false,
			}));
		},
	});
}
