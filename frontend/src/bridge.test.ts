import { expect, test } from "bun:test";
import { runInNewContext } from "node:vm";

// The macOS window without cgo injects internal/window/bridge.js. This runs it
// against a stand-in window and settles its calls as the Go side does.
test("bridge.js provides the calls and events api.ts uses", async () => {
  const source = await Bun.file(`${import.meta.dir}/../../internal/window/bridge.js`).text();
  const posted: unknown[] = [];
  const win: any = {
    webkit: { messageHandlers: { subman: { postMessage: (m: string) => posted.push(JSON.parse(m)) } } },
    addEventListener: () => {},
  };
  runInNewContext(source.replace("__METHODS__", '["Poll","Delete"]'), { window: win, Map, Set, Promise, JSON, Object, String, Error });

  const poll = win.go.app.App.Poll();
  const del = win.go.app.App.Delete("a");
  expect(posted).toEqual([
    { id: 1, method: "Poll", args: [] },
    { id: 2, method: "Delete", args: ["a"] },
  ]);
  win.__subman.reply(2, "denied", null);
  win.__subman.reply(1, null, { ok: true });
  expect(await poll).toEqual({ ok: true });
  await expect(del).rejects.toThrow("denied");

  const seen: string[] = [];
  const off = win.runtime.EventsOn("polled", (id: string) => seen.push(id));
  win.__subman.emit("polled", "x");
  off();
  win.__subman.emit("polled", "y");
  expect(seen).toEqual(["x"]);

  win.runtime.BrowserOpenURL("https://example.com/");
  expect(posted.at(-1)).toEqual({ open: "https://example.com/" });
});
