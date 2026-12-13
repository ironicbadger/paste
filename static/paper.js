(() => {
  const drops = document.querySelector("#drops"),
    replay = document.querySelector("#replay");
  const pickPattern = window.pickWallpaper;
  pickPattern();
  const reduce = matchMedia("(prefers-reduced-motion: reduce)");
  const peel = document.querySelector("#peel"),
    flap = document.querySelector("#flap"),
    under = peel.querySelector(".under");
  let frame,
    timer,
    started,
    progress = 0,
    pressing = false;
  function drawCorner(t) {
    progress = t;
    peel.hidden = t <= 0;
    if (t > 0) {
      const f = t * t * (3 - 2 * t);
      const w = 220 * Math.min(1, 1.6 * Math.sqrt(f)),
        h = 166 * f;
      // Reflect the loose corner across the diagonal crease, then bow the free edge.
      const x = (2 * w * h * h) / (w * w + h * h),
        y = (2 * h * w * w) / (w * w + h * h);
      const sag = 16 * Math.sin(t * Math.PI) + 8 * f;
      under.style.clipPath =
        "polygon(0 0," + w / 2.2 + "% 0,0 " + h / 2.5 + "%)";
      flap.setAttribute(
        "d",
        `M0 ${h} Q${w * 0.5} ${h * 0.48} ${w} 0 Q${(w + x) / 2 + 5 * f} ${y * 0.54} ${x} ${y + sag} Q${x * 0.45} ${y + sag + 9 * f} 0 ${h}Z`,
      );
    }
  }
  function loosen(now) {
    const t = Math.max(0, Math.min(1, (now - started) / 3700));
    drawCorner(t);
    if (t < 1) frame = requestAnimationFrame(loosen);
  }
  function releaseAfter(delay) {
    timer = setTimeout(() => {
      started = performance.now();
      frame = requestAnimationFrame(loosen);
    }, delay);
  }
  peel.onclick = () => {
    if (pressing || !progress || reduce.matches) return;
    pressing = true;
    cancelAnimationFrame(frame);
    const from = progress,
      start = performance.now();
    function smooth(now) {
      const t = Math.min(1, Math.max(0, (now - start) / 480));
      drawCorner(from * (1 - t * t * (3 - 2 * t)));
      if (t < 1) frame = requestAnimationFrame(smooth);
      else {
        pressing = false;
        releaseAfter(2200);
      }
    }
    frame = requestAnimationFrame(smooth);
  };
  function play() {
    cancelAnimationFrame(frame);
    clearTimeout(timer);
    pressing = false;
    drops.replaceChildren();
    drawCorner(0);
    if (reduce.matches) return;
    const height = drops.clientHeight;
    const count = Math.max(3, Math.min(9, Math.round(innerWidth / 208)));
    peel.style.width =
      Math.min(innerWidth / count, innerWidth * 0.42, innerHeight * 0.32) +
      "px";
    const strips = Array.from({ length: count }, (_, i) => {
      const strip = document.createElement("div");
      const lane = document.createElement("div"),
        glue = document.createElement("div");
      lane.className = "lane";
      glue.className = "glue";
      const lines = [
        "const wall = [];",
        "function paste(text) {",
        "  wall.push(text);",
        "  return wall;",
        "}",
        "",
        "// fresh paste",
        "const roll = {",
        "  paper: 'print',",
        "  repeat: true",
        "};",
        "",
        "for (let i = 0;",
        "     i < 8; i++) {",
        "  paste(roll.paper);",
        "}",
        "",
        "// smooth edges",
        "wall.join('');",
        "",
      ];
      for (let j = 0; j < height / 20 + 1; j++) {
        const line = document.createElement("span");
        line.textContent = lines[(j + i * 6) % lines.length];
        glue.append(line);
      }
      strip.className = "drop";
      const curl = document.createElement("div"),
        tool = document.createElement("div");
      curl.className = "curl";
      tool.className = "brush";
      strip.append(curl, tool);
      lane.append(glue, strip);
      drops.append(lane);
      return { lane, glue, strip, curl, tool, delay: i * 320 };
    });
    const start = performance.now();
    function paint(now) {
      let running = false;
      for (const { lane, glue, strip, curl, tool, delay } of strips) {
        const elapsed = now - start - delay;
        const t = Math.max(0, Math.min(1, (elapsed - 560) / 2070));
        const flow = Math.max(0, Math.min(1, elapsed / 1950));
        const depth = flow * flow * (3 - 2 * flow) * (height + 60);

        if (t === 1) {
          lane.style.visibility = "hidden";
          continue;
        }
        running = true;
        const progress = t * t * (3 - 2 * t);
        const y = progress * (height + 174) - 52;
        lane.style.setProperty("--edge", Math.max(0, y) + "px");
        lane.style.clipPath = "inset(" + Math.max(0, y - 98) + "px 0 0 0)";
        glue.style.clipPath =
          "inset(" +
          Math.max(0, y) +
          "px 0 " +
          Math.max(0, height - depth) +
          "px 0)";
        strip.style.transform = "translateY(" + y + "px)";
        curl.style.transform = "scaleY(" + (1 - 0.58 * progress) + ")";
        tool.style.transform =
          "translate(" +
          Math.sin(t * 12) * 4 +
          "%," +
          (-54 + 12 * Math.sin(t * 11)) +
          "px) rotate(" +
          Math.cos(t * 12) * 3 +
          "deg)";
      }
      if (running) frame = requestAnimationFrame(paint);
      else {
        drops.replaceChildren();
        releaseAfter(800);
      }
    }
    paint(start);
  }
  reduce.addEventListener("change", () => {
    replay.hidden = reduce.matches;
    play();
  });
  replay.hidden = reduce.matches;
  replay.onclick = () => {
    pickPattern();
    play();
  };
  play();
})();
