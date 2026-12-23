(async () => {
  const control = (label) => {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "nickname-trigger";
    button.textContent = label;
    button.addEventListener("keydown", (event) => {
      if (event.key === "Escape") document.querySelector("canvas").focus();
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
      const bounds = document.querySelector("canvas").getBoundingClientRect();
      const scale = Math.min(bounds.width / gameW, bounds.height / gameH);
      const left = bounds.left + (bounds.width - gameW * scale) / 2;
      const top = bounds.top + (bounds.height - gameH * scale) / 2;
      const place = (button, x, y, w, h) => {
        button.style.left = `${left + x * scale}px`;
        button.style.top = `${top + y * scale}px`;
        button.style.width = `${w * scale}px`;
        button.style.height = `${h * scale}px`;
      };
      place(trigger, x, y, w, h);
      place(reset, rx, ry, rw, rh);
      if (!trigger.isConnected) document.body.append(trigger, reset);
      const value = submitted;
      submitted = null;
      return value;
    },
    hide: () => {
      if (dialog.open) dialog.close();
      if ([trigger, reset].includes(document.activeElement)) document.querySelector("canvas").focus();
      trigger.remove();
      reset.remove();
      submitted = null;
    },
  };
  const status = document.getElementById("boot-status");
  try {
    const go = new Go();
    const response = await fetch("/game.wasm");
    if (!response.ok) throw new Error(`Download failed (${response.status})`);
    const { instance } = await WebAssembly.instantiateStreaming(response, go.importObject);
    await go.run(instance);
  } catch (error) {
    console.error(error);
    status.hidden = false;
    status.textContent = "Could not load the game. Reload to try again.";
  }
})();
