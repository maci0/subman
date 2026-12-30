// Runs in the page before its own scripts. It provides the two objects Wails
// provides (window.go.app.App and window.runtime), so frontend/src/api.ts
// serves both windows.
(() => {
  const port = window.webkit.messageHandlers.subman;
  const pending = new Map();
  const listeners = new Map();
  let last = 0;

  const App = {};
  for (const method of __METHODS__) {
    App[method] = (...args) =>
      new Promise((resolve, reject) => {
        const id = ++last;
        pending.set(id, { resolve, reject });
        port.postMessage(JSON.stringify({ id, method, args }));
      });
  }
  window.go = { app: { App } };

  window.runtime = {
    EventsOn(name, fn) {
      const set = listeners.get(name) ?? new Set();
      listeners.set(name, set.add(fn));
      return () => set.delete(fn);
    },
    BrowserOpenURL(url) {
      port.postMessage(JSON.stringify({ open: String(url) }));
    },
  };

  Object.defineProperty(window, "__subman", {
    value: Object.freeze({
      reply(id, error, result) {
        const call = pending.get(id);
        pending.delete(id);
        if (error === null) {
          call?.resolve(result);
        } else {
          call?.reject(new Error(error));
        }
      },
      emit(name, data) {
        for (const fn of listeners.get(name) ?? []) {
          fn(data);
        }
      },
    }),
  });

  // The browser's own context menu (Reload, Back) only appears where there is
  // text to edit or copy.
  window.addEventListener("contextmenu", (e) => {
    const field = e.target.closest?.("input, textarea, [contenteditable]");
    if (!field && String(window.getSelection()) === "") {
      e.preventDefault();
    }
  });
})();
