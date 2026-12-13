(function () {
  const loginOverlay = document.getElementById('loginOverlay');
  const loginForm = document.getElementById('loginForm');
  const pinInput = document.getElementById('pinInput');
  const loginError = document.getElementById('loginError');

  const viewer = document.getElementById('viewer');
  const webrtcVideo = document.getElementById('webrtcVideo');
  const streamImg = document.getElementById('stream');
  const pausedBanner = document.getElementById('pausedBanner');

  const controlsWrapper = document.getElementById('controlsWrapper');
  const toggleControlsBtn = document.getElementById('toggleControlsBtn');
  const controlsBar = document.getElementById('controlsBar');
  const pauseBtn = document.getElementById('pauseBtn');
  const resSelect = document.getElementById('resSelect');
  const fpsSelect = document.getElementById('fpsSelect');
  const bitrateSelect = document.getElementById('bitrateSelect');
  const cursorBtn = document.getElementById('cursorBtn');
  const audioBtn = document.getElementById('audioBtn');
  const touchpadBtn = document.getElementById('touchpadBtn');
  const keyboardBtn = document.getElementById('keyboardBtn');
  const quickKeysBar = document.getElementById('quickKeysBar');
  const kbdInput = document.getElementById('kbdInput');
  const fsBtn = document.getElementById('fsBtn');
  const transportStatus = document.getElementById('transportStatus');
  const wakeStatus = document.getElementById('wakeStatus');

  let currentState = null;
  let wakeLock = null;
  let peerConn = null;
  let inputChannel = null;
  let fallbackTriggered = false;
  let touchpadEnabled = false;
  let keyboardOpen = false;

  async function requestWakeLock() {
    if (!('wakeLock' in navigator)) {
      wakeStatus.textContent = 'WakeLock: N/A';
      return;
    }
    try {
      wakeLock = await navigator.wakeLock.request('screen');
      wakeStatus.textContent = 'WakeLock: ON';
      wakeLock.addEventListener('release', () => {
        wakeStatus.textContent = 'WakeLock: OFF';
      });
    } catch (_) {
      wakeStatus.textContent = 'WakeLock: OFF';
    }
  }

  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible' && currentState !== null) {
      requestWakeLock();
    }
  });

  function stopWebRTC() {
    if (inputChannel) {
      try {
        inputChannel.close();
      } catch (_) {}
      inputChannel = null;
    }
    if (peerConn) {
      try {
        peerConn.close();
      } catch (_) {}
      peerConn = null;
    }
    webrtcVideo.srcObject = null;
    webrtcVideo.classList.add('hidden');
  }

  function sendInput(ev) {
    if (inputChannel && inputChannel.readyState === 'open') {
      inputChannel.send(JSON.stringify(ev));
    }
  }

  function stopMJPEG() {
    streamImg.removeAttribute('src');
    streamImg.classList.add('hidden');
  }

  async function fallbackToMJPEG() {
    if (fallbackTriggered) return;
    fallbackTriggered = true;
    transportStatus.textContent = 'MJPEG (Fallback)';
    await updateControls({ mode: 'mjpeg' });
  }

  async function startWebRTC() {
    if (peerConn) return;
    if (typeof RTCPeerConnection === 'undefined') {
      await fallbackToMJPEG();
      return;
    }

    stopMJPEG();
    transportStatus.textContent = 'WebRTC...';

    const pc = new RTCPeerConnection({ iceServers: [] });
    peerConn = pc;

    if (currentState && currentState.controlEnabled) {
      inputChannel = pc.createDataChannel('input', { ordered: true });
    }

    const remoteStream = new MediaStream();
    pc.addTransceiver('video', { direction: 'recvonly' });
    pc.addTransceiver('audio', { direction: 'recvonly' });

    pc.ontrack = (event) => {
      if (event.track && !remoteStream.getTracks().includes(event.track)) {
        remoteStream.addTrack(event.track);
      }
      webrtcVideo.srcObject = remoteStream;
      webrtcVideo.classList.remove('hidden');
      webrtcVideo.play().catch(() => {});
      transportStatus.textContent = 'WebRTC';
    };

    pc.onconnectionstatechange = () => {
      if (pc !== peerConn) return;
      if (pc.connectionState === 'failed') {
        stopWebRTC();
        fallbackToMJPEG();
      }
    };

    try {
      const offer = await pc.createOffer();
      await pc.setLocalDescription(offer);

      const res = await fetch('/api/webrtc/offer', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'same-origin',
        body: JSON.stringify({ sdp: pc.localDescription.sdp }),
      });

      if (!res.ok) {
        throw new Error('offer failed: ' + res.status);
      }

      const data = await res.json();
      await pc.setRemoteDescription({ type: 'answer', sdp: data.sdp });
    } catch (_) {
      stopWebRTC();
      await fallbackToMJPEG();
    }
  }

  function applyState(state) {
    currentState = state;
    resSelect.value = state.resolution;
    fpsSelect.value = String(state.fps);
    bitrateSelect.value = state.bitrate || 'auto';
    cursorBtn.textContent = state.cursor ? 'Cursor: ON' : 'Cursor: OFF';
    pauseBtn.textContent = state.paused ? 'Resume' : 'Pause';
    audioBtn.classList.toggle('hidden', state.mode !== 'webrtc' || !state.audio);
    audioBtn.textContent = webrtcVideo.muted ? 'Audio: OFF' : 'Audio: ON';

    const showControl = state.mode === 'webrtc' && !!state.controlEnabled;
    touchpadBtn.classList.toggle('hidden', !showControl);
    keyboardBtn.classList.toggle('hidden', !showControl);
    if (!showControl) {
      touchpadEnabled = false;
      keyboardOpen = false;
      viewer.classList.remove('touchpad-active');
      quickKeysBar.classList.add('hidden');
      touchpadBtn.classList.remove('active');
      touchpadBtn.textContent = 'Touchpad: OFF';
    }

    if (state.paused) {
      stopWebRTC();
      stopMJPEG();
      pausedBanner.classList.remove('hidden');
      return;
    }

    pausedBanner.classList.add('hidden');
    if (state.mode === 'mjpeg') {
      stopWebRTC();
      transportStatus.textContent = 'MJPEG';
      streamImg.classList.remove('hidden');
      if (!streamImg.getAttribute('src')) {
        streamImg.src = '/stream?t=' + Date.now();
      }
    } else {
      startWebRTC();
    }
  }

  async function initSession() {
    try {
      const res = await fetch('/api/status', { credentials: 'same-origin' });
      if (res.status === 401) {
        loginOverlay.classList.remove('hidden');
        controlsWrapper.classList.add('hidden');
        pinInput.focus();
        return;
      }
      if (!res.ok) {
        return;
      }
      const state = await res.json();
      loginOverlay.classList.add('hidden');
      controlsWrapper.classList.remove('hidden');
      applyState(state);
      requestWakeLock();
    } catch (_) {
      loginOverlay.classList.remove('hidden');
    }
  }

  loginForm.addEventListener('submit', async (e) => {
    e.preventDefault();
    loginError.textContent = '';

    try {
      const res = await fetch('/api/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'same-origin',
        body: JSON.stringify({ pin: pinInput.value.trim() }),
      });

      if (res.ok) {
        pinInput.value = '';
        await initSession();
        return;
      }

      if (res.status === 429) {
        loginError.textContent = 'Too many failed attempts. Please wait 60s.';
      } else {
        loginError.textContent = 'Invalid PIN. Try again.';
      }
      pinInput.select();
    } catch (_) {
      loginError.textContent = 'Connection error.';
    }
  });

  async function updateControls(patch) {
    try {
      const res = await fetch('/api/controls', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'same-origin',
        body: JSON.stringify(patch),
      });
      if (res.status === 401) {
        initSession();
        return;
      }
      if (res.ok) {
        const state = await res.json();
        applyState(state);
      }
    } catch (_) {}
  }

  toggleControlsBtn.addEventListener('click', () => {
    controlsBar.classList.toggle('collapsed');
  });

  pauseBtn.addEventListener('click', () => {
    if (!currentState) return;
    updateControls({ paused: !currentState.paused });
  });

  resSelect.addEventListener('change', () => {
    updateControls({ resolution: resSelect.value });
  });

  fpsSelect.addEventListener('change', () => {
    updateControls({ fps: Number(fpsSelect.value) });
  });

  bitrateSelect.addEventListener('change', () => {
    updateControls({ bitrate: bitrateSelect.value });
  });

  cursorBtn.addEventListener('click', () => {
    if (!currentState) return;
    updateControls({ cursor: !currentState.cursor });
  });

  audioBtn.addEventListener('click', () => {
    webrtcVideo.muted = !webrtcVideo.muted;
    if (!webrtcVideo.muted) {
      webrtcVideo.volume = 1.0;
      webrtcVideo.play().catch(() => {});
    }
    audioBtn.textContent = webrtcVideo.muted ? 'Audio: OFF' : 'Audio: ON';
  });

  touchpadBtn.addEventListener('click', () => {
    touchpadEnabled = !touchpadEnabled;
    viewer.classList.toggle('touchpad-active', touchpadEnabled);
    touchpadBtn.classList.toggle('active', touchpadEnabled);
    touchpadBtn.textContent = touchpadEnabled ? 'Touchpad: ON' : 'Touchpad: OFF';
  });

  keyboardBtn.addEventListener('click', () => {
    keyboardOpen = !keyboardOpen;
    quickKeysBar.classList.toggle('hidden', !keyboardOpen);
    keyboardBtn.classList.toggle('active', keyboardOpen);
    if (keyboardOpen) {
      kbdInput.focus();
    } else {
      kbdInput.blur();
    }
  });

  quickKeysBar.addEventListener('click', (e) => {
    const btn = e.target.closest('button');
    if (!btn) return;
    if (btn.dataset.sym) {
      const sym = Number(btn.dataset.sym);
      sendInput({ t: 'key', sym: sym, down: true });
      sendInput({ t: 'key', sym: sym, down: false });
    } else if (btn.dataset.combo === 'ctrl+c' || btn.dataset.combo === 'ctrl+v') {
      const ctrlSym = 0xffe3;
      const charSym = btn.dataset.combo === 'ctrl+c' ? 0x0063 : 0x0076;
      sendInput({ t: 'key', sym: ctrlSym, down: true });
      sendInput({ t: 'key', sym: charSym, down: true });
      sendInput({ t: 'key', sym: charSym, down: false });
      sendInput({ t: 'key', sym: ctrlSym, down: false });
    }
    if (keyboardOpen) kbdInput.focus();
  });

  const specialKeyMap = {
    Enter: 0xff0d,
    Backspace: 0xff08,
    Tab: 0xff09,
    Escape: 0xff1b,
    ArrowLeft: 0xff51,
    ArrowUp: 0xff52,
    ArrowRight: 0xff53,
    ArrowDown: 0xff54,
  };

  kbdInput.addEventListener('keydown', (e) => {
    const sym = specialKeyMap[e.key];
    if (sym) {
      e.preventDefault();
      sendInput({ t: 'key', sym: sym, down: true });
      sendInput({ t: 'key', sym: sym, down: false });
    }
  });

  kbdInput.addEventListener('input', () => {
    const val = kbdInput.value;
    if (val) {
      sendInput({ t: 'key', text: val });
      kbdInput.value = '';
    }
  });

  // Touchpad gestures: 1-finger drag (move), 1-finger tap (left click),
  // 2-finger tap (right click), 2-finger vertical drag (scroll).
  let touchState = null;
  let pendingMoveX = 0;
  let pendingMoveY = 0;
  let moveRaf = 0;
  let scrollAccum = 0;
  const MOVE_SENSITIVITY = 1.5;

  function flushMove() {
    moveRaf = 0;
    if (pendingMoveX !== 0 || pendingMoveY !== 0) {
      sendInput({ t: 'move', dx: pendingMoveX, dy: pendingMoveY });
      pendingMoveX = 0;
      pendingMoveY = 0;
    }
  }

  viewer.addEventListener('touchstart', (e) => {
    if (!touchpadEnabled) return;
    e.preventDefault();
    const now = performance.now();
    if (e.touches.length === 1) {
      const t = e.touches[0];
      touchState = {
        count: 1,
        startTime: now,
        startX: t.clientX,
        startY: t.clientY,
        lastX: t.clientX,
        lastY: t.clientY,
        moved: false,
      };
    } else if (e.touches.length === 2) {
      const midY = (e.touches[0].clientY + e.touches[1].clientY) / 2;
      touchState = {
        count: 2,
        startTime: now,
        startY: midY,
        lastY: midY,
        moved: false,
      };
      scrollAccum = 0;
    }
  }, { passive: false });

  viewer.addEventListener('touchmove', (e) => {
    if (!touchpadEnabled || !touchState) return;
    e.preventDefault();
    if (e.touches.length === 1 && touchState.count === 1) {
      const t = e.touches[0];
      const dx = (t.clientX - touchState.lastX) * MOVE_SENSITIVITY;
      const dy = (t.clientY - touchState.lastY) * MOVE_SENSITIVITY;
      touchState.lastX = t.clientX;
      touchState.lastY = t.clientY;
      if (Math.hypot(t.clientX - touchState.startX, t.clientY - touchState.startY) > 8) {
        touchState.moved = true;
      }
      pendingMoveX += dx;
      pendingMoveY += dy;
      if (!moveRaf) {
        moveRaf = requestAnimationFrame(flushMove);
      }
    } else if (e.touches.length === 2 && touchState.count === 2) {
      const midY = (e.touches[0].clientY + e.touches[1].clientY) / 2;
      const dy = midY - touchState.lastY;
      touchState.lastY = midY;
      if (Math.abs(midY - touchState.startY) > 10) {
        touchState.moved = true;
      }
      scrollAccum += dy;
      const stepPx = 28;
      if (Math.abs(scrollAccum) >= stepPx) {
        const steps = Math.trunc(scrollAccum / stepPx);
        scrollAccum -= steps * stepPx;
        sendInput({ t: 'scroll', dx: 0, dy: -steps });
      }
    }
  }, { passive: false });

  viewer.addEventListener('touchend', (e) => {
    if (!touchpadEnabled || !touchState) return;
    e.preventDefault();
    if (e.touches.length === 0) {
      const elapsed = performance.now() - touchState.startTime;
      if (!touchState.moved && elapsed < 250) {
        if (touchState.count === 1) {
          sendInput({ t: 'click', b: 'left' });
        } else if (touchState.count === 2) {
          sendInput({ t: 'click', b: 'right' });
        }
      }
      touchState = null;
    }
  }, { passive: false });

  viewer.addEventListener('touchcancel', () => {
    touchState = null;
  });

  fsBtn.addEventListener('click', async () => {
    try {
      if (!document.fullscreenElement && !document.webkitFullscreenElement) {
        if (viewer.requestFullscreen) {
          await viewer.requestFullscreen();
        } else if (viewer.webkitRequestFullscreen) {
          viewer.webkitRequestFullscreen();
        } else {
          viewer.classList.toggle('fake-fullscreen');
        }
      } else {
        if (document.exitFullscreen) {
          await document.exitFullscreen();
        } else if (document.webkitExitFullscreen) {
          document.webkitExitFullscreen();
        }
      }
    } catch (_) {
      viewer.classList.toggle('fake-fullscreen');
    }
  });

  initSession();
})();
