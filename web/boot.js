(async () => {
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
