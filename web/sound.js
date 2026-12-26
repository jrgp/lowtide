// Lowtide's sound effects, played with Web Audio. The game names a cue and the volume; this
// fetches /assets/<revision>/<cue>.mp3, has the browser decode it and plays it.
//
// Browsers start audio only from a trusted gesture. iOS Safari counts touchend and a touch's
// pointerup but not its pointerdown, and older versions also need a sound started inside the
// gesture, so every input event that may count creates or resumes the context and starts a
// silent buffer synchronously, until the context runs. Safari interrupts the context in the
// background; returning to the page or the next gesture resumes it.
(() => {
  const Context = window.AudioContext || window.webkitAudioContext;
  const revision = document.querySelector('meta[name="assets-version"]').content;
  const maxVoices = 3; // a click can still sound over a strike and its layers
  const late = 1500; // ms a cue may wait for its file before it is no longer timely
  let context = null, output = null, level = 0, resumed = -Infinity; // when resume was last asked
  const loading = new Map(); // cue -> Promise of its decoded sound
  const sounds = new Map(); // cue -> {buffer, offset}
  let voices = []; // {name, jingle, source, playing}, oldest first
  const played = [], latency = [];
  const recent = (list, value) => { list.push(value); if (list.length > 64) list.shift(); };
  const warned = new Set();
  const warnOnce = (key, ...message) => {
    if (!warned.has(key)) { warned.add(key); console.warn("audio:", ...message); }
  };

  // iOS mutes Web Audio with the Ring/Silent switch unless the page asks for media playback
  // (Safari 16.4+), which, like a video, pauses other apps' audio. Sound off hands it back.
  const session = (on) => {
    if (navigator.audioSession) navigator.audioSession.type = on ? "playback" : "auto";
  };

  // WebKit holds a resume's promise until playback is allowed, so each attempt asks again.
  const resume = () => {
    if (!context || context.state === "running") return;
    resumed = performance.now();
    context.resume().catch((error) => console.warn("audio: resume failed:", error));
  };

  const unlock = () => {
    if (!Context) return warnOnce("context", "Web Audio is unavailable; sound is off");
    if (!context) {
      session(level > 0);
      context = new Context();
      context.onstatechange = () => console.info("audio:", context.state);
      console.info("audio:", context.state, `${context.sampleRate} Hz`);
      output = context.createGain();
      output.gain.value = level;
      output.connect(context.destination);
    }
    if (context.state === "running") return;
    const silence = context.createBufferSource();
    silence.buffer = context.createBuffer(1, 1, context.sampleRate);
    silence.connect(context.destination);
    silence.start();
    resume();
  };
  for (const event of ["pointerdown", "pointerup", "touchend", "mousedown", "keydown", "click"]) {
    window.addEventListener(event, unlock, { capture: true, passive: true });
  }
  const wake = () => { if (document.visibilityState === "visible") resume(); };
  document.addEventListener("visibilitychange", wake);
  window.addEventListener("pageshow", wake);

  // The first audible sample: decoders that keep an MP3's encoder delay pad it with silence.
  const onset = (buffer) => {
    const data = buffer.getChannelData(0);
    let i = 0;
    while (i < data.length && Math.abs(data[i]) < 1e-4) i++;
    return i < data.length ? i / buffer.sampleRate : 0;
  };

  const load = (name) => {
    if (!context) return Promise.resolve();
    if (!loading.has(name)) {
      loading.set(name, fetch(`/assets/${revision}/${name}.mp3`)
        .then((response) => {
          if (!response.ok) throw new Error(`${name}.mp3: HTTP ${response.status}`);
          return response.arrayBuffer();
        })
        // The callback form also works in Safari before 14.1.
        .then((data) => new Promise((done, fail) => context.decodeAudioData(data, done, fail)))
        .then((buffer) => { sounds.set(name, { buffer, offset: onset(buffer) }); })
        .catch((error) => {
          loading.delete(name); // a later request tries again
          console.warn("audio: cannot load", name, error);
        }));
    }
    return loading.get(name);
  };

  const halt = (voice) => {
    voice.source.onended = null;
    try { voice.source.stop(); } catch {}
  };

  // Before a cue starts, stop those finished, the same cue (it restarts), other jingles when
  // it is one, and then the oldest non-jingle voices, or failing that the oldest, until
  // there is room.
  const evict = (name, jingle) => {
    voices = voices.filter((v) => {
      const stop = !v.playing || v.name === name || (jingle && v.jingle);
      if (stop) halt(v);
      return !stop;
    });
    while (voices.length >= maxVoices) {
      const i = Math.max(0, voices.findIndex((v) => !v.jingle));
      halt(voices[i]);
      voices.splice(i, 1);
    }
  };

  const start = (name, jingle, asked) => {
    const sound = sounds.get(name);
    if (!sound || level === 0) return;
    if (performance.now() - asked > late) return warnOnce("late", `${name} loaded too late to play`);
    evict(name, jingle);
    const source = context.createBufferSource();
    source.buffer = sound.buffer;
    source.connect(output);
    const voice = { name, jingle, source, playing: true };
    source.onended = () => { voice.playing = false; };
    source.start(0, sound.offset);
    voices.push(voice);
    recent(played, name);
    recent(latency, Math.round((performance.now() - asked) * 10) / 10);
  };

  window.lowtideAudio = {
    unlock,
    play(name, jingle) {
      if (!context || level === 0) return;
      // A suspended context would hold the cue and play it late, on resuming.
      if (context.state !== "running" && performance.now() - resumed > late) return warnOnce("locked", `${name} skipped: audio is ${context.state}`);
      const asked = performance.now();
      if (sounds.has(name)) start(name, jingle, asked);
      else load(name).then(() => start(name, jingle, asked));
    },
    // names is comma-separated, as the game passes it.
    prefetch(names) {
      for (const name of names.split(",")) if (name) load(name);
    },
    setGain(gain) {
      if (context && (gain > 0) !== (level > 0)) session(gain > 0);
      level = gain;
      if (output) output.gain.setValueAtTime(gain, context.currentTime);
      if (gain === 0) {
        voices.forEach(halt);
        voices = [];
      }
    },
    // For window.lowtideSound(): the cues started, how long each took from the request to
    // starting (in ms, before the output's own latency), what is loaded and what is sounding.
    stats() {
      return JSON.stringify({
        Played: played, Latency: latency, Loaded: [...sounds.keys()],
        Sounding: voices.filter((v) => v.playing).map((v) => v.name), State: context ? context.state : "none",
        BaseLatency: context ? context.baseLatency || 0 : 0, OutputLatency: context ? context.outputLatency || 0 : 0,
      });
    },
  };
})();
