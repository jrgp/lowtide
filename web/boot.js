(async () => {
  const canvas = () => document.querySelector("canvas");
  // place returns a function that positions an element over the canvas at game coordinates.
  const place = (gameW, gameH) => {
    const bounds = canvas().getBoundingClientRect();
    const scale = Math.min(bounds.width / gameW, bounds.height / gameH);
    const left = bounds.left + (bounds.width - gameW * scale) / 2;
    const top = bounds.top + (bounds.height - gameH * scale) / 2;
    return (element, x, y, w, h) => {
      element.style.left = `${left + x * scale}px`;
      element.style.top = `${top + y * scale}px`;
      element.style.width = `${w * scale}px`;
      element.style.height = `${h * scale}px`;
    };
  };
  const control = (label) => {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "nickname-trigger";
    button.textContent = label;
    button.addEventListener("keydown", (event) => {
      if (event.key === "Escape") canvas().focus();
    });
    return button;
  };
  const trigger = control("Edit nickname");
  const reset = control("Reset to Discord display name");
  const dialog = document.getElementById("nickname-editor").content.firstElementChild.cloneNode(true);
  const input = dialog.querySelector("input");
  const form = dialog.querySelector("form");
  const announcement = document.getElementById("nickname-status");
  let name = "", submitted = null;
  const open = () => {
    if (!trigger.isConnected || dialog.open) return;
    document.body.append(dialog);
    input.value = name;
    dialog.showModal();
    // Keep focus inside the actual click so iOS will open its software keyboard.
    input.focus();
    input.select();
  };
  trigger.addEventListener("click", open);
  reset.addEventListener("click", () => { submitted = true; });
  form.querySelector('[type="button"]').addEventListener("click", () => dialog.close());
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    submitted = input.value;
    dialog.close();
  });
  dialog.addEventListener("close", () => {
    if (dialog.open) return;
    dialog.remove();
    if (trigger.isConnected) trigger.focus();
  });
  window.lowtideNickname = {
    open,
    active: () => dialog.open,
    announce: (text) => { announcement.textContent = text; },
    sync: (current, x, y, w, h, rx, ry, rw, rh, gameW, gameH) => {
      name = current;
      const at = place(gameW, gameH);
      at(trigger, x, y, w, h);
      at(reset, rx, ry, rw, rh);
      if (!trigger.isConnected) document.body.append(trigger, reset);
      const value = submitted;
      submitted = null;
      return value;
    },
    hide: () => {
      if (dialog.open) dialog.close();
      if ([trigger, reset].includes(document.activeElement)) canvas().focus();
      trigger.remove();
      reset.remove();
      submitted = null;
    },
  };
  // Pages the game links to open in a new tab so the game stays connected. Real links lie
  // over the canvas's link buttons, and Enter on a focused one opens it from the key
  // handler: browsers, Safari in particular, only open tabs from a click or key handler.
  const links = new Map();
  let focusedLink = "";
  window.lowtideLinks = {
    sync: (focused, gameW, gameH, ...specs) => {
      focusedLink = focused;
      const at = place(gameW, gameH);
      const shown = new Set();
      for (let n = 0; n < specs.length; n += 6) {
        const [href, label, x, y, w, h] = specs.slice(n, n + 6);
        let link = links.get(href);
        if (!link) {
          link = document.createElement("a");
          link.className = "game-link";
          link.href = href;
          link.target = "_blank";
          link.rel = "noopener";
          link.tabIndex = -1;
          link.textContent = `${label} (opens in a new tab)`;
          // Keep the game's keyboard controls working after the click.
          link.addEventListener("click", () => setTimeout(() => canvas().focus()));
          links.set(href, link);
          document.body.append(link);
        }
        at(link, x, y, w, h);
        shown.add(href);
      }
      for (const [href, link] of links) {
        if (!shown.has(href)) {
          link.remove();
          links.delete(href);
        }
      }
    },
  };
  document.addEventListener("keydown", (event) => {
    if (focusedLink && !event.repeat && ["Enter", " ", "e", "E"].includes(event.key) && !document.querySelector("dialog[open]")) {
      window.open(focusedLink, "_blank", "noopener");
    }
  });
  const status = document.getElementById("boot-status");
  // A page kept from before a deploy names a game binary the server no longer has. Reload
  // once per build for the current page; the game shares this key to stop reload loops.
  const reloadForUpdate = () => {
    const build = document.querySelector('meta[name="client-build"]').content;
    try {
      if (sessionStorage.getItem("lowtide-reloaded-build") === build) return false;
      sessionStorage.setItem("lowtide-reloaded-build", build);
    } catch {
      return false;
    }
    status.hidden = false;
    status.textContent = "A new version of Lowtide is available. Reloading…";
    location.reload();
    return true;
  };
  try {
    const go = new Go();
    const response = await fetch("/game.wasm");
    if (response.status === 404 && reloadForUpdate()) return;
    if (!response.ok) throw new Error(`Download failed (${response.status})`);
    const { instance } = await WebAssembly.instantiateStreaming(response, go.importObject);
    await go.run(instance);
  } catch (error) {
    console.error(error);
    status.hidden = false;
    status.textContent = "Could not load the game. Reload to try again.";
  }
})();
