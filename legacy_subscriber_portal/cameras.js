/* Camera metadata and playback authorization come from middleware in the
 * subscriber portal. Video itself is loaded directly from MediaMTX. */
window.TechMindCameras = (() => {
  let contextId = null, subscriberMode = false, generation = 0, activeCamera = null, timer = null, enabled = true;
  const activeStreams = new Map();
  const $ = id => document.getElementById(id);
  const legacyAPI = '/api';
  const middleware = window.TechMindMiddlewareAPI;

  function close() {
    const closingCamera = activeCamera;
    if (closingCamera && subscriberMode && contextId && middleware?.sendCameraCommand) middleware.sendCameraCommand(contextId,closingCamera,'stop_stream').catch(()=>{});
    const dialog = $('cameraDialog');
    if (dialog?.open) dialog.close();
    $('cameraPlayer')?.replaceChildren(); // Releases the WebRTC peer connection.
    $('cameraProfileControls')?.replaceChildren();
    activeCamera = null;
  }

  function canonicalDetails(camera) {
    const fields = [camera.manufacturer, camera.model, camera.serial_number && `Serial ${camera.serial_number}`, camera.firmware_version && `Firmware ${camera.firmware_version}`, `Management ${camera.management_state || 'UNKNOWN'}`, camera.last_observed_at && `Observed ${new Date(camera.last_observed_at).toLocaleString()}`];
    return fields.filter(Boolean).join(' · ');
  }

  function legacyDetails(camera) {
    const fields = [camera.status.toUpperCase(), camera.connectionType];
    if (camera.ip) fields.push(`IP ${camera.ip}`);
    if (camera.rssi != null) fields.push(`Wi-Fi ${camera.rssi} dBm`);
    if (camera.band) fields.push(camera.band);
    if (camera.channel != null) fields.push(`Channel ${camera.channel}`);
    if (camera.snr != null) fields.push(`SNR ${camera.snr} dB`);
    return fields.filter(Boolean).join(' · ');
  }

  function player(url, title) {
    const frame = document.createElement('iframe');
    frame.src = url;
    frame.title = title;
    frame.allow = 'autoplay; fullscreen; picture-in-picture';
    frame.allowFullscreen = true;
    frame.referrerPolicy = 'no-referrer';
    frame.style.cssText = 'width:100%;aspect-ratio:16/9;border:0;background:#000';
    return frame;
  }

  function stopActiveStream(cameraId, state) {
    const key = state.key || cameraId;
    if (activeStreams.get(key) === state) activeStreams.delete(key);
    state.cancelled = true;
    state.playerBox?.replaceChildren();
    if (state.stopButton) state.stopButton.disabled = true;
    if (state.startButton) state.startButton.disabled = false;
    return state.started && state.subscriberId && middleware?.sendCameraCommand
      ? middleware.sendCameraCommand(state.subscriberId, cameraId, 'stop_stream')
      : Promise.resolve();
  }

  function stopAllStreams() {
    for (const [cameraId, state] of activeStreams) stopActiveStream(cameraId, state).catch(() => {});
  }

  async function viewCanonical(camera, row) {
    const token = generation, cameraId = camera.camera_id;
    const subscriberId = camera.demoSubscriberId || contextId;
    const key = `${subscriberId}:${cameraId}`;
    const details = row.querySelector('[data-camera-details]');
    const status = row.querySelector('[data-camera-status]');
    const playerBox = row.querySelector('[data-camera-player]');
    const controls = row.querySelector('[data-camera-controls]');
    const message = row.querySelector('[data-camera-message]');
    playerBox.textContent = 'Loading camera profile…';
    try {
      const [detail, profiles] = await Promise.all([
        middleware.getCamera(cameraId),
        middleware.listCameraProfiles(cameraId)
      ]);
      if (token !== generation || !row.isConnected) return;
      details.textContent = `${canonicalDetails(detail)} · ${camera.assignment_type || 'DEMO CONFIGURED'}`;
      let runtime = null;
      try { runtime = await middleware.getCameraRuntime(subscriberId, cameraId); } catch (_) {}
      if (token !== generation || !row.isConnected) return;
      status.textContent = runtime ? `Camera ${String(runtime.state || 'unknown').toUpperCase()}${runtime.streaming ? ' · STREAMING' : ''}` : 'Status unavailable';
      if (!profiles.length) throw new Error('No media profile is available for this camera.');
      controls.replaceChildren();
      const label = document.createElement('label'); label.textContent = 'Video profile ';
      const select = document.createElement('select');
      select.setAttribute('aria-label', `Video profile for ${detail.display_name || cameraId}`);
      profiles.forEach(profile => {
        const option = document.createElement('option'); option.value = profile.camera_profile_id;
        const size = profile.resolution ? `${profile.resolution.width}×${profile.resolution.height}` : 'resolution unavailable';
        option.textContent = [profile.name || 'Profile', profile.video_encoding, size].filter(Boolean).join(' · ');
        select.append(option);
      });
      label.append(select);
      const button = document.createElement('button'); button.type = 'button'; button.textContent = 'Start live video';
      button.dataset.cameraStart='';
      const stopButton = document.createElement('button'); stopButton.type='button'; stopButton.textContent='Stop live video'; stopButton.disabled=true;
      stopButton.dataset.cameraStop='';
      const statusButton = document.createElement('button'); statusButton.type = 'button'; statusButton.textContent = 'Request status';
      statusButton.addEventListener('click', async () => {
        statusButton.disabled = true;
        try { const result = await middleware.sendCameraCommand(subscriberId,cameraId,'get_status'); const value=result.payload || {}; status.textContent=`Camera ${String(value.state || 'unknown').toUpperCase()}${value.streaming ? ' · STREAMING' : ' · NOT STREAMING'}`; }
        catch(error) { status.textContent=`Status unavailable: ${error.message}`; }
        finally { statusButton.disabled=false; }
      });
      stopButton.addEventListener('click', async () => {
        const state=activeStreams.get(key);
        if (!state) return;
        try { await stopActiveStream(cameraId,state); message.textContent='Camera stream stopped.'; message.classList.remove('error'); }
        catch(error) { message.textContent=`Unable to stop stream: ${error.message}`; message.classList.add('error'); }
      });
      button.addEventListener('click', async () => {
        if (activeStreams.size >= 4) { message.textContent='Stop another camera view before starting a fifth stream.'; return; }
        button.disabled = true; stopButton.disabled = false; playerBox.textContent = 'Starting camera stream…'; message.textContent='';
        const state={key,cameraId,started:false,cancelled:false,subscriberId,startButton:button,stopButton,playerBox};
        activeStreams.set(key,state);
        try {
          await middleware.sendCameraCommand(subscriberId,cameraId,'start_stream');
          state.started=true;
          if(state.cancelled||activeStreams.get(key)!==state){await middleware.sendCameraCommand(subscriberId,cameraId,'stop_stream').catch(()=>{});return;}
          const session = await middleware.createCameraMediaSession(cameraId, { subscriberId, profileId: select.value, protocol: 'WEBRTC' });
          if (token !== generation || state.cancelled || activeStreams.get(key)!==state) { await middleware.sendCameraCommand(subscriberId,cameraId,'stop_stream').catch(()=>{}); return; }
          playerBox.replaceChildren(player(session.playback_url, `${detail.display_name || 'Camera'} live video`));
          const sourceLabel = session.media_source_label ? ` · ${session.media_source_label}` : '';
          message.textContent = `Live · ${session.expires_at ? `Session expires ${new Date(session.expires_at).toLocaleTimeString()}` : 'Playback active'}${sourceLabel}`;
          message.classList.remove('error');
        } catch (error) {
          if(state.started) middleware.sendCameraCommand(subscriberId,cameraId,'stop_stream').catch(()=>{});
          if (token === generation && row.isConnected) playerBox.textContent = `Playback unavailable: ${error.message}`;
          if(activeStreams.get(key)===state) activeStreams.delete(key);
          button.disabled=false;stopButton.disabled=true;
        }
      });
      controls.append(label, select, button, stopButton, statusButton);
      playerBox.textContent = 'Choose a profile and start live video.';
    } catch (error) {
      if (token !== generation || !row.isConnected) return;
      playerBox.textContent = `Camera unavailable: ${error.message}`;
      details.textContent='';
    }
  }

  function viewLegacy(camera) {
    if (!enabled) return;
    close(); activeCamera = camera.cameraId;
    $('cameraTitle').textContent = camera.name;
    $('cameraDetails').textContent = legacyDetails(camera);
    $('cameraPlayer').replaceChildren(player(camera.playerUrl, camera.name + ' live WebRTC video'));
    $('cameraDialog').showModal();
  }

  function appendCameraCard(list, item, subscriberId) {
    const camera = item.camera;
    const row = document.createElement('article'); row.className = 'camera-card';
    const title = document.createElement('h3'); title.textContent = camera.display_name || camera.model || 'Camera';
    const status = document.createElement('span'); status.className='status'; status.dataset.cameraStatus=''; status.textContent='Checking status…';
    const summary = document.createElement('p'); summary.className='camera-meta'; summary.dataset.cameraDetails='';
    const controls = document.createElement('div'); controls.className='camera-actions'; controls.dataset.cameraControls='';
    const video = document.createElement('div'); video.className='camera-player'; video.dataset.cameraPlayer=''; video.textContent='Loading camera…';
    const message = document.createElement('p'); message.className='camera-message'; message.dataset.cameraMessage=''; message.setAttribute('role','status'); message.setAttribute('aria-live','polite');
    row.append(title,status,summary,controls,video,message); list.appendChild(row);
    viewCanonical({...camera,assignment_type:item.assignment_type,demoSubscriberId:subscriberId},row);
  }

  async function selectSubscribers(accounts) {
    generation++; contextId=null; subscriberMode=true; close(); stopAllStreams(); clearInterval(timer);
    const token=generation, section=$('cameraSection'), wall=$('cameraList');
    section.hidden=!enabled;
    wall.replaceChildren();
    if (!accounts.length) { $('accountStatus').textContent='No demo accounts are configured.'; return; }
    $('accountStatus').textContent='Loading each subscriber’s assigned cameras…';
    const results=await Promise.all(accounts.map(async account=>{
      try { return {account,assignments:await middleware.listDemoSubscriberCameras(account.subscriber_id)}; }
      catch(error) { return {account,error}; }
    }));
    if(token!==generation)return;
    let cameraCount=0;
    results.forEach(({account,assignments,error})=>{
      const group=document.createElement('section');group.className='subscriber-camera-group';
      const heading=document.createElement('h3');heading.textContent=account.name || account.subscriber_id;
      const groupControls=document.createElement('div');groupControls.className='subscriber-camera-controls';
      const startAll=document.createElement('button');startAll.type='button';startAll.textContent='Start all assigned cameras';
      startAll.setAttribute('aria-label',`Start all cameras assigned to ${account.name || account.subscriber_id}`);
      const stopAll=document.createElement('button');stopAll.type='button';stopAll.textContent='Stop all cameras';
      stopAll.setAttribute('aria-label',`Stop all cameras assigned to ${account.name || account.subscriber_id}`);
      groupControls.append(startAll,stopAll);
      const grid=document.createElement('div');grid.className='camera-grid';
      group.append(heading,groupControls,grid);wall.appendChild(group);
      startAll.addEventListener('click',()=>grid.querySelectorAll('[data-camera-start]').forEach(button=>button.click()));
      stopAll.addEventListener('click',()=>grid.querySelectorAll('[data-camera-stop]').forEach(button=>button.click()));
      if(error){grid.textContent=`Camera list unavailable: ${error.message}`;return;}
      if(assignments.partial){const warning=document.createElement('p');warning.className='notice';warning.textContent='Some configured camera sources are unavailable.';grid.appendChild(warning);}
      if(!assignments.length){grid.textContent='No cameras are assigned to this demo account.';return;}
      cameraCount+=assignments.length;
      assignments.forEach(item=>appendCameraCard(grid,item,account.subscriber_id));
    });
    const failed=results.filter(result=>result.error).length;
    const apiStatus=$('apiStatus');
    if(apiStatus){
      apiStatus.textContent=failed===results.length?'Camera middleware unavailable':failed?'Camera middleware partially available':'Camera middleware connected';
    }
    $('accountStatus').textContent=failed===results.length
      ? `Camera middleware unavailable: ${results[0]?.error?.message || 'No camera assignments could be loaded.'}`
      : `${cameraCount} assigned camera${cameraCount===1?'':'s'} across ${accounts.length} demo accounts · up to four live views`;
  }

  async function refreshSubscriber() {
    const token = generation, subscriberId = contextId;
    if (!subscriberId || !middleware) return;
    try {
      const assignments = await middleware.listDemoSubscriberCameras(subscriberId);
      if (token !== generation) return;
      const list = $('cameraList'); list.replaceChildren();
      $('accountStatus').textContent = `${assignments.length} assigned camera${assignments.length===1?'':'s'} · up to four live views`;
      if (!assignments.length) { list.textContent = 'No cameras are configured for this demo account.'; return; }
      if (assignments.partial) { const warning=document.createElement('p');warning.className='notice';warning.textContent='Some configured camera sources are unavailable; available assigned cameras are shown.';list.appendChild(warning); }
      assignments.forEach(item => appendCameraCard(list,item,subscriberId));
    } catch (error) {
      if (token === generation) {
        $('cameraList').textContent = `Camera information unavailable from middleware: ${error.message}`;
      }
    }
  }

  async function refreshOperations() {
    const token = generation, cpeId = contextId;
    if (!cpeId) return;
    try {
      // The operations camera-to-CPE association remains explicit legacy demo
      // data. It does not imply canonical subscriber or service correlation.
      const response = await fetch(legacyAPI + '/cpes/' + encodeURIComponent(cpeId) + '/cameras', {credentials:'same-origin'});
      if (!response.ok) throw new Error('Camera API unavailable');
      const cameras = await response.json();
      if (token !== generation) return;
      const list = $('cameraList'); list.replaceChildren();
      if (!cameras.length) list.textContent = 'No cameras associated with this demo CPE.';
      cameras.forEach(camera => {
        const row = document.createElement('div'); row.className = 'panel card';
        const title = document.createElement('h4'); title.textContent = camera.name;
        const summary = document.createElement('p'); summary.textContent = legacyDetails(camera);
        const note = document.createElement('p'); note.className = 'muted'; note.textContent = `${camera.cameraId} · SIMULATED DEMO CPE/CAMERA ASSOCIATION`;
        const button = document.createElement('button'); button.textContent = 'View Camera'; button.disabled = camera.status !== 'online'; button.addEventListener('click', () => viewLegacy(camera));
        row.append(title, summary, note, button); list.appendChild(row);
      });
    } catch (_) {
      if (token === generation) $('cameraList').textContent = 'Demo camera information unavailable.';
    }
  }

  function select(id) { selectContext(id, false); }
  function selectSubscriber(id) { selectContext(id, true); }
  function selectContext(id, isSubscriber) {
    if (contextId === id && subscriberMode === isSubscriber) return;
    generation++; contextId = id; subscriberMode = isSubscriber; close(); stopAllStreams(); clearInterval(timer);
    $('cameraSection').hidden = !enabled || !id;
    $('cameraList').textContent = id ? 'Loading cameras…' : '';
    if (id) {
      (subscriberMode ? refreshSubscriber : refreshOperations)();
      if (!subscriberMode) timer = setInterval(refreshOperations, 30000);
    }
  }

  function setEnabled(value) {
    enabled = Boolean(value);
    if (!enabled) { close(); stopAllStreams(); }
    $('cameraSection').hidden = !enabled || !contextId;
  }

  document.addEventListener('DOMContentLoaded', () => {
    $('cameraClose')?.addEventListener('click', close);
    $('cameraDialog')?.addEventListener('cancel', close);
  });
  return {select, selectSubscriber, selectSubscribers, setEnabled};
})();
