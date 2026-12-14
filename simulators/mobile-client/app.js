(() => {
  'use strict';
  const params = new URLSearchParams(location.search);
  const apiInput = document.getElementById('apiBase');
  const savedApiBase = localStorage.getItem('sim01.apiBase');
  const migratedApiBase = savedApiBase === 'http://localhost:8080' ? '' : savedApiBase;
  const defaultApiBase = location.protocol === 'https:' ? location.origin : 'http://localhost:18082';
  apiInput.value = (params.get('apiBase') || migratedApiBase || defaultApiBase).replace(/\/$/, '');
  const clientsRoot = document.getElementById('clients');
  const clients = [];
  let authSession = null;
  let authExpiryHandling = null;
  const letters = ['A', 'B', 'C', 'D'];
  const defaults = (() => { try { return JSON.parse(localStorage.getItem('sim01.clients') || '[]'); } catch (_) { return []; } })();

  function element(tag, className, text) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined) node.textContent = text;
    return node;
  }
  function makeClient(index) {
    const card = element('article', 'client'); card.dataset.client = String(index);
    const phone = element('div', 'phone');
    const head = element('div', 'client-head');
    const title = element('h2', '', `Subscriber ${letters[index]}`);
    const badge = element('span', 'pill', 'SIGNED OUT'); badge.dataset.state = '';
    head.append(title, badge);
    const ids = element('div', 'identity');
    const subLabel = element('label', '', 'Subscriber identity');
    const sub = element('input'); sub.type = 'text'; sub.placeholder = 'e.g. TM-SUB-0003'; sub.autocomplete = 'off'; sub.spellcheck = false; sub.dataset.subscriber = '';
    const savedSubscriber = defaults[index]?.subscriberId || params.get(`subscriber${index + 1}`);
    sub.value = savedSubscriber && !/^SIM01-A-0[1-4]$/.test(savedSubscriber) ? savedSubscriber : `basnet${index + 1}`;
    subLabel.append(sub);
    const camLabel = element('label', '', 'Authorized camera');
    const camera = element('select'); camera.disabled = true; camera.dataset.camera = '';
    const empty = element('option', '', 'Load assignments'); empty.value = ''; camera.append(empty); camLabel.append(camera);
    camLabel.hidden = true;
    ids.append(subLabel, camLabel);
    const authPanel = element('div', 'subscriber-auth');
    const authStatus = element('span', 'subscriber-auth-status', 'Signed out'); authStatus.setAttribute('role', 'status');
    const authButton = element('button', 'subscriber-auth-button', 'Sign in with Authentik'); authButton.type = 'button';
    const authLink = element('a', 'subscriber-auth-link', 'Open Authentik login'); authLink.target = '_blank'; authLink.rel = 'noopener noreferrer'; authLink.hidden = true;
    authPanel.append(authStatus, authButton, authLink);
    const claimPanel = element('form', 'claim-panel'); claimPanel.hidden = true;
    const claimTitle = element('strong', '', 'Claim a synthetic camera');
    const claimCamera = element('input'); claimCamera.type = 'text'; claimCamera.autocomplete = 'off'; claimCamera.spellcheck = false; claimCamera.placeholder = 'Camera ID, e.g. TM-CAM-9001'; claimCamera.setAttribute('aria-label', 'Camera ID to claim');
    const claimProof = element('input'); claimProof.type = 'password'; claimProof.autocomplete = 'off'; claimProof.placeholder = 'One-time claim proof'; claimProof.setAttribute('aria-label', 'One-time camera claim proof');
    const claimButton = element('button', '', 'Claim camera'); claimButton.type = 'submit';
    const claimStatus = element('span', 'claim-status', 'Use only the synthetic claim proof supplied for this lab.'); claimStatus.setAttribute('role', 'status');
    claimPanel.append(claimTitle, claimCamera, claimProof, claimButton, claimStatus);
    const name = element('div', 'cam-name', 'Camera details unavailable'); name.dataset.cameraName = ''; name.hidden = true;
    const video = element('div', 'video-box'); video.dataset.video = '';
    video.append(element('span', 'video-placeholder', 'Select an assigned camera and start playback'));
    const controls = element('div', 'controls'); controls.hidden = true;
    const play = element('button', 'play', 'Play'); play.type = 'button'; play.disabled = true; play.dataset.play = '';
    const stop = element('button', 'stop', 'Stop'); stop.type = 'button'; stop.disabled = true; stop.dataset.stop = '';
    const reconnect = element('button', '', 'Reconnect'); reconnect.type = 'button'; reconnect.disabled = true; reconnect.dataset.reconnect = '';
    const mute = element('button', '', 'Mute'); mute.type = 'button'; mute.disabled = true; mute.dataset.mute = ''; mute.setAttribute('aria-pressed', 'false');
    controls.append(play, stop, reconnect, mute);
    const status = element('div', 'client-status', 'Waiting for demo assignment'); status.dataset.status = ''; status.setAttribute('role', 'status'); status.hidden = true;
    const metrics = element('div', 'client-metrics'); metrics.hidden = true;
    metrics.innerHTML = '<span>Playback <b data-duration>—</b></span><span>Player <b data-player-state>closed</b></span><span>Video frames <b>test harness only</b></span><span>WebRTC stats <b>not exposed</b></span><span>Audio track <b data-audio>unknown</b></span><span>Bitrate / loss <b>test harness only</b></span>';
    const caps = element('div', 'capability-row'); caps.hidden = true; caps.setAttribute('aria-live', 'polite');
    phone.append(head, authPanel, ids, claimPanel, name, video, controls, status, metrics, caps); card.append(phone); clientsRoot.append(card);
    const state = { index, card, sub, camera, cameraLabel: camLabel, name, video, controls, metrics, caps, badge, status, authStatus, authButton, authLink, claimPanel, claimCamera, claimProof, claimButton, claimStatus, play, stop, reconnect, mute, assignments: [], session: null, sessionCameraId: '', playerFrame: null, playerLoaded: false, playerReady: null, playerStopped: null, playerStopPromise: null, renewalTimer: null, renewalGeneration: 0, renewalAck: null, leaseDurationMs: 0, startedAt: 0, timer: null, runtimeTimer: null, muted: false };
    clients.push(state);
    sub.addEventListener('change', () => { save(); loadAssignments(state); });
    camera.addEventListener('change', () => chooseCamera(state));
    play.addEventListener('click', () => start(state));
    stop.addEventListener('click', () => stopPlayer(state, 'Playback stopped for this viewer.'));
    reconnect.addEventListener('click', async () => { const selection = state.camera.value; await stopPlayer(state, 'Reconnecting this viewer…'); state.camera.value = selection; await start(state); });
    mute.addEventListener('click', () => toggleMute(state));
    authButton.addEventListener('click', () => authSession?.subject === state.sub.value.trim() ? signOut(state) : beginSignIn(state));
    claimPanel.addEventListener('submit', event => { event.preventDefault(); claim(state); });
    return state;
  }
  letters.forEach((_, i) => makeClient(i));
  function api(path, options) {
    const headers = { 'Content-Type': 'application/json' };
    if (authSession?.csrf_token) headers['X-CSRF-Token'] = authSession.csrf_token;
    Object.assign(headers, options?.headers || {});
    return fetch(`${apiInput.value.replace(/\/$/, '')}${path}`, { ...options, credentials: 'include', headers }).then(async response => {
      const body = await response.json().catch(() => ({}));
      if (!response.ok) {
        const error = new Error(body.error?.message || body.message || `Camera API returned HTTP ${response.status}`);
        error.status = response.status; error.code = body.error?.code || (typeof body.error === 'string' ? body.error : '') || body.code || '';
        if (response.status === 401) await invalidateLocalAuth();
        throw error;
      }
      return body;
    });
  }

  async function invalidateLocalAuth() {
    if (authExpiryHandling) return authExpiryHandling;
    authSession = null;
    authExpiryHandling = (async () => {
      await Promise.all(clients.map(c => stopPlayer(c, 'Sign-in expired; camera viewer closed.', false)));
      clients.forEach(c => {
        setAuthenticatedView(c, false);
        c.authStatus.textContent = 'Signed out';
        c.authButton.textContent = 'Sign in with Authentik'; c.authButton.disabled = false; c.authLink.hidden = true;
        c.assignments = []; c.caps.replaceChildren();
        c.camera.replaceChildren(new Option('Sign in to load assignments', '')); c.camera.disabled = true; c.play.disabled = true;
        c.name.textContent = `Sign in with Authentik as ${c.sub.value.trim()} to load this camera assignment.`;
        setState(c, 'SIGNED OUT', `Sign in with Authentik as ${c.sub.value.trim()} before using this camera.`);
      });
    })().finally(() => { authExpiryHandling = null; });
    return authExpiryHandling;
  }
  function persistClients() { localStorage.setItem('sim01.clients', JSON.stringify(clients.map(c => ({ subscriberId: c.sub.value })))); }
  function save() { localStorage.setItem('sim01.apiBase', apiInput.value); persistClients(); }
  function updateSummary() {
    const configured = clients.filter(c => c.sub.value.trim() && c.camera.value).length;
    const active = clients.filter(c => c.session).length;
    const failed = clients.filter(c => c.badge.textContent === 'ERROR').length;
    document.getElementById('configuredCount').textContent = configured;
    document.getElementById('activeCount').textContent = active;
    // Cross-origin MediaMTX iframes prevent the dashboard from proving frame decode.
    document.getElementById('playingCount').textContent = 'test only';
    document.getElementById('failedCount').textContent = failed;
  }
  function setState(c, value, text, error = false) {
    c.badge.textContent = value; c.badge.className = `pill${value === 'PLAYING' ? ' ready' : error ? ' error' : ''}`;
    c.status.textContent = text; c.status.classList.toggle('error', error);
    c.card.querySelector('[data-player-state]').textContent = value.toLowerCase(); updateSummary();
  }
  function playerMessage(c, event) {
    if (!c.playerFrame || event.origin !== location.origin || event.source !== c.playerFrame.contentWindow) return;
    if (event.data?.type === 'READY') {
      c.playerReady?.(); c.playerReady = null;
    } else if (event.data?.type === 'STOPPED') {
      c.playerStopped?.(); c.playerStopped = null;
    } else if (event.data?.type === 'RENEWED') {
      c.renewalAck?.(event.data.generation);
      c.renewalAck = null;
    } else if (event.data?.type === 'PLAYER_ERROR') {
      setState(c, 'ERROR', 'The authorized WebRTC player could not start. Reconnect this viewer and try again.', true);
    } else if (event.data?.type === 'PLAYING') {
      setState(c, 'PLAYING', 'Authorized WebRTC playback is active.');
    }
  }
  window.addEventListener('message', event => clients.forEach(c => playerMessage(c, event)));
  function sendPlayerMessage(c, message) {
    if (!c.playerFrame?.contentWindow) return false;
    c.playerFrame.contentWindow.postMessage(message, location.origin);
    return true;
  }
  async function stopEmbeddedPlayer(c) {
    if (c.playerStopPromise) return c.playerStopPromise;
    const frame = c.playerFrame;
    if (!frame) return;
    if (!c.playerLoaded) {
      frame.src = 'about:blank'; frame.remove(); c.playerFrame = null; return;
    }
    c.playerStopPromise = (async () => {
      await new Promise(resolve => {
        let done = false;
        const finish = () => { if (done) return; done = true; clearTimeout(timeout); c.playerStopped = null; resolve(); };
        const timeout = setTimeout(finish, 5000);
        c.playerStopped = finish;
        if (!sendPlayerMessage(c, { type: 'STOP' })) finish();
      });
      frame.src = 'about:blank'; frame.remove(); c.playerFrame = null; c.playerLoaded = false;
    })();
    try { await c.playerStopPromise; } finally { c.playerStopPromise = null; }
  }
  function setAuthenticatedView(c, visible) {
    for (const node of [c.cameraLabel, c.claimPanel, c.name, c.video, c.controls, c.status, c.metrics, c.caps]) node.hidden = !visible;
    if (!visible) c.claimProof.value = '';
  }
  async function claim(c) {
    const cameraId = c.claimCamera.value.trim();
    const proof = c.claimProof.value;
    if (!authSession || authSession.subject !== c.sub.value.trim()) {
      c.claimStatus.textContent = 'Sign in as the subscriber who will own this camera.';
      return;
    }
    if (!/^TM-CAM-[0-9]{4}$/.test(cameraId) || !proof) {
      c.claimStatus.textContent = 'Enter a valid synthetic camera ID and its one-time claim proof.';
      return;
    }
    c.claimButton.disabled = true;
    c.claimStatus.textContent = 'Submitting claim to the authenticated camera service…';
    try {
      await api(`/api/v1/cameras/${encodeURIComponent(cameraId)}/claim`, {
        method: 'POST', body: JSON.stringify({ claim_secret: proof }),
      });
      c.claimProof.value = '';
      c.claimStatus.textContent = 'Camera claimed. Refreshing this subscriber’s authorized camera list.';
      await loadAssignments(c);
    } catch (error) {
      c.claimProof.value = '';
      c.claimStatus.textContent = error.status === 401 || error.status === 403
        ? 'Claim was denied for this signed-in subscriber.'
        : 'Claim could not be completed. Check the camera ID and one-time proof.';
    } finally {
      c.claimButton.disabled = false;
    }
  }
  async function refreshAuth() {
    try {
      authSession = await api('/api/v1/auth/session');
      clients.forEach(c => {
        const ownsSession = authSession.subject === c.sub.value.trim();
        setAuthenticatedView(c, ownsSession);
        c.authStatus.textContent = ownsSession
          ? `Signed in as ${authSession.subject}`
          : `Browser signed in as ${authSession.subject}; selector does not switch identity. Sign in as ${c.sub.value.trim()} to start OIDC.`;
        c.authButton.textContent = ownsSession ? 'Sign out' : `Sign in as ${c.sub.value.trim()}`;
        c.authButton.disabled = false;
        if (ownsSession) c.authLink.hidden = true;
      if (!ownsSession) {
          if (c.session) stopPlayer(c, 'Signed out; camera viewer closed.', false);
          c.assignments = [];
          c.camera.replaceChildren(new Option(`Sign in as ${c.sub.value.trim()}`, ''));
          c.camera.disabled = true; c.play.disabled = true;
          c.caps.replaceChildren();
          c.name.textContent = `Sign in as ${c.sub.value.trim()} to load this camera assignment.`;
          setState(c, 'SIGNED OUT', `Sign in with Authentik as ${c.sub.value.trim()} before using this camera.`);
        }
      });
      clients.filter(c => authSession.subject === c.sub.value.trim()).forEach(loadAssignments);
    } catch (error) {
      if (error.status === 401) return; // api() already invalidated state and stopped players.
      clients.forEach(c => {
        c.authStatus.textContent = 'Sign-in status temporarily unavailable';
        setState(c, c.session ? 'PLAYER OPEN' : 'AUTH CHECK UNAVAILABLE', `Could not check sign-in status: ${error.message}`, true);
      });
    }
  }
  async function beginSignIn(c) {
    c.authStatus.textContent = `Connecting to Authentik as ${c.sub.value.trim()}…`;
    c.authButton.disabled = true;
    try {
      const flow = await api('/api/v1/auth/sessions', {
        method: 'POST',
        body: JSON.stringify({ return_uri: `${location.origin}${location.pathname}` }),
      });
      if (!flow.authorization_url) throw new Error('The identity service did not return an Authentik authorization URL.');
      c.authLink.href = flow.authorization_url;
      c.authLink.hidden = false;
      c.authStatus.textContent = 'Redirecting to Authentik…';
      window.location.assign(flow.authorization_url);
    } catch (error) {
      c.authStatus.textContent = `Sign-in unavailable: ${error.message}`;
      c.authButton.disabled = false;
    }
  }
  async function signOut(c) {
    c.authButton.disabled = true;
    try {
      await api('/api/v1/auth/logout', { method: 'POST', headers: { 'X-CSRF-Token': authSession?.csrf_token || '' }, body: '{}' });
      await Promise.all(clients.map(client => stopPlayer(client, 'Signed out; camera viewer closed.', false)));
      authSession = null;
      clients.forEach(client => {
        setAuthenticatedView(client, false);
        client.assignments = []; client.camera.replaceChildren(new Option('Sign in to load assignments', '')); client.camera.disabled = true;
        client.caps.replaceChildren();
        client.authStatus.textContent = 'Signed out';
        client.authButton.textContent = 'Sign in with Authentik'; client.authButton.disabled = false; client.authLink.hidden = true;
      });
    } catch (error) {
      if (error.code === 'MEDIA_TERMINATION_PENDING') {
        // The BFF has invalidated the session, but active server-side reader
        // termination has not completed. Reflect the invalid session while
        // making the media cleanup state explicit.
        await Promise.all(clients.map(client => stopPlayer(client, 'Signed out; media termination is pending.', false)));
        authSession = null;
        clients.forEach(client => {
          setAuthenticatedView(client, false);
          client.assignments = []; client.camera.replaceChildren(new Option('Sign in to load assignments', ''));
          client.camera.disabled = true; client.play.disabled = true; client.caps.replaceChildren();
          client.authStatus.textContent = 'Signed out; media termination is pending.';
          client.authButton.textContent = 'Sign in with Authentik'; client.authButton.disabled = false; client.authLink.hidden = true;
        });
      } else if (error.status === 401) {
        // The centralized 401 handler already cleared auth state and playback.
      } else {
        await Promise.all(clients.map(client => stopPlayer(client, 'Playback stopped locally; sign-out result is unknown.', false)));
        c.authStatus.textContent = `Could not confirm sign-out: ${error.message}`;
        c.authButton.disabled = false;
      }
    }
  }
  function loadAssignments(c) {
    if (!authSession || authSession.subject !== c.sub.value.trim()) {
      if (c.session) stopPlayer(c, 'Subscriber identity changed; camera viewer closed.');
      setAuthenticatedView(c, false);
      c.assignments = [];
      c.caps.replaceChildren();
      c.camera.replaceChildren(new Option(`Sign in as ${c.sub.value.trim()}`, ''));
      c.camera.disabled = true; c.play.disabled = true;
      c.authStatus.textContent = authSession
        ? `Browser signed in as ${authSession.subject}; selector does not switch identity. Sign in as ${c.sub.value.trim()} to start OIDC.`
        : 'Signed out';
      c.authButton.textContent = `Sign in as ${c.sub.value.trim()}`; c.authButton.disabled = false;
      setAuthenticatedView(c, false);
      c.name.textContent = `Sign in as ${c.sub.value.trim()} to load this camera assignment.`;
      setState(c, 'SIGNED OUT', `Sign in with Authentik as ${c.sub.value.trim()} before using this camera.`);
      return;
    }
    c.assignments = []; c.camera.replaceChildren(); c.camera.append(new Option('Loading assignments…', '')); c.camera.disabled = true; c.play.disabled = true;
    c.name.textContent = 'Loading assigned cameras…';
    const subscriber = c.sub.value.trim();
    if (!subscriber) { c.camera.replaceChildren(new Option('Enter demo subscriber ID', '')); c.name.textContent = 'Camera details unavailable'; setState(c, 'NOT CONFIGURED', 'Enter a demo subscriber identifier.'); updateSummary(); return; }
    api(`/api/v1/demo-subscribers/${encodeURIComponent(subscriber)}/cameras`).then(body => {
      c.assignments = body.items || [];
      c.camera.replaceChildren(new Option(c.assignments.length ? 'Choose assigned camera' : 'No assigned cameras', ''));
      for (const item of c.assignments) {
        const camera = item.camera || {};
        const option = new Option(`${camera.display_name || camera.camera_id} (${camera.camera_id})`, camera.camera_id);
        option.dataset.item = JSON.stringify(item); c.camera.append(option);
      }
      c.camera.disabled = !c.assignments.length;
      if (c.assignments.length === 1) c.camera.value = c.assignments[0].camera.camera_id;
      chooseCamera(c);
      const notice = document.getElementById('notice');
      if (!c.assignments.length) notice.textContent = `No configured demo assignment for ${subscriber}. The API did not authorize or return a camera.`;
      updateSummary(); save();
    }).catch(error => { c.camera.replaceChildren(new Option('Assignment request failed', '')); c.name.textContent = 'Camera details unavailable'; setState(c, 'ERROR', error.message, true); c.camera.disabled = true; updateSummary(); });
  }
  function chooseCamera(c) {
    const item = c.assignments.find(entry => entry.camera?.camera_id === c.camera.value);
    if (c.session && c.sessionCameraId !== c.camera.value) stopPlayer(c, 'Camera selection changed; previous viewer closed.');
    c.play.disabled = !item || Boolean(c.session);
    if (!item) c.caps.replaceChildren();
    c.name.textContent = item ? `${item.camera.display_name || item.camera.model || 'Camera'} · ${item.camera.status || 'status reported by API'}` : 'Camera details unavailable';
    if (item) {
      const cameraId = item.camera.camera_id, subscriber = c.sub.value.trim();
      loadCapabilities(c, cameraId);
      api(`/api/v1/demo-subscribers/${encodeURIComponent(subscriber)}/cameras/${encodeURIComponent(cameraId)}/runtime`).then(runtime => {
        if (c.camera.value !== cameraId) return;
        const state = String(runtime.state || 'unknown').toUpperCase();
        c.name.textContent = `${item.camera.display_name || item.camera.model || 'Camera'} · ${state}${runtime.stream_state ? ` / ${runtime.stream_state}` : ''}`;
      }).catch(() => {});
    }
    if (item && !c.session) setState(c, 'READY', 'Assigned demo camera; playback is stopped.');
    updateSummary(); save();
  }
  function loadCapabilities(c, cameraId) {
    c.caps.replaceChildren(element('span', 'capability-state', 'Loading camera capabilities…'));
    api(`/api/v1/cameras/${encodeURIComponent(cameraId)}/capabilities`).then(body => {
      if (c.camera.value !== cameraId || !authSession || authSession.subject !== c.sub.value.trim()) return;
      const labels = { DEVICE_MANAGEMENT: 'Device status', MEDIA: 'Live video', PTZ: 'PTZ', EVENTS: 'Events', IMAGING: 'Imaging' };
      c.caps.replaceChildren();
      for (const item of body.items || []) {
        const state = item.device_support || 'UNKNOWN';
        const chip = element('span', `capability-state ${state.toLowerCase()}`, `${labels[item.feature] || item.feature} · ${state.toLowerCase().replaceAll('_', ' ')}`);
        if (item.limitations?.length) chip.title = item.limitations.join('; ');
        c.caps.append(chip);
      }
      const talkback = element('button', 'capability-talkback', 'Push to talk · unavailable');
      talkback.type = 'button'; talkback.disabled = true;
      talkback.title = 'Push to talk is not available in SIM-01: no middleware-authorized talkback grant is configured.';
      c.caps.append(talkback);
    }).catch(error => {
      if (c.camera.value === cameraId) c.caps.replaceChildren(element('span', 'capability-state unavailable', `Capabilities unavailable: ${error.message}`));
    });
  }
  async function start(c) {
    if (!authSession || authSession.subject !== c.sub.value.trim()) { setState(c, 'SIGNED OUT', `Sign in with Authentik as ${c.sub.value.trim()} before opening this camera.`); return; }
    const item = c.assignments.find(entry => entry.camera?.camera_id === c.camera.value);
    if (!item || c.session) return;
    const subscriber = c.sub.value.trim(), cameraId = c.camera.value;
    c.play.disabled = true; c.reconnect.disabled = true; setState(c, 'STARTING', 'Requesting a browser playback session…');
    try {
      // Starting the publisher is camera-wide, so only start it here. Viewer
      // teardown below never sends stop_stream and cannot interrupt peers.
      const runtimePath = `/api/v1/demo-subscribers/${encodeURIComponent(subscriber)}/cameras/${encodeURIComponent(cameraId)}/runtime`;
      try {
        const startResult = await api(`/api/v1/demo-subscribers/${encodeURIComponent(subscriber)}/cameras/${encodeURIComponent(cameraId)}/commands`, { method: 'POST', body: JSON.stringify({ command: 'start_stream' }) });
        if (startResult.success === false) throw new Error(startResult.error?.message || 'Camera publisher could not be started.');
      } catch (startError) {
        // The existing lab can report a command timeout after the publisher
        // has already reached STREAMING. Trust the existing runtime contract
        // only when it confirms an active stream; otherwise surface the error.
        if (startError.status && startError.status < 500) throw startError;
        const recoveryDeadline = Date.now() + 20000;
        let runtimeAfterError, confirmedStreaming = false;
        while (Date.now() < recoveryDeadline) {
          try {
            runtimeAfterError = await api(runtimePath);
            if (String(runtimeAfterError.stream_state || '').toUpperCase() === 'STREAMING') { confirmedStreaming = true; break; }
          } catch (_) { /* Retry the read-only runtime query until the bounded deadline. */ }
          await new Promise(resolve => setTimeout(resolve, 250));
        }
        if (!confirmedStreaming) throw startError;
      }
      // The lab command can return while its RTSP publisher is still starting.
      // Create the WHEP grant only after the existing runtime API reports ready.
      const readyDeadline = Date.now() + 20000;
      let runtime;
      do {
        runtime = await api(runtimePath);
        if (String(runtime.stream_state || '').toUpperCase() === 'STREAMING') break;
        if (String(runtime.stream_state || '').toUpperCase() === 'FAILED') throw new Error(runtime.stream_error || 'Camera publisher failed to start.');
        await new Promise(resolve => setTimeout(resolve, 250));
      } while (Date.now() < readyDeadline);
      if (String(runtime?.stream_state || '').toUpperCase() !== 'STREAMING') throw new Error('Camera publisher did not become ready within 20 seconds.');
      const profiles = await api(`/api/v1/cameras/${encodeURIComponent(cameraId)}/profiles`);
      const profile = profiles.items?.[0];
      if (!profile) throw new Error('No media profile is available for this camera.');
      const session = await api(`/api/v1/cameras/${encodeURIComponent(cameraId)}/media-sessions`, { method: 'POST', body: JSON.stringify({ demo_subscriber_id: subscriber, profile_id: profile.camera_profile_id, preferred_protocol: 'WEBRTC' }) });
      if (!session.media_credential || !session.playback_url) throw new Error('The media session did not include its protected playback credentials.');
      c.session = session; c.startedAt = Date.now();
      c.leaseDurationMs = Math.max(1, Date.parse(session.expires_at) - Date.parse(session.created_at));
      c.sessionCameraId = cameraId;
      const frame = document.createElement('iframe'); frame.dataset.player = ''; frame.title = `Subscriber ${letters[c.index]} camera playback`;
      frame.allow = 'autoplay; fullscreen; picture-in-picture'; frame.allowFullscreen = true; frame.referrerPolicy = 'no-referrer';
      c.playerFrame = frame;
      await new Promise((resolve, reject) => {
        let settled = false;
        const finish = () => { if (settled) return; settled = true; clearTimeout(timeout); c.playerReady = null; resolve(); };
        const timeout = setTimeout(() => { if (settled) return; settled = true; c.playerReady = null; reject(new Error('The protected WebRTC player did not load.')); }, 5000);
        c.playerReady = finish;
        frame.addEventListener('load', () => {
          c.playerLoaded = true;
          sendPlayerMessage(c, { type: 'START', playbackUrl: session.playback_url, credential: session.media_credential, muted: c.muted });
        }, { once: true });
        frame.src = new URL('whep-player.html', location.href).toString();
        c.video.replaceChildren(frame);
      });
      c.stop.disabled = false; c.reconnect.disabled = false; c.mute.disabled = false;
      c.card.querySelector('[data-audio]').textContent = 'track details unavailable to dashboard';
      setState(c, 'STARTING', 'Opening an authorized WebRTC session…');
      c.timer = setInterval(() => { c.card.querySelector('[data-duration]').textContent = `${Math.floor((Date.now() - c.startedAt) / 1000)}s`; }, 1000);
      c.runtimeTimer = setInterval(() => monitorRuntime(c), 2000);
      schedulePlaybackRenewal(c);
    } catch (error) {
      await stopPlayer(c, 'Playback setup failed; its media grant was released.', true);
      c.play.disabled = false; setState(c, 'ERROR', error.message, true);
    } finally { updateSummary(); }
  }
  async function stopPlayer(c, message = 'Playback stopped for this viewer.', revokeGrant = true) {
    const authAtStop = authSession;
    if (c.timer) clearInterval(c.timer); c.timer = null;
    if (c.runtimeTimer) clearInterval(c.runtimeTimer); c.runtimeTimer = null;
    if (c.renewalTimer) clearTimeout(c.renewalTimer); c.renewalTimer = null;
    c.renewalAck = null;
    const issuedSession = c.session;
    await stopEmbeddedPlayer(c);
    c.video.replaceChildren(element('span', 'video-placeholder', 'Select an assigned camera and start playback'));
    // Deliberately do not send stop_stream: the existing operation stops the shared camera publisher.
    // The isolated player deletes its own WHEP resource using its media credential.
    c.session = null; c.sessionCameraId = ''; c.leaseDurationMs = 0; c.startedAt = 0; c.card.querySelector('[data-duration]').textContent = '—';
    if (revokeGrant && issuedSession && authSession) {
      try { await api(`/api/v1/media-sessions/${encodeURIComponent(issuedSession.session_id)}`, { method: 'DELETE' }); }
      catch (error) {
        if (error.status === 401 && authAtStop) return; // Central handler has already cleared the signed-out view.
        if (error.status !== 401) message += ' Server-side media cleanup may complete at grant expiry.';
      }
    }
    c.card.querySelector('[data-audio]').textContent = 'unknown'; c.stop.disabled = true; c.reconnect.disabled = true; c.mute.disabled = true;
    c.play.disabled = !c.camera.value; c.muted = false; c.mute.textContent = 'Mute'; c.mute.setAttribute('aria-pressed', 'false');
    setState(c, c.camera.value ? 'READY' : 'NOT CONFIGURED', message); updateSummary();
  }
  function schedulePlaybackRenewal(c, retryDelay) {
    if (c.renewalTimer) clearTimeout(c.renewalTimer);
    c.renewalTimer = null;
    if (!c.session) return;
    const expiresAt = Date.parse(c.session.expires_at);
    if (!Number.isFinite(expiresAt)) return;
    const ttl = Number.isFinite(c.leaseDurationMs) && c.leaseDurationMs > 0 ? c.leaseDurationMs : 15 * 60 * 1000;
    const margin = Math.max(150, Math.min(60 * 1000, ttl * 0.2));
    const delay = retryDelay === undefined ? Math.max(50, expiresAt - Date.now() - margin) : Math.max(50, retryDelay);
    c.renewalTimer = setTimeout(() => { c.renewalTimer = null; void renewPlayback(c); }, delay);
  }
  async function renewPlayback(c) {
    const activeSession = c.session;
    if (!activeSession) return;
    const sessionID = activeSession.session_id;
    try {
      const renewed = await api(`/api/v1/media-sessions/${encodeURIComponent(sessionID)}/renew`, { method: 'POST', body: '{}' });
      if (!c.session || c.session.session_id !== sessionID) return;
      const generation = ++c.renewalGeneration;
      const acknowledged = await new Promise(resolve => {
        let done = false;
        const finish = value => { if (done) return; done = true; clearTimeout(timeout); c.renewalAck = null; resolve(value); };
        const timeout = setTimeout(() => finish(false), 1500);
        c.renewalAck = received => { if (received === generation) finish(true); };
        if (!sendPlayerMessage(c, { type: 'RENEW', credential: renewed.media_credential, generation })) finish(false);
      });
      if (!acknowledged) {
        try { await api(`/api/v1/media-sessions/${encodeURIComponent(sessionID)}`, { method: 'DELETE' }); } catch (_) { /* The server expiry remains the final bound. */ }
        await stopPlayer(c, 'Playback renewal could not reach its player; the viewer was closed.', false);
        return;
      }
      if (!c.session || c.session.session_id !== sessionID) return;
      c.session.media_credential = renewed.media_credential;
      c.session.expires_at = renewed.expires_at;
      c.leaseDurationMs = Math.max(1, Date.parse(renewed.expires_at) - Date.now());
      schedulePlaybackRenewal(c);
    } catch (error) {
      if (!c.session || c.session.session_id !== sessionID || error.status === 401) return;
      if (error.status === 403 || error.status === 404) {
        await stopPlayer(c, 'Playback authorization was denied; the viewer was closed.', false);
        return;
      }
      const remaining = Date.parse(activeSession.expires_at) - Date.now();
      if (remaining <= 300) {
        await stopPlayer(c, 'Playback authorization could not be renewed before expiry; the viewer was closed.', false);
        return;
      }
      setState(c, 'RENEWING', 'Playback renewal is temporarily unavailable; retrying before this grant expires.', true);
      schedulePlaybackRenewal(c, Math.min(2000, remaining - 250));
    }
  }
  async function monitorRuntime(c) {
    if (!c.session) return;
    try {
      const runtime = await api(`/api/v1/demo-subscribers/${encodeURIComponent(c.sub.value.trim())}/cameras/${encodeURIComponent(c.camera.value)}/runtime`);
      const state = String(runtime.state || '').toLowerCase(), stream = String(runtime.stream_state || '').toUpperCase();
      if (state === 'offline' || stream === 'FAILED') setState(c, 'ERROR', `Camera feed unavailable${runtime.stream_error ? `: ${runtime.stream_error}` : ''}`, true);
      else if (c.badge.textContent === 'ERROR') setState(c, 'PLAYER OPEN', 'Camera feed is available again; reconnect this viewer to resume playback.');
    } catch (error) {
      if (!c.session) return;
      if (error.status === 401) return; // The shared API handler already stopped playback.
      if (error.status === 403 || error.status === 404) {
        await stopPlayer(c, 'Camera access was revoked; playback stopped.', false);
        return;
      }
      setState(c, 'ERROR', `Camera status temporarily unavailable: ${error.message}`, true);
    }
  }
  async function toggleMute(c) {
    if (!c.session) return;
    c.muted = !c.muted;
    sendPlayerMessage(c, { type: 'MUTE', muted: c.muted });
    c.mute.textContent = c.muted ? 'Unmute' : 'Mute'; c.mute.setAttribute('aria-pressed', String(c.muted));
    setState(c, 'PLAYER OPEN', c.muted ? 'This client’s player is muted.' : 'Unmuted; browser autoplay policy may require a user gesture.');
  }
  document.getElementById('loadAssignments').addEventListener('click', () => { save(); clients.forEach(loadAssignments); });
  apiInput.addEventListener('change', save);
  document.getElementById('scenario').addEventListener('change', event => {
    const notice = document.getElementById('notice');
    if (event.target.value === 'shared') {
      const cameraIds = clients.filter(c => c.assignments.length).map(c => new Set(c.assignments.map(item => item.camera.camera_id)));
      if (cameraIds.length === 4) {
        const shared = [...cameraIds[0]].find(id => cameraIds.every(set => set.has(id)));
        if (shared) { for (const c of clients) { c.camera.value = shared; chooseCamera(c); } notice.textContent = `Shared camera selected only because all four demo assignments include ${shared}.`;
        } else notice.textContent = 'BLOCKED: no camera is present in all four demo assignment lists. No assignment was changed.';
      } else notice.textContent = 'Load four demo assignments first. Shared playback is available only when every identity is assigned the same camera.';
    } else {
      const used = new Set(); let complete = true;
      for (const c of clients) {
        const distinct = c.assignments.find(entry => !used.has(entry.camera.camera_id));
        if (!distinct) { complete = false; continue; }
        used.add(distinct.camera.camera_id); c.camera.value = distinct.camera.camera_id; chooseCamera(c);
      }
      notice.textContent = complete ? `Four distinct assigned cameras selected: ${[...used].join(', ')}.` : 'BLOCKED: four distinct camera assignments are not available across the configured demo identities.';
    }
  });
  window.addEventListener('focus', () => { if (!document.hidden) refreshAuth(); });
  window.addEventListener('beforeunload', () => clients.forEach(c => { if (c.timer) clearInterval(c.timer); if (c.runtimeTimer) clearInterval(c.runtimeTimer); sendPlayerMessage(c, { type: 'STOP' }); }));
  clients.forEach(c => { c.camera.replaceChildren(new Option('Sign in to load assignments', '')); c.camera.disabled = true; c.play.disabled = true; setAuthenticatedView(c, false); });
  refreshAuth();
  updateSummary();
})();
