/* 音色工坊 */
(function () {
  const { $, $$, icon, esc, api, renderHeader, renderFooter, renderAds, bytes, dur, timeAgo, toast } = window.UI;

  const state = {
    cfg: null,
    provider: 'mimo',     // 当前音色供应商：mimo | fish
    fishModel: '',
    refData: null,        // {mimo:{enabled,items}, fish:{enabled,items}}
    voices: [],
    renders: [],
    selVoices: new Set(),
    selRenders: new Set(),
    voice: null,          // 当前选中的音色 {kind, key, name, provider, voice?/hint?/refId?/voiceId?/langs?}
    src: 'upload',
    pending: null,        // {blob, name, source, durationMs, langs}
    pendingUrl: null,
    style: '',
    search: '',
    traditional: false,   // 合成前把简体文本转成繁体（闽南语音色更准）
    speed: 1,             // FishAudio 语速倍率（0.5–2.0），MiMo 不支持
    enhanceOn: true,      // AI 情感标签，默认开启；管理员未配置时自动隐藏
    forceOn: false,       // 跳过缓存，强制重新调用上游生成
    toneRows: [],         // 批量模式逐句语气：[{text, tone}]
    collapsed: loadCollapsedGroups()
  };

  // 语言标签展示名
  const LANG_LABELS = { 'zh': '中文', 'zh-TW': '繁體', 'nan': '闽南语', 'en': 'EN', 'ja': 'JA', 'yue': '粤语' };
  function langLabel(l) { return LANG_LABELS[l] || String(l || '').toUpperCase(); }
  // 当前音色是否支持「转繁体朗读」：闽南语或繁体标签
  function traditionalUsable() {
    const v = state.voice;
    if (!v || state.provider !== 'fish') return false;
    const langs = v.langs || (v.raw && v.raw.langs) || [];
    return langs.indexOf('nan') >= 0 || langs.indexOf('zh-TW') >= 0;
  }

  function loadCollapsedGroups() {
    try { return JSON.parse(localStorage.getItem('cf-tts-groups') || '{}') || {}; } catch (e) { return {}; }
  }

  function saveCollapsedGroups() {
    try { localStorage.setItem('cf-tts-groups', JSON.stringify(state.collapsed)); } catch (e) { /* 隐私模式下忽略 */ }
  }

  const MB = 1024 * 1024;
  const MAX_SAMPLE_SEC = 30;
  const SAMPLE_RATE = 24000;

  let cloneLastFocus = null;
  let designLastFocus = null;
  let designSession = '';
  let designCandidates = [];
  let designSelected = -1;
  let designAudio = null;
  let designPlaying = -1;
  // 本次批量生成的各段结果；batchTotal 记录本批总段数，
  // activeSeg 是当前试听的一段，editingSeg 是正在改语气的段。
  let batchResults = [];
  let batchTotal = 0;
  let activeSeg = -1;
  let editingSeg = -1;
  let segBusy = -1;
  // 分段语气编辑失败时保留输入，避免用户重填。
  let segToneDraft = null;
  // 资料库音色列表的行内重命名状态
  let renamingVoice = 0;
  let renameSaving = 0;
  let voiceRenameDraft = '';

  function providerLabel(p) { return p === 'fish' ? 'FishAudio' : 'MiMo'; }

  function currentVoiceProvider(v) {
    if (!v) return '';
    if (v.kind === 'clone') return v.published ? '官方发布' : '我的克隆';
    if (v.provider === 'fish' || v.kind === 'fish') return 'FishAudio';
    return 'MiMo';
  }

  // 当前音色条：让用户无需回头找选中卡片，也知道下一步会用什么声音
  function updateNowVoice() {
    const nameEl = $('#nowVoiceName');
    if (!nameEl) return;
    const v = state.voice;
    if (!v) {
      nameEl.textContent = '尚未选择';
      const meta = $('#nowVoiceMeta');
      if (meta) meta.textContent = '从左侧目录挑一个音色';
      updateTraditionalUI();
      updateEnhanceUI();
      return;
    }
    nameEl.textContent = v.name;
    let meta = currentVoiceProvider(v);
    if (v.kind === 'preset') meta += ' · 预置';
    if (v.kind === 'design') meta += v.key === 'custom' ? ' · 自定义描述' : ' · 原创设计';
    if (v.kind === 'clone' && v.voiceId) meta += ' · ' + providerLabel(state.provider) + ' 合成';
    const metaEl = $('#nowVoiceMeta');
    if (metaEl) metaEl.textContent = meta;
    updateTraditionalUI();
    updateEnhanceUI();
  }

  // 「转繁体朗读」开关：只在 FishAudio 供应商 + 音色标注闽南语/繁体时出现
  function updateTraditionalUI() {
    const row = $('#tradOpt');
    const hint = $('#tradHint');
    if (!row) return;
    const usable = traditionalUsable();
    row.classList.toggle('hidden', !usable);
    if (!usable) return;
    const input = $('#tradMode');
    if (input) input.checked = state.traditional;
    if (hint) hint.textContent = '简转台湾繁体 + 台语词改写，FishAudio 闽南语音色更准';
  }

  // AI 情感标签：只有后台启用、供应商已配置、当前供应商也开启时才出现。
  function enhanceInfo() {
    const e = (state.cfg && state.cfg.enhance) || null;
    if (!e || !e.enabled || !e.configured) return null;
    const p = (e.providers || {})[state.provider] || null;
    if (!p || !p.enabled) return null;
    return e;
  }

  function enhanceBlockedReason() {
    const e = enhanceInfo();
    if (!e) return '';
    if (e.requireLogin && !e.loggedIn) return '登录后可用 AI 情感标签';
    if (state.provider === 'mimo' && state.voice && state.voice.kind === 'design') {
      return '设计音色不支持标签增强';
    }
    return '';
  }

  function enhanceUsable() {
    return !!enhanceInfo() && !enhanceBlockedReason();
  }

  function updateEnhanceUI() {
    const opt = $('#enhanceOpt');
    const input = $('#enhanceMode');
    const hint = $('#enhanceHint');
    if (!opt || !input || !hint || !state.cfg) return;
    if (!enhanceInfo()) {
      opt.classList.add('hidden');
      hint.classList.add('hidden');
      renderToneSheet();
      return;
    }
    opt.classList.remove('hidden');
    input.checked = !!state.enhanceOn;
    const reason = enhanceBlockedReason();
    input.disabled = !!reason;
    hint.textContent = reason || '自动加入情绪、停顿与语气标签';
    hint.classList.remove('hidden');
    renderToneSheet();
  }

  // ================= 逐句语气 =================
  // 批量模式下一行一句，可以为每一句单独写语气提示词。
  // 填了语气的句子会自动调用 AI（即使上面的「AI 情感标签」没勾），
  // 提示词随正文一起交给 AI；留空的句子保持原样。
  function batchLines() {
    const text = $('#ttsText').value.trim();
    return text ? text.split(/\n+/).map(function (s) { return s.trim(); }).filter(Boolean) : [];
  }

  // 语气表的行：批量模式一行一句；单条模式整段文本就是一行，
  // 这样只写一句话时也能单独设定语气。
  function toneLines() {
    const text = $('#ttsText').value.trim();
    if (!text) return [];
    return $('#batchMode').checked ? batchLines() : [text];
  }

  function toneSheetVisible() {
    return !!(enhanceUsable() && toneLines().length > 0);
  }

  // 按句子内容保留已填的语气：改字、增删行时不至于把整张表清空。
  function syncToneRows() {
    const lines = toneLines();
    const prev = state.toneRows || [];
    const used = prev.map(function () { return false; });
    state.toneRows = lines.map(function (text, i) {
      let hit = -1;
      for (let j = 0; j < prev.length; j++) {
        if (!used[j] && prev[j].text === text) { hit = j; break; }
      }
      // 改过字、或在前方插入新行时按位置兜底：语气属于这一行的位置，
      // 只要该位置没被更精确的文字匹配占用，就继续跟着这一行。
      if (hit < 0 && prev[i] && !used[i]) hit = i;
      if (hit >= 0) {
        used[hit] = true;
        return { text: text, tone: prev[hit].tone || '' };
      }
      return { text: text, tone: '' };
    });
  }

  function toneCount() {
    return (state.toneRows || []).filter(function (r) { return (r.tone || '').trim(); }).length;
  }

  function updateToneSummary() {
    const summary = $('#toneSummary');
    const clear = $('#btnClearTones');
    if (!summary) return;
    const n = toneCount();
    summary.textContent = state.toneRows.length + ' 句' + (n ? ' · ' + n + ' 句带语气' : '');
    if (clear) clear.classList.toggle('hidden', !n);
  }

  function renderToneSheet() {
    const sheet = $('#toneSheet');
    if (!sheet) return;
    const show = toneSheetVisible();
    sheet.classList.toggle('hidden', !show);
    if (!show) return;
    const title = sheet.querySelector('.tone-title');
    if (title) title.textContent = $('#batchMode').checked ? '逐句语气' : '这一段语气';
    syncToneRows();
    const rows = $('#toneRows');
    rows.innerHTML = state.toneRows.map(function (row, i) {
      const filled = !!row.tone.trim();
      return '<div class="tone-row' + (filled ? ' filled' : '') + '" data-i="' + i + '">' +
        '<span class="tone-no">' + String(i + 1).padStart(2, '0') + '</span>' +
        '<div class="tone-row-body">' +
          '<div class="tone-line">' + esc(row.text) + '</div>' +
          '<div class="tone-edit">' +
            '<input class="tone-input" type="text" maxlength="200" spellcheck="false" ' +
              'placeholder="这一句怎么读？留空则按默认" value="' + esc(row.tone) + '">' +
            '<span class="tone-ai" title="填了语气会自动调用 AI，只把语气转换成标签，不改写正文">AI</span>' +
          '</div>' +
        '</div>' +
      '</div>';
    }).join('');
    updateToneSummary();
  }

  function toneForLine(i) {
    const row = state.toneRows && state.toneRows[i];
    return row ? String(row.tone || '').trim() : '';
  }

  // ================= 录音 =================
  let mediaStream = null, recorder = null, chunks = [], audioCtx = null, analyser = null, rafId = 0, recTimer = 0, recStart = 0;

  function fmtTime(msv) {
    const s = Math.floor(msv / 1000);
    return String(Math.floor(s / 60)).padStart(2, '0') + ':' + String(s % 60).padStart(2, '0');
  }

  function pickMime() {
    const cands = ['audio/webm;codecs=opus', 'audio/webm', 'audio/ogg;codecs=opus', 'audio/mp4'];
    for (const c of cands) {
      if (window.MediaRecorder && MediaRecorder.isTypeSupported && MediaRecorder.isTypeSupported(c)) return c;
    }
    return '';
  }

  async function startRec() {
    try {
      mediaStream = await navigator.mediaDevices.getUserMedia({
        audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true }
      });
    } catch (e) {
      toast('无法访问麦克风：' + (e.message || '请检查浏览器权限'), 'err');
      return;
    }
    const mime = pickMime();
    try {
      recorder = mime ? new MediaRecorder(mediaStream, { mimeType: mime }) : new MediaRecorder(mediaStream);
    } catch (e) {
      toast('当前浏览器不支持录音', 'err');
      stopTracks();
      return;
    }
    chunks = [];
    recorder.ondataavailable = function (e) { if (e.data && e.data.size) chunks.push(e.data); };
    recorder.onstop = onRecStop;
    recorder.start(200);

    $('#recBtn').classList.add('on');
    $('#recPreview').classList.add('hidden');
    recStart = Date.now();
    $('#recTime').textContent = '00:00';
    recTimer = setInterval(function () {
      $('#recTime').textContent = fmtTime(Date.now() - recStart);
    }, 120);

    // 电平表
    try {
      audioCtx = audioCtx || new (window.AudioContext || window.webkitAudioContext)();
      const src = audioCtx.createMediaStreamSource(mediaStream);
      analyser = audioCtx.createAnalyser();
      analyser.fftSize = 512;
      src.connect(analyser);
      const buf = new Uint8Array(analyser.frequencyBinCount);
      (function tick() {
        analyser.getByteTimeDomainData(buf);
        let peak = 0;
        for (let i = 0; i < buf.length; i++) peak = Math.max(peak, Math.abs(buf[i] - 128));
        $('#meterBar').style.width = Math.min(100, (peak / 128) * 170) + '%';
        rafId = requestAnimationFrame(tick);
      })();
    } catch (e) { /* 电平表失败不影响录音 */ }
  }

  function stopRec() {
    if (recorder && recorder.state === 'recording') recorder.stop();
    $('#recBtn').classList.remove('on');
    clearInterval(recTimer);
    cancelAnimationFrame(rafId);
    $('#meterBar').style.width = '0%';
  }

  function stopTracks() {
    if (mediaStream) {
      mediaStream.getTracks().forEach(function (t) { t.stop(); });
      mediaStream = null;
    }
  }

  async function onRecStop() {
    stopTracks();
    const blob = new Blob(chunks, { type: recorder.mimeType || 'audio/webm' });
    if (!blob.size) { toast('没有录到声音', 'err'); return; }
    try {
      const ab = await blob.arrayBuffer();
      audioCtx = audioCtx || new (window.AudioContext || window.webkitAudioContext)();
      const audioBuf = await audioCtx.decodeAudioData(ab);
      const sample = makeSample(audioBuf);
      if (!sample) { toast('没有检测到有效人声，请靠近麦克风重试', 'err'); return; }
      setPending(sample.blob, 'record', sample.durationMs, 'record.wav');
      const url = URL.createObjectURL(sample.blob);
      const p = $('#recPlayer');
      p.src = url;
      $('#recPreview').classList.remove('hidden');
      $('#recTime').textContent = fmtTime(sample.durationMs);
      if (sample.durationMs < 8000) {
        $('#saveStatus').innerHTML = '<span style="color:var(--amber)">录音仅 ' +
          (sample.durationMs / 1000).toFixed(1) + ' 秒，建议 10 秒以上以获得更好的复刻效果</span>';
      } else {
        $('#saveStatus').textContent = '录音完成，' + (sample.durationMs / 1000).toFixed(1) +
          ' 秒（已统一为 24kHz 单声道）';
      }
    } catch (e) {
      toast('音频解码失败：' + e.message, 'err');
    }
  }

  // 去首尾静音：阈值 0.004，两侧保留 0.2 秒，避免切掉起音与尾音
  function trimSilence(samples, sr) {
    const th = 0.004;
    let start = 0, end = samples.length - 1;
    while (start < samples.length && Math.abs(samples[start]) < th) start++;
    while (end > start && Math.abs(samples[end]) < th) end--;
    if (start > end) return null;
    const pad = Math.floor(sr * 0.2);
    start = Math.max(0, start - pad);
    end = Math.min(samples.length - 1, end + pad);
    return samples.subarray(start, end + 1);
  }

  // 统一样本：去静音、按需截断、24kHz 单声道 16-bit WAV。
  // 克隆默认 30 秒；转写可传 maxSec 放宽上限。
  function makeSample(audioBuf, opts) {
    const maxSec = (opts && opts.maxSec) || MAX_SAMPLE_SEC;
    let mono = toMono(audioBuf);
    const trimmed = trimSilence(mono, audioBuf.sampleRate);
    if (!trimmed || !trimmed.length) return null;
    mono = removeDC(trimmed);
    let dur = mono.length / audioBuf.sampleRate;
    let truncated = false;
    if (dur > maxSec) {
      mono = mono.subarray(0, Math.floor(maxSec * audioBuf.sampleRate));
      dur = maxSec;
      truncated = true;
    }
    applyFades(mono, audioBuf.sampleRate);
    return {
      blob: encodeWav(mono, audioBuf.sampleRate, SAMPLE_RATE),
      durationMs: Math.round(dur * 1000),
      truncated: truncated
    };
  }

  function toMono(buf) {
    const ch = buf.numberOfChannels;
    if (ch === 1) return buf.getChannelData(0);
    // 多声道不做简单平均：反相或有时差的声道相加会抵消人声、产生梳状滤波，
    // 克隆出来就会「不像」甚至变成另一种声音。按语音频段能量选最清晰的一路。
    const sr = buf.sampleRate || 48000;
    const hpA = Math.exp(-2 * Math.PI * 120 / sr);
    const lpB = 1 - Math.exp(-2 * Math.PI * 3600 / sr);
    const limit = Math.min(buf.length, Math.floor(sr * 90));
    let best = 0, bestScore = -1;
    for (let c = 0; c < ch; c++) {
      const d = buf.getChannelData(c);
      let hx = 0, hy = 0, lp = 0, sum = 0;
      for (let i = 0; i < limit; i++) {
        const x = d[i];
        hy = hpA * (hy + x - hx);
        hx = x;
        lp += lpB * (hy - lp);
        sum += lp * lp;
      }
      if (sum > bestScore) { best = c; bestScore = sum; }
    }
    return buf.getChannelData(best);
  }

  // 去直流与首尾淡入淡出：避免克隆样本带着低频偏置或截断爆音。
  function removeDC(s) {
    if (!s.length) return s;
    let sum = 0;
    for (let i = 0; i < s.length; i++) sum += s[i];
    const mean = sum / s.length;
    if (Math.abs(mean) > 1e-4) {
      for (let i = 0; i < s.length; i++) s[i] -= mean;
    }
    return s;
  }

  function applyFades(s, sr) {
    if (s.length < 2) return s;
    let n = Math.max(1, Math.floor(sr * 0.01));
    if (n > Math.floor(s.length / 2)) n = Math.floor(s.length / 2);
    for (let i = 0; i < n; i++) {
      const g = i / n;
      s[i] *= g;
      s[s.length - 1 - i] *= g;
    }
    return s;
  }

  // 下采样前做四阶低通（两级二阶 Butterworth），避免高频折叠成金属感/啸叫。
  function lowPass(s, sr, cutoff) {
    if (!s.length || sr <= 0 || cutoff <= 0 || cutoff >= sr / 2) return s;
    const w0 = 2 * Math.PI * cutoff / sr;
    const cosw = Math.cos(w0);
    const alpha = Math.sin(w0) / Math.SQRT2;
    const b0 = (1 - cosw) / 2, b1 = 1 - cosw, b2 = b0;
    const a0 = 1 + alpha, a1 = -2 * cosw, a2 = 1 - alpha;
    const out = new Float32Array(s.length);
    let x1 = 0, x2 = 0, y1 = 0, y2 = 0;
    for (let i = 0; i < s.length; i++) {
      const x = s[i];
      const y = (b0 * x + b1 * x1 + b2 * x2 - a1 * y1 - a2 * y2) / a0;
      out[i] = y;
      x2 = x1; x1 = x;
      y2 = y1; y1 = y;
    }
    return out;
  }

  function encodeWav(samples, sr, target) {
    const TARGET = target || 44100;
    let s = samples, r = sr;
    if (sr !== TARGET) {
      if (sr > TARGET) {
        const cutoff = 0.45 * TARGET;
        s = lowPass(s, sr, cutoff);
        s = lowPass(s, sr, cutoff);
      }
      r = TARGET;
      const L = Math.floor(s.length * TARGET / sr);
      const out = new Float32Array(L);
      for (let i = 0; i < L; i++) {
        const t = i * sr / TARGET, j = Math.floor(t), f = t - j;
        out[i] = (s[j] || 0) * (1 - f) + (s[j + 1] || 0) * f;
      }
      s = out;
    }
    const b = new ArrayBuffer(44 + s.length * 2), v = new DataView(b);
    const ws = function (o, t) { for (let i = 0; i < t.length; i++) v.setUint8(o + i, t.charCodeAt(i)); };
    ws(0, 'RIFF'); v.setUint32(4, 36 + s.length * 2, true); ws(8, 'WAVE'); ws(12, 'fmt ');
    v.setUint32(16, 16, true); v.setUint16(20, 1, true); v.setUint16(22, 1, true);
    v.setUint32(24, r, true); v.setUint32(28, r * 2, true); v.setUint16(32, 2, true); v.setUint16(34, 16, true);
    ws(36, 'data'); v.setUint32(40, s.length * 2, true);
    for (let i = 0; i < s.length; i++) {
      const x = Math.max(-1, Math.min(1, s[i]));
      v.setInt16(44 + i * 2, x < 0 ? x * 0x8000 : x * 0x7fff, true);
    }
    return new Blob([b], { type: 'audio/wav' });
  }

  // ================= 音视频转文字 =================
  function setAsrBusy(busy, msg) {
    const btn = $('#btnAsr');
    if (btn) {
      btn.disabled = busy;
      btn.innerHTML = busy
        ? '<span class="spinner"></span> 转写中'
        : '从音视频提取文案';
    }
    const st = $('#asrStatus');
    if (st && msg !== undefined) st.textContent = msg;
  }

  function applyTranscript(text) {
    text = String(text || '').trim();
    if (!text) return;
    const el = $('#ttsText');
    const cur = el.value.trim();
    if (cur) {
      const replace = confirm('合成文本里已有内容。\n\n确定：用提取结果替换\n取消：追加到现有文本末尾');
      el.value = replace ? text : (cur + '\n' + text);
    } else {
      el.value = text;
    }
    el.dispatchEvent(new Event('input', { bubbles: true }));
    el.focus();
    el.scrollTop = el.scrollHeight;
  }

  async function transcribeFile(file) {
    if (!file) return;
    const asr = (state.cfg && state.cfg.asr) || {};
    const provider = asr.provider;
    if (!provider) {
      toast('后台还没有配置可用的转写通道', 'err');
      return;
    }
    const maxMB = asr.maxMb || 50;
    if (file.size > maxMB * MB) {
      toast('文件超过 ' + maxMB + ' MB，请换更短的片段', 'err');
      return;
    }

    let blob = file;
    let name = file.name || 'input';
    if (provider === 'mimo') {
      const maxSec = asr.mimoMaxSec || 120;
      setAsrBusy(true, '正在读取并压缩音频…');
      try {
        const ab = await file.arrayBuffer();
        audioCtx = audioCtx || new (window.AudioContext || window.webkitAudioContext)();
        const buf = await audioCtx.decodeAudioData(ab.slice(0));
        const sample = makeSample(buf, { maxSec: maxSec });
        if (!sample) throw new Error('没有检测到有效人声');
        blob = sample.blob;
        name = 'transcribe.wav';
        if (sample.truncated) setAsrBusy(true, '已截取前 ' + maxSec + ' 秒，正在识别…');
      } catch (e) {
        setAsrBusy(false, '');
        toast('MiMo 转写只读 WAV / MP3：' + (e.message || '无法解码该文件'), 'err');
        return;
      }
    } else {
      setAsrBusy(true, '正在上传并识别，长视频可能需要一会儿…');
    }

    const fd = new FormData();
    fd.append('file', blob, name);
    fd.append('provider', provider);
    try {
      const res = await fetch('/api/tts/transcribe', { method: 'POST', body: fd, credentials: 'same-origin' });
      const data = await res.json().catch(function () { return null; });
      if (!res.ok) {
        const msg = data && (data.message || (typeof data.error === 'string' && data.error));
        throw new Error(msg || ('转写失败 HTTP ' + res.status));
      }
      const text = ((data && data.text) || '').trim();
      if (!text) throw new Error('没有识别到文字，请换一段有人声的文件');
      applyTranscript(text);
      setAsrBusy(false, '已提取 ' + text.length + ' 字');
      toast('文案已填入合成文本', 'ok');
    } catch (e) {
      setAsrBusy(false, '');
      toast(e.message, 'err');
    }
  }

  // ================= 上传 =================
  function setPending(blob, source, durationMs, name) {
    state.pending = {
      blob: blob, source: source, durationMs: durationMs || 0,
      name: name || blob.name || '音频片段'
    };
    $('#btnSaveVoice').disabled = false;
    if (!source || source === 'upload') {
      $('#fileName').textContent = state.pending.name;
      $('#fileSize').textContent = bytes(blob.size);
      const url = URL.createObjectURL(blob);
      $('#filePlayer').src = url;
      $('#fileInfo').classList.remove('hidden');
    }
  }

  async function handleFile(file) {
    if (!file) return;
    const maxVideo = (state.cfg.maxVideoMb || 50) * MB;
    if (file.size > maxVideo) {
      toast('文件超过 ' + (state.cfg.maxVideoMb || 50) + ' MB 限制', 'err');
      return;
    }
    const baseName = file.name.replace(/\.[^.]+$/, '').slice(0, 40);
    const isMedia = /\.(wav|mp3|m4a|aac|flac|ogg|opus|mp4|mov|m4v|webm|mkv|avi|flv)$/i.test(file.name) ||
      /^(audio|video)\//.test(file.type || '');

    // 浏览器能解码的（WAV/MP3/M4A 与 MP4/MOV/WEBM 等）统一在本地抽音频，
    // 服务端只需要处理无法解码的容器。
    let converted = null;
    try {
      const ab = await file.arrayBuffer();
      audioCtx = audioCtx || new (window.AudioContext || window.webkitAudioContext)();
      const buf = await audioCtx.decodeAudioData(ab.slice(0));
      converted = makeSample(buf);
    } catch (e) { converted = null; }

    if (converted) {
      const maxAudio = (state.cfg.maxUploadMb || 2) * MB;
      if (converted.blob.size > maxAudio) {
        toast('提取后的音频超过 ' + state.cfg.maxUploadMb + ' MB，请换更短的片段', 'err');
        return;
      }
      setPending(converted.blob, 'upload', converted.durationMs, baseName + '.wav');
      if (!$('#voiceName').value.trim()) $('#voiceName').value = baseName;
      let msg = '已提取音频 · ' + (converted.durationMs / 1000).toFixed(1) + ' 秒' +
        (converted.truncated ? '（已取前 30 秒）' : '') + ' · 24kHz 单声道';
      if (converted.durationMs < 8000) {
        msg += ' <span style="color:var(--amber)">建议 10 秒以上</span>';
      }
      $('#saveStatus').innerHTML = msg;
      return;
    }

    if (!isMedia) {
      toast('无法识别该文件，请换音频或常见视频格式', 'err');
      return;
    }
    // 浏览器解不了（如部分 MKV/AVI/FLAC）：原样交给服务端 ffmpeg 抽取
    setPending(file, 'upload', 0, file.name);
    if (!$('#voiceName').value.trim()) $('#voiceName').value = baseName;
    $('#saveStatus').innerHTML =
      '<span style="color:var(--amber)">浏览器无法直接解析，将由服务端提取音频（需管理员安装 ffmpeg）</span>';
  }

  async function saveVoice() {
    if (!state.pending) return;
    const btn = $('#btnSaveVoice');
    btn.disabled = true;
    const old = btn.textContent;
    btn.innerHTML = '<span class="spinner"></span> 保存中';
    const fd = new FormData();
    const name = $('#voiceName').value.trim() || ('音色 ' + new Date().toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }));
    fd.append('audio', state.pending.blob, state.pending.name || 'sample.wav');
    fd.append('name', name);
    fd.append('source', state.pending.source);
    fd.append('durationMs', String(state.pending.durationMs || 0));
    // 语言标签：勾选后前台会显示标签并解锁「转繁体朗读」
    const langs = [];
    $$('#cloneLangs input[type=checkbox]:checked').forEach(function (c) {
      if (c.value) langs.push(c.value);
    });
    fd.append('langs', langs.join(','));

    try {
      const res = await fetch('/api/tts/voices', { method: 'POST', body: fd, credentials: 'same-origin' });
      const data = await res.json().catch(function () { return null; });
      if (!res.ok) throw new Error((data && data.message) || '保存失败');
      const created = data && data.voice;
      toast('音色已保存，并切换到这个声音', 'ok');
      resetPending();
      closeCloneDialog();
      await loadVoices();
      if (created) {
        const item = cloneItems().find(function (x) { return x.voiceId === created.id; });
        if (item) selectVoice(item);
      }
      $('#saveStatus').textContent = '';
    } catch (e) {
      toast(e.message, 'err');
      btn.disabled = false;
    }
    btn.textContent = old;
  }

  function resetPending() {
    state.pending = null;
    $('#btnSaveVoice').disabled = true;
    $('#voiceName').value = '';
    $('#fileInfo').classList.add('hidden');
    $('#fileInput').value = '';
    $('#recPreview').classList.add('hidden');
    $('#recTime').textContent = '00:00';
  }

  // ================= 音色库 =================
  async function loadVoices() {
    try {
      const res = await api.get('/api/tts/voices');
      state.voices = res.items || [];
    } catch (e) {
      state.voices = [];
      toast(e.message, 'err');
    }
    // 清理已失效的选择
    const ids = new Set(state.voices.map(function (v) { return v.id; }));
    state.selVoices.forEach(function (id) { if (!ids.has(id)) state.selVoices.delete(id); });
    // 当前选中的克隆音色被删掉时，清空选择
    if (state.voice && state.voice.kind === 'clone' && !ids.has(state.voice.voiceId)) state.voice = null;
    // 正在改名的音色被删掉时，收起编辑态
    if (renamingVoice && !ids.has(renamingVoice)) {
      renamingVoice = 0;
      renameSaving = 0;
      voiceRenameDraft = '';
    }
    renderVoices();
    renderVoicePicker();
  }

  function myVoices() {
    return state.voices.filter(function (v) { return !v.published; });
  }

  function publicVoices() {
    return state.voices.filter(function (v) { return v.published; });
  }

  function voiceSourceLabel(source) {
    return source === 'record' ? '录音' : source === 'design' ? '文字设计' : '上传';
  }

  function renderVoices() {
    const grid = $('#voiceGrid');
    const mine = myVoices();
    const pub = publicVoices();
    $('#voiceCount').textContent = mine.length;
    const summary = $('#voiceCountSummary');
    if (summary) summary.textContent = mine.length + ' 个我的音色' +
      (pub.length ? ' · ' + pub.length + ' 个官方' : '');
    if (!mine.length) {
      grid.innerHTML = '<div class="empty" style="padding:40px 20px">' +
        (pub.length
          ? '还没有自己的克隆音色。官方已发布 ' + pub.length + ' 个音色，可直接在左侧目录选用。'
          : '还没有克隆音色。点右上角「克隆我的声音」，上传或录一段人声。') + '</div>';
    } else {
      grid.innerHTML = mine.map(function (v) {
        const sel = state.selVoices.has(v.id) ? ' sel' : '';
        const langTags = (v.langs || []).map(function (l) {
          return '<span class="tag' + (l === 'nan' ? ' tag-lang-nan' : '') + '">' + esc(langLabel(l)) + '</span>';
        }).join('');
        const renaming = renamingVoice === v.id;
        const saving = renameSaving === v.id;
        const nameHTML = renaming
          ? '<div class="voice-rename' + (saving ? ' saving' : '') + '" data-id="' + v.id + '">' +
              '<input class="input voice-name-input" type="text" data-id="' + v.id + '" maxlength="40" ' +
                'spellcheck="false" aria-label="音色名称" value="' + esc(voiceRenameDraft) + '"' +
                (saving ? ' disabled' : '') + '>' +
              '<button class="iconbtn" type="button" data-act="saverename" data-id="' + v.id + '"' +
                ' title="保存名称" aria-label="保存名称"' + (saving ? ' disabled' : '') + '>' + icon('check', 12) + '</button>' +
              '<button class="iconbtn" type="button" data-act="cancelrename" data-id="' + v.id + '"' +
                ' title="取消重命名" aria-label="取消重命名"' + (saving ? ' disabled' : '') + '>' + icon('x', 12) + '</button>' +
            '</div>'
          : '<button class="voice-name" type="button" data-act="rename" data-id="' + v.id + '"' +
            ' title="点击修改名称" aria-label="修改音色名称：' + esc(v.name) + '">' + esc(v.name) + '</button>';
        return '<div class="voice-item' + sel + (renaming ? ' renaming' : '') + '" data-id="' + v.id + '"' +
          ' role="listitem"' + (saving ? ' aria-busy="true"' : '') + '>' +
          '<input type="checkbox" class="vsel" data-id="' + v.id + '"' + (sel ? ' checked' : '') +
          ' style="accent-color:var(--accent)">' +
          '<div class="voice-main">' +
            '<div class="voice-title">' + nameHTML + '</div>' +
            '<div class="voice-meta">' +
              '<span>' + (v.durationMs ? dur(v.durationMs) : '—') + '</span>' +
              '<span>' + bytes(v.size) + '</span>' +
              '<span>' + voiceSourceLabel(v.source) + '</span>' +
              (langTags ? '<span class="voice-langs">' + langTags + '</span>' : '<span>未标注语言</span>') +
            '</div>' +
          '</div>' +
          '<audio preload="none" controls src="/api/tts/voices/' + v.id + '/audio"></audio>' +
          '<span class="ops">' +
            '<button class="iconbtn" data-act="langs" data-id="' + v.id + '" title="语言标签">' + icon('globe', 12) + '</button>' +
            '<button class="iconbtn" data-act="rename" data-id="' + v.id + '" title="重命名">' + icon('edit', 12) + '</button>' +
            '<button class="iconbtn danger" data-act="del" data-id="' + v.id + '" title="删除">' + icon('trash', 12) + '</button>' +
          '</span>' +
          '</div>';
      }).join('');
    }
    updateVoiceBar();
  }

  function focusVoiceName(id) {
    const btn = $('#voiceGrid .voice-item[data-id="' + id + '"] .voice-name');
    if (btn) btn.focus();
  }

  function startVoiceRename(id) {
    if (renameSaving) return;
    const v = state.voices.find(function (x) { return x.id === id; });
    if (!v) return;
    if (renamingVoice === id) {
      const active = $('#voiceGrid .voice-name-input[data-id="' + id + '"]');
      if (active) active.focus();
      return;
    }
    renamingVoice = id;
    voiceRenameDraft = v.name;
    renderVoices();
    const input = $('#voiceGrid .voice-name-input[data-id="' + id + '"]');
    if (input) { input.focus(); input.select(); }
  }

  function cancelVoiceRename(id) {
    if (renameSaving) return;
    renamingVoice = 0;
    voiceRenameDraft = '';
    renderVoices();
    focusVoiceName(id);
  }

  async function saveVoiceRename(id) {
    if (renameSaving) return;
    const v = state.voices.find(function (x) { return x.id === id; });
    if (!v) return;
    const input = $('#voiceGrid .voice-name-input[data-id="' + id + '"]');
    const name = String(input ? input.value : voiceRenameDraft).trim();
    if (!name) {
      toast('音色名称不能为空', 'err');
      if (input) input.focus();
      return;
    }
    if (name === v.name) {
      cancelVoiceRename(id);
      return;
    }
    renameSaving = id;
    voiceRenameDraft = name;
    const row = $('#voiceGrid .voice-item[data-id="' + id + '"]');
    const box = row && row.querySelector('.voice-rename');
    if (row) row.setAttribute('aria-busy', 'true');
    if (box) {
      box.classList.add('saving');
      box.querySelectorAll('input, button').forEach(function (el) { el.disabled = true; });
    }
    try {
      await api.patch('/api/tts/voices/' + id, { name: name });
      // 当前正在用的克隆音色立即改用新名称，目录和「当前音色」一起刷新。
      if (state.voice && state.voice.kind === 'clone' && state.voice.voiceId === id) {
        state.voice.name = name;
      }
      renamingVoice = 0;
      renameSaving = 0;
      voiceRenameDraft = '';
      await loadVoices();
      toast('已重命名', 'ok');
      focusVoiceName(id);
    } catch (err) {
      renameSaving = 0;
      voiceRenameDraft = name;
      renderVoices();
      const retry = $('#voiceGrid .voice-name-input[data-id="' + id + '"]');
      if (retry) { retry.focus(); retry.select(); }
      toast(err.message, 'err');
    }
  }

  function updateVoiceBar() {
    const mine = myVoices();
    const n = state.selVoices.size;
    $('#voiceSelCount').textContent = n ? ('已选 ' + n + ' 个') : '未选择';
    $('#btnDlVoices').disabled = !n;
    $('#btnDelVoices').disabled = !n;
    const all = mine.length > 0 && n === mine.length;
    $('#voiceSelAll').checked = all;
  }


  // ================= 合成 =================
  // 结果卡片：单条生成直接显示；批量生成时上方保留播放器，下方列出本批每一段。
  function paintResult(res, autoplay) {
    if (!res || !res.render) return;
    const player = $('#synthPlayer');
    if (player) {
      player.src = res.url;
      if (autoplay) player.play().catch(function () {});
    }
    const seg = segmentLabel(res.segIndex, res.segTotal);
    const vname = res.render.voiceName || '';
    const model = res.render.model || '';
    const enh = res.enhance || {};
    const tradOn = enh.notes === 'traditional' && res.finalText;
    const tradBox = $('#tradFinal');
    if (tradBox) {
      if (tradOn) {
        tradBox.classList.remove('hidden');
        $('#tradFinalBody').textContent = res.finalText;
      } else {
        tradBox.classList.add('hidden');
      }
    }
    const enhTag = (enh.applied
      ? ' · <span class="tag tag-ai">AI情感标签</span>'
      : (enh.attempted ? ' · <span class="enhance-miss" title="' +
          (enh.reason === 'duplicated'
            ? 'AI 返回了重复正文，已按原文合成，避免连读两遍'
            : enh.reason === 'text_changed'
              ? 'AI 改动了正文，已按原文合成，避免念错或加词'
              : enh.reason === 'no_tags'
                ? 'AI 没有生成可用标签，已按原文合成'
                : 'AI 标签未生效，已按原文合成') + '">原文合成</span>' : '')) +
      (tradOn ? ' · <span class="tag tag-lang-nan">台语化朗读</span>' : '') +
      (res.tone && enh.applied ? ' · <span class="tag tag-ai" title="这一句由 AI 把语气转换成标签，正文保持原文">逐句语气</span>' : '') +
      (res.cached ? ' · <span class="tag">缓存复用</span>' : '') +
      (res.forced ? ' · <span class="tag" title="已跳过缓存重新生成">新生成</span>' : '') +
      (res.fallbackFrom === 'fish' ? ' · <span class="tag tag-off" title="FishAudio 自定义音色暂不可用，已自动改用 MiMo 合成">已切换 MiMo</span>' : '');
    $('#synthMeta').innerHTML =
      (seg ? '<span class="tag tag-accent">' + esc(seg) + '</span> · ' : '') +
      '<span style="color:var(--text)">' + esc(vname) + '</span>' +
      (model ? ' · <span class="mono">' + esc(model) + '</span>' : '') +
      ' · ' + dur(res.duration) + ' · ' + bytes(res.size) +
      ' · <span class="mono">' + window.UI.ms(res.ms) + '</span>' + enhTag;
    const dlRender = Object.assign({}, res.render, {
      segmentIndex: res.segIndex, segmentTotal: res.segTotal
    });
    $('#btnDlOne').href = res.url + '?download=1';
    $('#btnDlOne').setAttribute('download', renderDownloadName(dlRender));
    $('#btnDlOne').title = seg ? '下载' + seg : '下载 WAV';
  }

  function segToneEditor(res, i) {
    const seg = segmentLabel(res.segIndex, res.segTotal);
    const value = segToneDraft && segToneDraft.i === i
      ? segToneDraft.value
      : (res.tone || '');
    return '<div class="seg-edit" data-i="' + i + '">' +
      '<div class="seg-edit-head">' +
        '<span class="seg-edit-title">' + esc(seg) + ' 的语气</span>' +
        '<span class="seg-ai" title="填了语气会调用 AI，只把语气转换成标签，不改写正文">AI</span>' +
      '</div>' +
      '<div class="seg-edit-row">' +
        '<input class="tone-input seg-tone-input" type="text" maxlength="200" spellcheck="false" ' +
          'data-i="' + i + '" aria-label="' + esc(seg) + '的语气提示词" ' +
          'placeholder="例如：压低声音，像在耳边说话" value="' + esc(value) + '">' +
        '<button class="btn btn-primary btn-xs" type="button" data-act="savetone" data-i="' + i + '">保存并重生成</button>' +
        '<button class="btn btn-ghost btn-xs" type="button" data-act="canceltone" data-i="' + i + '">取消</button>' +
      '</div>' +
      '<div class="seg-edit-note">只重生成这一段，其余分段不动；留空不加语气。</div>' +
    '</div>';
  }

  function renderBatchResults(items, total) {
    batchResults = items || [];
    batchTotal = Number(total) || (batchResults[0] && batchResults[0].segTotal) || batchResults.length;
    const box = $('#synthSegments');
    const flag = $('#synthResultFlag');
    if (!box) return;
    if (!batchResults.length) {
      batchTotal = 0;
      activeSeg = -1;
      editingSeg = -1;
      segToneDraft = null;
      box.classList.add('hidden');
      if (flag) flag.textContent = '生成结果';
      return;
    }
    if (editingSeg >= batchResults.length) editingSeg = -1;
    box.classList.remove('hidden');
    if (flag) flag.textContent = '分段结果';
    const summary = $('#segSummary');
    if (summary) {
      const toned = batchResults.filter(function (r) { return !!(r.tone || '').trim(); }).length;
      summary.textContent = (batchResults.length < batchTotal
        ? '成功 ' + batchResults.length + ' / ' + batchTotal + ' 段'
        : batchTotal + ' 段') + (toned ? ' · ' + toned + ' 句语气' : '');
    }
    $('#segList').innerHTML = batchResults.map(function (res, i) {
      const enh = res.enhance || {};
      const seg = segmentLabel(res.segIndex, res.segTotal);
      const dlRender = Object.assign({}, res.render, {
        segmentIndex: res.segIndex, segmentTotal: res.segTotal
      });
      const busy = segBusy === i;
      const locked = segBusy >= 0;
      const toneBtn = res.aiCapable !== false
        ? '<button class="iconbtn seg-act" type="button" data-act="edittone" data-i="' + i + '"' +
            ' title="调整这一段的语气（只重生成这一段）" aria-label="调整' + esc(seg) + '的语气"' +
            (locked ? ' disabled' : '') + '>' + icon('edit', 11) + '</button>'
        : '';
      const row = '<div class="seg-item' + (activeSeg === i ? ' on' : '') + (busy ? ' busy' : '') +
          '" data-i="' + i + '"' + (activeSeg === i ? ' aria-current="true"' : '') +
          (busy ? ' aria-busy="true"' : '') + '>' +
        '<span class="seg-no">' + String(res.segIndex || i + 1).padStart(2, '0') + '</span>' +
        '<button class="seg-main" type="button" data-act="playseg" data-i="' + i + '"' +
          ' aria-label="试听' + esc(seg) + '" title="' + esc(res.segText || '') + '">' +
          '<span class="seg-play" aria-hidden="true">' + icon('play', 10) + '</span>' +
          '<span class="seg-text">' + esc(res.segText || res.render.text || '') + '</span>' +
        '</button>' +
        (enh.applied ? '<span class="seg-ai" title="这一段使用了 AI 情感标签">AI</span>' : '') +
        '<span class="seg-meta' + (busy ? ' seg-meta-busy' : '') + '">' +
          (busy ? '重新生成中…' : dur(res.duration)) + '</span>' +
        '<span class="seg-ops">' + toneBtn +
          '<button class="iconbtn seg-act" type="button" data-act="regenseg" data-i="' + i + '"' +
            ' title="强制重新生成这一段（跳过缓存）" aria-label="强制重新生成' + esc(seg) + '"' +
            (locked ? ' disabled' : '') + '>' + icon('refresh', 11) + '</button>' +
        '</span>' +
        '<a class="iconbtn seg-dl" href="' + esc(res.url) + '?download=1" download="' +
          esc(renderDownloadName(dlRender)) + '" title="下载' + esc(seg) + '">' +
          icon('download', 12) + '</a>' +
        '</div>';
      return '<div class="seg-block">' + row + (editingSeg === i ? segToneEditor(res, i) : '') + '</div>';
    }).join('');
  }

  function selectBatchResult(i, autoplay) {
    const res = batchResults[i];
    if (!res) return;
    activeSeg = i;
    paintResult(res, autoplay);
    $$('#segList .seg-item').forEach(function (row) {
      const on = Number(row.getAttribute('data-i')) === i;
      row.classList.toggle('on', on);
      if (on) row.setAttribute('aria-current', 'true');
      else row.removeAttribute('aria-current');
    });
  }

  function openSegTone(i) {
    if (!batchResults[i] || segBusy >= 0) return;
    if (batchResults[i].aiCapable === false) {
      toast('这一段的音色不支持 AI 语气改写', 'err');
      return;
    }
    if (editingSeg === i) {
      editingSeg = -1;
      segToneDraft = null;
      renderBatchResults(batchResults, batchTotal);
      const btn = $('#segList .seg-item[data-i="' + i + '"] [data-act="edittone"]');
      if (btn) btn.focus();
      return;
    }
    editingSeg = i;
    segToneDraft = null;
    renderBatchResults(batchResults, batchTotal);
    const input = $('#segList .seg-edit[data-i="' + i + '"] .seg-tone-input');
    if (input) { input.focus(); input.select(); }
  }

  function cancelSegTone(i) {
    if (editingSeg !== i) return;
    editingSeg = -1;
    segToneDraft = null;
    renderBatchResults(batchResults, batchTotal);
    const btn = $('#segList .seg-item[data-i="' + i + '"] [data-act="edittone"]');
    if (btn) btn.focus();
  }

  function syncToneFromSegment(segIndex, text, tone) {
    const row = (state.toneRows || [])[Number(segIndex) - 1];
    if (!row || row.text !== text) return;
    row.tone = tone;
    if (toneSheetVisible()) renderToneSheet();
  }

  async function regenerateSegment(i, tone, action) {
    const old = batchResults[i];
    if (!old || segBusy >= 0) return;
    if (!old.req) { toast('这一段的生成参数已丢失，请重新生成整批', 'err'); return; }
    const seg = segmentLabel(old.segIndex, old.segTotal);
    const fromToneEdit = action === 'tone';
    if (fromToneEdit && old.aiCapable === false) {
      toast('这一段的音色不支持 AI 语气改写', 'err');
      return;
    }
    if (!fromToneEdit) segToneDraft = null;
    segBusy = i;
    editingSeg = -1;
    const btn = $('#btnSynth');
    btn.disabled = true;
    const status = $('#synthStatus');
    status.innerHTML = '<span class="spinner"></span> ' +
      esc(fromToneEdit ? '按新语气重新生成 ' + seg + '…' : '强制重新生成 ' + seg + '…');
    renderBatchResults(batchResults, batchTotal);

    const buildReq = function (base) {
      const req = Object.assign({}, base, {
        text: old.segText,
        segmentIndex: old.segIndex,
        segmentTotal: old.segTotal,
        force: true
      });
      if (tone) req.tone = tone; else delete req.tone;
      return req;
    };
    let next = null, fellBack = false, err = null;
    try {
      let req = buildReq(old.req);
      try {
        next = await api.post('/api/tts/synthesize', req);
      } catch (firstErr) {
        if (!old.mimoFallback) throw firstErr;
        req = buildReq(old.mimoFallback);
        try {
          next = await api.post('/api/tts/synthesize', req);
          fellBack = true;
        } catch (secondErr) {
          throw new Error(firstErr.message + '；改用 MiMo 也失败：' + secondErr.message);
        }
      }
    } catch (e) {
      err = e;
    }

    segBusy = -1;
    btn.disabled = false;
    if (err) {
      status.innerHTML = '<span style="color:var(--red)">' +
        esc(seg) + ' 重新生成失败：' + esc(err.message) + '</span>';
      toast(err.message, 'err');
      if (fromToneEdit) {
        // 失败时把刚才输入的语气留在编辑框里，改一下参数就能直接重试。
        segToneDraft = { i: i, value: tone };
        editingSeg = i;
      }
      renderBatchResults(batchResults, batchTotal);
      if (fromToneEdit) {
        const input = $('#segList .seg-edit[data-i="' + i + '"] .seg-tone-input');
        if (input) { input.focus(); input.select(); }
      }
      return;
    }

    next.tone = tone;
    next.forced = true;
    next.segIndex = old.segIndex;
    next.segTotal = old.segTotal;
    next.segText = old.segText;
    next.aiCapable = old.aiCapable;
    const stored = Object.assign({}, fellBack ? old.mimoFallback : old.req, {
      text: old.segText, segmentIndex: old.segIndex, segmentTotal: old.segTotal
    });
    delete stored.force;
    delete stored.tone;
    next.req = stored;
    next.mimoFallback = fellBack ? null : old.mimoFallback;
    if (fellBack) {
      next.fallbackFrom = 'fish';
      toast('FishAudio 自定义音色暂不可用，已自动改用 MiMo 合成', 'ok');
    } else if (old.fallbackFrom) {
      next.fallbackFrom = old.fallbackFrom;
    }
    batchResults[i] = next;
    segToneDraft = null;
    syncToneFromSegment(old.segIndex, old.segText, tone);
    activeSeg = i;
    renderBatchResults(batchResults, batchTotal);
    selectBatchResult(i, true);
    status.textContent = seg + ' 已重新生成' + (fellBack ? '（已切换 MiMo）' : '');
    toast(seg + ' 已重新生成', 'ok');
    await loadRenders();
  }

  async function saveSegTone(i, raw) {
    if (segBusy >= 0 || !batchResults[i]) return;
    await regenerateSegment(i, String(raw || '').trim(), 'tone');
  }

  async function forceRegenerateSegment(i) {
    if (segBusy >= 0 || !batchResults[i]) return;
    await regenerateSegment(i, batchResults[i].tone || '', 'force');
  }

  async function synthesize() {
    if (segBusy >= 0) { toast('正在重新生成分段，请稍候', 'err'); return; }
    const text = $('#ttsText').value.trim();
    if (!text) { toast('请输入要合成的文本', 'err'); return; }
    const max = state.cfg.maxChars || 2000;
    const isFish = state.provider === 'fish';

    const payloadBase = {
      style: isFish ? '' : state.style,
      format: 'wav',
      provider: state.provider,
      traditional: !!(isFish && state.traditional && traditionalUsable()),
      speed: isFish ? Number(state.speed) || 1 : 0,
      enhance: !!(state.enhanceOn && enhanceUsable()),
      force: !!state.forceOn
    };
    const sel = state.voice;
    if (!sel) { toast('请先在第一步选择一个音色', 'err'); return; }
    if (isFish) {
      // 模型是生成条件的一部分：预置音色也要带上下拉框里选中的模型，
      // 否则服务端永远按默认模型解析，换模型后仍会命中旧缓存。
      payloadBase.model = state.fishModel;
      if (sel.kind === 'clone') {
        payloadBase.mode = 'clone';
        payloadBase.voiceId = sel.voiceId;
      } else if (sel.kind === 'fish' || sel.kind === 'preset') {
        payloadBase.mode = 'preset';
        payloadBase.preset = sel.key;
      } else {
        toast('请选择一个 FishAudio 预置音色或克隆音色', 'err');
        return;
      }
    } else if (sel.kind === 'preset') {
      payloadBase.mode = 'preset';
      payloadBase.preset = sel.voice;
    } else if (sel.kind === 'design') {
      payloadBase.mode = 'design';
      payloadBase.design = sel.key === 'custom'
        ? $('#designHint').value.trim()
        : sel.hint;
      if (!payloadBase.design) { toast('请先填写自定义音色描述', 'err'); return; }
    } else {
      payloadBase.mode = 'clone';
      payloadBase.voiceId = sel.voiceId;
    }

    const batch = $('#batchMode').checked;
    let lines = batch ? batchLines() : [text];
    if (enhanceUsable()) syncToneRows();
    for (const l of lines) {
      if (l.length > max) { toast('单行文本超出 ' + max + ' 字上限', 'err'); return; }
    }

    const btn = $('#btnSynth');
    btn.disabled = true;
    const status = $('#synthStatus');
    let okCount = 0, failCount = 0, cacheCount = 0, last = null;
    let freeFallbackNoticed = false;
    // 逐段改语气是否可用，按生成这一批时的音色判断；之后再换音色也不影响已有分段。
    const batchToneUsable = enhanceUsable();
    batchResults = [];
    batchTotal = 0;
    activeSeg = -1;
    editingSeg = -1;
    segToneDraft = null;

    // FishAudio 自定义音色（克隆）在免费 Key / 旧 Key 下常因额度或模型归属失败。
    // 本地音色样本两个供应商通用，失败时自动用 MiMo 克隆兜底，结果里会标明。
    const mimoCfg = (state.cfg && state.cfg.providers && state.cfg.providers.mimo) || {};
    const canMimoFallback = isFish && sel.kind === 'clone' && mimoCfg.enabled && mimoCfg.hasKey;
    let preferMimoFallback = false;
    const mimoFallbackPayload = function (base) {
      return Object.assign({}, base, {
        provider: 'mimo', mode: 'clone', voiceId: sel.voiceId,
        model: '', style: state.style || '', speed: 0, traditional: false
      });
    };
    const postMimoFallback = function (base) {
      return api.post('/api/tts/synthesize', mimoFallbackPayload(base));
    };

    for (let i = 0; i < lines.length; i++) {
      const label = lines.length > 1 ? ('生成中 ' + (i + 1) + '/' + lines.length + ' · ') : '生成中…';
      status.innerHTML = '<span class="spinner"></span> ' + esc(label) +
        esc(lines[i].slice(0, 20)) + (lines[i].length > 20 ? '…' : '');
      try {
        const tone = enhanceUsable() ? toneForLine(batch ? i : 0) : '';
        const base = Object.assign({}, payloadBase, { text: lines[i] });
        if (tone) base.tone = tone;
        if (batch) {
          base.segmentIndex = i + 1;
          base.segmentTotal = lines.length;
        }
        let res, fellBack = false;
        if (preferMimoFallback) {
          res = await postMimoFallback(base);
          fellBack = true;
        } else {
          try {
            res = await api.post('/api/tts/synthesize', base);
          } catch (firstErr) {
            if (!canMimoFallback) throw firstErr;
            try {
              res = await postMimoFallback(base);
              fellBack = true;
              preferMimoFallback = true;
              toast('FishAudio 自定义音色合成失败：' + firstErr.message + '；已改用 MiMo 合成', 'warn', 7000);
            } catch (secondErr) {
              throw new Error(firstErr.message + '；改用 MiMo 也失败：' + secondErr.message);
            }
          }
        }
        okCount++;
        if (res.cached) cacheCount++;
        // 付费模型余额不足时后端会自动换免费模型；明确提示一次，避免用户
        // 以为音色质量突然变了却不知道原因。
        if (!freeFallbackNoticed && isFish && res.render &&
            /-free$/i.test(res.render.model || '') && res.render.model !== state.fishModel) {
          freeFallbackNoticed = true;
          toast('FishAudio 余额不足，已自动改用免费模型 ' + res.render.model, 'ok');
        }
        last = res;
        last.tone = tone;
        last.forced = !!payloadBase.force;
        last.segIndex = i + 1;
        last.segTotal = lines.length;
        last.segText = lines[i];
        last.aiCapable = batchToneUsable;
        // 保存这一段的完整请求条件，供行内「改语气 / 强制重生成」复用。
        // force / tone 每次重生成时单独决定，不固化进基础参数。
        const storeReq = fellBack ? mimoFallbackPayload(base) : Object.assign({}, base);
        delete storeReq.force;
        delete storeReq.tone;
        last.req = storeReq;
        if (!fellBack && canMimoFallback) {
          const fb = mimoFallbackPayload(base);
          delete fb.force;
          delete fb.tone;
          last.mimoFallback = fb;
        } else {
          last.mimoFallback = null;
        }
        batchResults.push(last);
        if (fellBack) last.fallbackFrom = 'fish';
      } catch (e) {
        failCount++;
        status.innerHTML = '<span style="color:var(--red)">' + esc(e.message) + '</span>';
        if (lines.length === 1) break;
      }
    }

    if (last) {
      $('#synthResult').classList.remove('hidden');
      if (batch) {
        // 批量结果全部列出，默认从第一段开始试听；点任意一段切换播放器。
        renderBatchResults(batchResults, lines.length);
        selectBatchResult(0, true);
      } else {
        renderBatchResults([], 0);
        paintResult(last, true);
      }
    }

    if (lines.length > 1) {
      status.innerHTML = '批量完成：成功 ' + okCount + ' 句' +
        (cacheCount ? '（复用缓存 ' + cacheCount + ' 条）' : '') +
        (failCount ? '，<span style="color:var(--red)">失败 ' + failCount + ' 句</span>' : '');
      toast('已生成 ' + okCount + ' 条音频', okCount ? 'ok' : 'err');
    } else if (okCount) {
      status.textContent = last && last.cached ? '已复用缓存' : '生成完成';
    }

    btn.disabled = false;
    await loadRenders();
  }

  // ================= 音色选择（MiMo / FishAudio 双供应商） =================
  let refAudio = null;
  let refPlaying = null;

  async function loadRefVoices() {
    try {
      const res = await api.get('/api/tts/ref-voices');
      state.refData = res || null;
    } catch (e) {
      state.refData = null;
    }
    renderVoicePicker();
  }

  function currentRefItems() {
    const data = state.refData || {};
    const provider = state.provider;
    const src = provider === 'fish'
      ? ((data.fish && data.fish.items) || [])
      : ((data.mimo && data.mimo.items) || []);
    return src.map(function (v) {
      return Object.assign({}, v, { provider: provider });
    });
  }

  function cloneItems(list) {
    return (list || state.voices).map(function (v) {
      return {
        key: 'clone:' + v.id, kind: 'clone', name: v.name, provider: 'any',
        desc: (v.published ? '官方发布 · ' : '') +
          (v.durationMs ? dur(v.durationMs) + ' · ' : '') + bytes(v.size) +
          ' · 点 ▶ 听样本，点卡片选用',
        sex: '', demoUrl: '/api/tts/voices/' + v.id + '/audio', voiceId: v.id,
        langs: v.langs || [],
        badge: v.published ? '官方' : '', published: !!v.published,
        raw: v
      };
    });
  }

  function allVoiceItems() {
    return currentRefItems().concat(cloneItems());
  }

  function filterVoiceItems(items) {
    const q = state.search.trim().toLowerCase();
    if (!q) return items;
    return items.filter(function (v) {
      return (v.name + ' ' + (v.desc || '')).toLowerCase().indexOf(q) >= 0;
    });
  }

  function groupHeadHTML(g, open) {
    return '<button class="ref-group-head" data-group="' + g.key + '" type="button" aria-expanded="' + open + '">' +
      '<span class="ref-group-caret" aria-hidden="true">▸</span>' +
      '<span class="ref-group-name">' + esc(g.title) + '</span>' +
      '<span class="ref-group-count">' + g.items.length + '</span></button>';
  }

  // 统一音色选择器：MiMo（预置/原创设计）或 FishAudio（预置）+ 我的克隆音色。
  // 大分组可折叠，折叠状态记在本地；搜索时临时全部展开，避免结果藏起来。
  function renderVoicePicker() {
    const grid = $('#refGrid');
    if (!grid) return;
    const isFish = state.provider === 'fish';
    const searching = !!state.search.trim();
    const refs = filterVoiceItems(currentRefItems());
    const official = filterVoiceItems(cloneItems(publicVoices()));
    const myClones = filterVoiceItems(cloneItems(myVoices()));
    let groups;
    if (isFish) {
      groups = [{ key: 'fish', title: 'FishAudio 预置音色', items: refs }];
    } else {
      groups = [
        { key: 'preset', title: '官方预置', items: refs.filter(function (v) { return v.kind === 'preset'; }) },
        { key: 'design', title: '原创设计（网红风格）', items: refs.filter(function (v) { return v.kind === 'design'; }) }
      ];
    }
    if (official.length) groups.push({ key: 'official', title: '官方发布', items: official });
    groups.push({ key: 'clone', title: '我的克隆音色', items: myClones });

    let html = '';
    groups.forEach(function (g) {
      const open = searching || !state.collapsed[g.key];
      if (!g.items.length) {
        // 没有克隆音色时，在目录里留一个明确的入口，而不是让分组直接消失
        if (g.key === 'clone' && !searching) {
          html += '<div class="ref-group">' + groupHeadHTML(g, open) +
            (open ? '<button class="rail-clone-cta" data-open-clone type="button">＋ 上传或录一段，克隆我的声音</button>' : '') +
            '</div>';
        }
        return;
      }
      html += '<div class="ref-group">' + groupHeadHTML(g, open) +
        (open ? '<div class="ref-grid">' + g.items.map(voiceCardHTML).join('') + '</div>' : '') + '</div>';
    });
    if (!html) {
      html = '<div class="rail-empty">' + (searching
        ? '没有找到「' + esc(state.search.trim()) + '」<br>换个关键词试试'
        : '当前供应商暂无可用音色') + '</div>';
    }
    grid.innerHTML = html;
    ensureDefaultVoice();
    if (state.voice) {
      $$('#refGrid .ref-card').forEach(function (c) {
        c.classList.toggle('sel', c.getAttribute('data-key') === state.voice.key);
      });
    }
    updateNowVoice();
    const count = $('#railCount');
    if (count) {
      const n = refs.length + official.length + myClones.length;
      count.textContent = n ? n + ' 个音色' : '';
    }
  }

  function ensureDefaultVoice() {
    // 克隆音色两个供应商通用，切换时保留；预置/设计音色只在对应供应商下有效
    if (state.voice && state.voice.kind === 'clone') return;
    if (state.voice && state.voice.provider === state.provider) return;
    state.voice = null;
    if (state.provider === 'fish') {
      const refs = currentRefItems();
      state.voice = refs[0] || cloneItems()[0] || null;
      return;
    }
    const refs = currentRefItems();
    const def = refs.find(function (v) {
      return v.kind === 'preset' && v.voice === (state.cfg || {}).defaultVoice;
    }) || refs.find(function (v) { return v.kind === 'preset'; });
    state.voice = def || cloneItems()[0] || null;
  }

  function voiceCardHTML(v) {
    const on = !!(state.voice && state.voice.key === v.key);
    const langTags = (v.langs || []).map(function (l) {
      return ' <span class="tag' + (l === 'nan' ? ' tag-lang-nan' : '') + '" title="支持 ' + esc(langLabel(l)) + '">' +
        esc(langLabel(l)) + '</span>';
    }).join('');
    return '<div class="ref-card' + (on ? ' sel' : '') + '" data-key="' + esc(v.key) +
      '" tabindex="0" role="button" aria-pressed="' + (on ? 'true' : 'false') + '" title="点击选用">' +
      '<button class="ref-play" data-key="' + esc(v.key) + '" title="试听" aria-label="试听 ' + esc(v.name) + '">▶</button>' +
      '<div class="ref-main">' +
      '<div class="ref-name">' + esc(v.name) +
      (v.sex ? ' <span class="tag">' + esc(v.sex) + (v.lang ? ' · ' + esc(v.lang.toUpperCase()) : '') + '</span>' : '') +
      langTags +
      (v.badge ? '<span class="tag ' + (v.badge === '原创' ? 'tag-accent' : v.badge === '官方' ? 'tag-official' : '') + '">' + esc(v.badge) + '</span>' : '') + '</div>' +
      '<div class="ref-desc">' + esc(v.desc) + '</div>' +
      '</div></div>';
  }

  function selectVoice(v) {
    state.voice = v;
    $$('#refGrid .ref-card').forEach(function (c) {
      const on = c.getAttribute('data-key') === v.key;
      c.classList.toggle('sel', on);
      c.setAttribute('aria-pressed', on ? 'true' : 'false');
    });
    updateNowVoice();
  }

  function findVoiceByKey(key) {
    return allVoiceItems().find(function (x) { return x.key === key; }) || null;
  }

  function stopVoiceDemo() {
    if (refAudio) {
      refAudio.pause();
      refAudio = null;
    }
    refPlaying = null;
    $$('#refGrid .ref-play').forEach(function (b) {
      b.textContent = '▶';
      b.classList.remove('on');
    });
  }

  async function playVoiceDemo(card, v) {
    const btn = card.querySelector('.ref-play');
    if (refPlaying === v.key && refAudio) {
      refAudio.pause();
      refAudio = null; refPlaying = null;
      btn.textContent = '▶'; btn.classList.remove('on');
      return;
    }
    $$('#refGrid .ref-play').forEach(function (b) { b.textContent = '▶'; b.classList.remove('on'); });
    if (refAudio) { refAudio.pause(); refAudio = null; }
    refPlaying = v.key;
    const url = v.kind === 'clone' ? v.demoUrl
      : '/api/tts/ref-voices/' + encodeURIComponent(v.key) + '/demo' +
        (v.provider === 'fish' && state.fishModel
          ? '?model=' + encodeURIComponent(state.fishModel) : '');
    // 克隆样本是现成音频，立即播放；预置/设计首次播放由服务端现场合成
    if (v.kind !== 'clone') {
      btn.textContent = '…';
      btn.classList.add('on');
    }
    refAudio = new Audio(url);
    refAudio.addEventListener('ended', function () {
      btn.textContent = '▶'; btn.classList.remove('on'); refPlaying = null;
    });
    refAudio.addEventListener('error', function () {
      btn.textContent = '▶'; btn.classList.remove('on'); refPlaying = null;
      const p = (v.provider && v.provider !== 'any') ? v.provider : state.provider;
      const info = ((state.cfg || {}).providers || {})[p] || {};
      toast('试听失败：' + (info.hasKey ? '生成出错，稍后可重试' : '请先在后台配置 ' + providerLabel(p) + ' 密钥'), 'err');
    });
    try {
      await refAudio.play();
      btn.textContent = '⏸';
    } catch (e) {
      btn.textContent = '▶'; btn.classList.remove('on'); refPlaying = null;
    }
  }

  // ================= 记录 =================
  async function loadRenders() {
    try {
      const res = await api.get('/api/tts/renders');
      state.renders = res.items || [];
    } catch (e) {
      state.renders = [];
    }
    const ids = new Set(state.renders.map(function (r) { return r.id; }));
    state.selRenders.forEach(function (id) { if (!ids.has(id)) state.selRenders.delete(id); });
    renderRenders();
  }

  function safeDownloadName(s) {
    return String(s || '').replace(/[\\/:*?"<>|\r\n]+/g, '-').replace(/^[.\s-]+|[.\s-]+$/g, '').slice(0, 80);
  }

  function segmentLabel(idx, total) {
    idx = Number(idx) || 0;
    total = Number(total) || 0;
    return idx > 0 && total > 1 ? '分段(' + idx + '/' + total + ')' : '';
  }

  // 合成记录的名称：分段位置 + 音色 + 模型；正文只作为下方摘要，不塞进文件名。
  function renderDownloadName(r) {
    r = r || {};
    const parts = [];
    if (r.segmentIndex > 0 && r.segmentTotal > 1) {
      parts.push('分段' + r.segmentIndex + '-' + r.segmentTotal);
    }
    [r.voiceName, r.model].forEach(function (x) {
      if (x && String(x).trim()) parts.push(x);
    });
    const d = r.createdAt ? new Date(r.createdAt) : null;
    if (d && !isNaN(d.getTime())) {
      const p = function (n) { return String(n).padStart(2, '0'); };
      parts.push('' + d.getFullYear() + p(d.getMonth() + 1) + p(d.getDate()) +
        '-' + p(d.getHours()) + p(d.getMinutes()));
    }
    return safeDownloadName(parts.length ? parts.join(' - ') : ('tts-' + (r.id || ''))) + '.wav';
  }

  function renderRenders() {
    const box = $('#renderList');
    $('#renderCount').textContent = state.renders.length;
    const summary = $('#renderCountSummary');
    if (summary) summary.textContent = state.renders.length + ' 条记录';
    if (!state.renders.length) {
      box.innerHTML = '<div class="empty" style="padding:36px 20px">还没有生成记录</div>';
    } else {
      box.innerHTML = state.renders.map(function (r) {
        const sel = state.selRenders.has(r.id) ? ' sel' : '';
        const title = r.voiceName || '未命名音色';
        const seg = segmentLabel(r.segmentIndex, r.segmentTotal);
        return '<div class="render-item' + sel + '" data-id="' + r.id + '">' +
          '<input type="checkbox" class="rsel" data-id="' + r.id + '"' + (sel ? ' checked' : '') +
          ' style="accent-color:var(--accent)">' +
          '<div class="render-main">' +
          '<div class="render-title" title="' + esc((seg ? seg + ' · ' : '') + title + (r.model ? ' · ' + r.model : '')) + '">' +
          (seg ? '<span class="tag tag-accent">' + esc(seg) + '</span>' : '') +
          '<span class="txt-nowrap">' + esc(title) + '</span>' +
          (r.model ? '<span class="tag tag-model">' + esc(r.model) + '</span>' : '') +
          (r.enhance ? '<span class="tag tag-ai">AI情感标签</span>' : '') +
          (r.traditional ? '<span class="tag tag-lang-nan">台语化朗读</span>' : '') + '</div>' +
          '<div class="render-text" title="' + esc(r.text || '') + '">' + esc(r.text || '') + '</div>' +
          '</div>' +
          '<audio preload="none" controls src="/api/tts/renders/' + r.id + '/audio"></audio>' +
          '<span class="meta">' + (r.durationMs ? dur(r.durationMs) : '—') + ' · ' + bytes(r.size) + '</span>' +
          '<a class="iconbtn" href="/api/tts/renders/' + r.id + '/audio?download=1" download="' +
          esc(renderDownloadName(r)) + '" title="下载">' + icon('download', 12) + '</a>' +
          '<button class="iconbtn danger" data-act="delrender" data-id="' + r.id + '" title="删除">' + icon('trash', 12) + '</button>' +
          '</div>';
      }).join('');
    }
    updateRenderBar();
  }

  function updateRenderBar() {
    const n = state.selRenders.size;
    $('#renderSelCount').textContent = n ? ('已选 ' + n + ' 条') : '未选择';
    $('#btnDlRenders').disabled = !n;
    $('#btnDelRenders').disabled = !n;
    $('#renderSelAll').checked = state.renders.length > 0 && n === state.renders.length;
  }

  // ================= 供应商切换 =================
  function renderProviderTabs() {
    const box = $('#providerTabs');
    if (!box) return;
    const ps = (state.cfg && state.cfg.providers) || {};
    let enabled = ['mimo', 'fish'].filter(function (p) { return ps[p] && ps[p].enabled; });
    if (!enabled.length) enabled = ['mimo'];
    if (enabled.indexOf(state.provider) < 0) state.provider = enabled[0];
    box.classList.toggle('hidden', enabled.length < 2);
    box.innerHTML = enabled.map(function (p) {
      return '<button data-provider="' + esc(p) + '" class="' + (p === state.provider ? 'on' : '') + '"' +
        (enabled.length === 1 ? ' disabled' : '') + '>' + esc(providerLabel(p)) + '</button>';
    }).join('');
    // 只剩一个供应商时不再占一整行 tab，但要在目录里保留来源提示
    const label = $('#providerLabel');
    if (label) {
      label.classList.toggle('hidden', enabled.length >= 2);
      label.textContent = providerLabel(state.provider) + ' 音色';
    }
  }

  function setupFishModels() {
    const sel = $('#fishModel');
    if (!sel) return;
    const f = (((state.cfg || {}).providers || {}).fish) || {};
    const models = f.models || [];
    // 记住上次选的模型：默认模型可能是付费的，刷新后不该又跳回去。
    let saved = '';
    try { saved = localStorage.getItem('cf.fishModel') || ''; } catch (e) { /* 隐私模式 */ }
    const pick = models.indexOf(saved) >= 0 ? saved : '';
    state.fishModel = pick || f.defaultModel || models[0] || '';
    sel.innerHTML = models.map(function (m) {
      return '<option value="' + esc(m) + '">' + esc(m) + '</option>';
    }).join('');
    if (state.fishModel) sel.value = state.fishModel;
    sel.addEventListener('change', function () {
      state.fishModel = sel.value;
      try { localStorage.setItem('cf.fishModel', sel.value); } catch (e) { /* ignore */ }
    });
  }

  function updateProviderUI() {
    const isFish = state.provider === 'fish';
    $('#fishModelRow').classList.toggle('hidden', !isFish);
    $('#speedOpt').classList.toggle('hidden', !isFish);
    $('#styleField').classList.toggle('hidden', isFish);
    $('#customVoice').classList.toggle('hidden', isFish);
    updateKeyHint();
    updateNowVoice();
  }

  function updateKeyHint() {
    const ps = (state.cfg || {}).providers || {};
    const info = ps[state.provider] || {};
    $('#keyHint').innerHTML = info.hasKey ? ''
      : '<span style="color:var(--red)">后台尚未配置 ' + providerLabel(state.provider) + ' 密钥，生成会失败</span>';
    if ($('#cfgKey')) {
      $('#cfgKey').innerHTML = info.hasKey
        ? '<span style="color:var(--green)">已配置</span>'
        : '<span style="color:var(--red)">未配置</span>';
    }
  }

  function setProvider(p) {
    if (!p || p === state.provider) return;
    stopVoiceDemo();
    state.provider = p;
    // 克隆音色在两个供应商下都能用；预置/设计音色只属于原供应商
    if (state.voice && state.voice.kind !== 'clone') state.voice = null;
    renderProviderTabs();
    updateProviderUI();
    renderVoicePicker();
  }

  // ================= 克隆弹层 =================
  // 弹窗与浏览器历史联动：返回键 / 手机侧滑先关闭弹窗，而不是离开页面
  let dlgHistory = false;
  function pushDlgState() {
    try { history.pushState({ ttsDlg: 1 }, ''); dlgHistory = true; } catch (_) {}
  }
  function popDlgState() {
    if (dlgHistory) { dlgHistory = false; history.back(); }
  }
  window.addEventListener('popstate', function () {
    if (!dlgHistory) return;
    dlgHistory = false;
    closeCloneDialog(true);
    closeDesignDialog(true);
  });

  function cloneDialogEsc(e) {
    if (e.key === 'Escape') closeCloneDialog();
  }

  function openCloneDialog() {
    const dlg = $('#cloneDialog');
    if (!dlg) return;
    cloneLastFocus = document.activeElement;
    if (dlg.classList.contains('hidden')) pushDlgState();
    dlg.classList.remove('hidden');
    document.body.style.overflow = 'hidden';
    document.addEventListener('keydown', cloneDialogEsc);
    requestAnimationFrame(function () {
      const dz = $('#dropzone');
      if (dz) dz.focus();
    });
  }

  function closeCloneDialog(fromPop) {
    const dlg = $('#cloneDialog');
    if (!dlg || dlg.classList.contains('hidden')) return;
    if (fromPop !== true) popDlgState();
    if (recorder && recorder.state === 'recording') stopRec();
    ['#filePlayer', '#recPlayer'].forEach(function (sel) {
      const p = $(sel);
      if (p) p.pause();
    });
    dlg.classList.add('hidden');
    document.body.style.overflow = '';
    document.removeEventListener('keydown', cloneDialogEsc);
    if (cloneLastFocus && cloneLastFocus.focus) cloneLastFocus.focus();
  }

  // ================= 文字设计音色 =================
  function designDialogEsc(e) {
    if (e.key === 'Escape') closeDesignDialog();
  }

  function setDesignStatus(el, text, isErr) {
    const node = $(el);
    if (!node) return;
    node.textContent = text || '';
    node.style.color = isErr ? 'var(--red)' : '';
  }

  function openDesignDialog() {
    const dlg = $('#designDialog');
    if (!dlg) return;
    designLastFocus = document.activeElement;
    // 每次打开从干净状态开始，避免误用已经过期的候选
    designSession = '';
    designCandidates = [];
    designSelected = -1;
    stopDesignAudio();
    setDesignStatus('#designStatus', '');
    setDesignStatus('#designSaveStatus', '');
    $('#designResults').classList.add('hidden');
    if (dlg.classList.contains('hidden')) pushDlgState();
    dlg.classList.remove('hidden');
    document.body.style.overflow = 'hidden';
    document.addEventListener('keydown', designDialogEsc);
    requestAnimationFrame(function () {
      const input = $('#designInstruction');
      if (input) input.focus();
    });
  }

  function closeDesignDialog(fromPop) {
    const dlg = $('#designDialog');
    if (!dlg || dlg.classList.contains('hidden')) return;
    if (fromPop !== true) popDlgState();
    stopDesignAudio();
    dlg.classList.add('hidden');
    document.body.style.overflow = '';
    document.removeEventListener('keydown', designDialogEsc);
    if (designLastFocus && designLastFocus.focus) designLastFocus.focus();
  }

  function stopDesignAudio() {
    if (designAudio) {
      designAudio.pause();
      designAudio = null;
    }
    designPlaying = -1;
    $$('#designCandidates .dc-play').forEach(function (b) {
      b.textContent = '▶ 试听';
      b.classList.remove('on');
    });
  }

  function designDuration(ms) {
    if (!ms) return '';
    return (ms / 1000).toFixed(1) + ' 秒';
  }

  function renderDesignCandidates() {
    const box = $('#designCandidates');
    if (!box) return;
    box.innerHTML = designCandidates.map(function (c, i) {
      const sel = i === designSelected ? ' sel' : '';
      return '<div class="design-candidate' + sel + '" data-index="' + i + '" tabindex="0" role="button"' +
        ' aria-pressed="' + (sel ? 'true' : 'false') + '">' +
        '<div class="dc-top"><span class="dc-no">候选 ' + String(i + 1).padStart(2, '0') + '</span>' +
        '<span class="dc-dur">' + esc(designDuration(c.durationMs)) + '</span></div>' +
        '<button class="dc-play" data-play="' + i + '" type="button">▶ 试听</button>' +
        '<p class="dc-text">' + esc(c.text || '') + '</p>' +
        '</div>';
    }).join('');
    const save = $('#btnDesignSave');
    if (save) save.disabled = designSelected < 0 || !designSession;
  }

  function selectDesignCandidate(i) {
    if (!designCandidates[i]) return;
    designSelected = i;
    $$('#designCandidates .design-candidate').forEach(function (card) {
      const on = Number(card.getAttribute('data-index')) === i;
      card.classList.toggle('sel', on);
      card.setAttribute('aria-pressed', on ? 'true' : 'false');
    });
    const save = $('#btnDesignSave');
    if (save) save.disabled = !designSession;
  }

  async function playDesignCandidate(i) {
    const c = designCandidates[i];
    if (!c) return;
    if (designPlaying === i && designAudio) {
      stopDesignAudio();
      return;
    }
    stopDesignAudio();
    designPlaying = i;
    designAudio = new Audio(c.url);
    const btn = $('#designCandidates .dc-play[data-play="' + i + '"]');
    if (btn) btn.textContent = '…';
    designAudio.addEventListener('ended', function () {
      designPlaying = -1;
      designAudio = null;
      if (btn) { btn.textContent = '▶ 试听'; btn.classList.remove('on'); }
    });
    designAudio.addEventListener('error', function () {
      stopDesignAudio();
      setDesignStatus('#designSaveStatus', '试听失败，可能已过期，请重新生成', true);
    });
    try {
      await designAudio.play();
      if (btn) { btn.textContent = '⏸ 暂停'; btn.classList.add('on'); }
    } catch (e) {
      stopDesignAudio();
    }
  }

  async function generateDesignCandidates() {
    const instruction = $('#designInstruction').value.trim();
    if (instruction.length < 2) {
      toast('先用一句话描述想要的音色', 'err');
      $('#designInstruction').focus();
      return;
    }
    const btn = $('#btnDesignGenerate');
    const old = btn.textContent;
    btn.disabled = true;
    btn.innerHTML = '<span class="spinner"></span> 生成中';
    setDesignStatus('#designStatus', '正在生成候选声音，通常需要几十秒…');
    setDesignStatus('#designSaveStatus', '');
    designSession = '';
    designCandidates = [];
    designSelected = -1;
    stopDesignAudio();
    $('#designResults').classList.add('hidden');

    const payload = {
      instruction: instruction,
      referenceText: $('#designReference').value.trim(),
      language: $('#designLanguage').value,
      n: Number($('#designCount').value) || 2,
      speed: Number($('#designSpeed').value) || 1
    };
    const seedRaw = $('#designSeed').value.trim();
    if (seedRaw) {
      const seed = Number(seedRaw);
      if (!Number.isFinite(seed)) {
        btn.disabled = false;
        btn.textContent = old;
        setDesignStatus('#designStatus', '随机种子需要是数字', true);
        return;
      }
      payload.seed = Math.trunc(seed);
    }

    try {
      const res = await api.post('/api/tts/voice-design', payload);
      designSession = res.session || '';
      designCandidates = res.candidates || [];
      if (!designSession || !designCandidates.length) throw new Error('没有生成可用的候选声音');
      designSelected = 0;
      if (!$('#designName').value.trim()) $('#designName').value = defaultDesignName();
      renderDesignCandidates();
      $('#designResults').classList.remove('hidden');
      const via = res.provider === 'mimo' ? '（FishAudio 暂不可用，已由 MiMo 生成）' : '';
      setDesignStatus('#designStatus', '已生成 ' + designCandidates.length + ' 个候选' + via + '，试听后再保存');
      const modalBody = document.querySelector('#designDialog .modal-body');
      const results = $('#designResults');
      if (modalBody && results) {
        modalBody.scrollTo({ top: results.offsetTop - 12, behavior: 'smooth' });
      }
    } catch (e) {
      setDesignStatus('#designStatus', e.message || '生成失败，请稍后重试', true);
    } finally {
      btn.disabled = false;
      btn.textContent = old;
    }
  }

  function defaultDesignName() {
    const d = new Date();
    const p = function (n) { return String(n).padStart(2, '0'); };
    return '设计音色 ' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes());
  }

  async function saveDesignVoice() {
    if (!designSession || designSelected < 0) return;
    const btn = $('#btnDesignSave');
    const old = btn.textContent;
    btn.disabled = true;
    btn.innerHTML = '<span class="spinner"></span> 保存中';
    setDesignStatus('#designSaveStatus', '正在保存为我的音色…');
    try {
      const res = await api.post('/api/tts/voice-design/commit', {
        session: designSession,
        index: designSelected,
        name: $('#designName').value.trim()
      });
      const created = res && res.voice;
      toast('设计音色已保存，并切换到这个声音', 'ok');
      closeDesignDialog();
      await loadVoices();
      if (created) {
        const item = cloneItems().find(function (x) { return x.voiceId === created.id; });
        if (item) selectVoice(item);
      }
    } catch (e) {
      setDesignStatus('#designSaveStatus', e.message || '保存失败', true);
      btn.disabled = false;
      btn.textContent = old;
    }
  }

  // ================= 资料库 =================
  function showLibraryTab(tab) {
    const voices = tab !== 'renders';
    $$('#libraryTabs button').forEach(function (b) {
      b.classList.toggle('on', b.getAttribute('data-lib') === (voices ? 'voices' : 'renders'));
    });
    $('#libPaneVoices').classList.toggle('hidden', !voices);
    $('#libPaneRenders').classList.toggle('hidden', voices);
    $('#btnRefreshVoices').classList.toggle('hidden', !voices);
    $('#btnRefreshRenders').classList.toggle('hidden', voices);
  }

  function openLibrary() {
    const lib = $('#libraryPanel');
    if (!lib) return;
    lib.open = true;
    showLibraryTab('voices');
    const reduce = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    lib.scrollIntoView({ behavior: reduce ? 'auto' : 'smooth', block: 'start' });
  }

  // ================= 交互绑定 =================
  function bind() {
    // 供应商切换
    $('#providerTabs').addEventListener('click', function (e) {
      const b = e.target.closest('button[data-provider]');
      if (!b) return;
      setProvider(b.getAttribute('data-provider'));
    });

    // 目录搜索
    const search = $('#voiceSearch');
    if (search) {
      search.addEventListener('input', function () {
        state.search = search.value;
        stopVoiceDemo();
        renderVoicePicker();
      });
    }

    // 克隆弹层
    const openClone = $('#btnOpenClone');
    if (openClone) openClone.addEventListener('click', openCloneDialog);
    const closeClone = $('#btnCloneClose');
    if (closeClone) closeClone.addEventListener('click', closeCloneDialog);
    const cancelClone = $('#btnCloneCancel');
    if (cancelClone) cancelClone.addEventListener('click', closeCloneDialog);
    const cloneMask = $('#cloneDialog');
    if (cloneMask) {
      cloneMask.addEventListener('mousedown', function (e) {
        if (e.target === cloneMask) closeCloneDialog();
      });
    }

    // 文字设计音色弹层
    const openDesign = $('#btnOpenDesign');
    if (openDesign) openDesign.addEventListener('click', openDesignDialog);
    const closeDesign = $('#btnDesignClose');
    if (closeDesign) closeDesign.addEventListener('click', closeDesignDialog);
    const designMask = $('#designDialog');
    if (designMask) {
      designMask.addEventListener('mousedown', function (e) {
        if (e.target === designMask) closeDesignDialog();
      });
    }
    const designExamples = $('#designExamples');
    if (designExamples) {
      designExamples.addEventListener('click', function (e) {
        const b = e.target.closest('[data-design-example]');
        if (!b) return;
        const input = $('#designInstruction');
        input.value = b.getAttribute('data-design-example') || '';
        input.focus();
      });
    }
    const designInstruction = $('#designInstruction');
    if (designInstruction) {
      designInstruction.addEventListener('keydown', function (e) {
        if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
          e.preventDefault();
          generateDesignCandidates();
        }
      });
    }
    const btnDesignGenerate = $('#btnDesignGenerate');
    if (btnDesignGenerate) btnDesignGenerate.addEventListener('click', generateDesignCandidates);
    const btnDesignRegen = $('#btnDesignRegen');
    if (btnDesignRegen) btnDesignRegen.addEventListener('click', generateDesignCandidates);
    const btnDesignSave = $('#btnDesignSave');
    if (btnDesignSave) btnDesignSave.addEventListener('click', saveDesignVoice);
    const designCandidatesBox = $('#designCandidates');
    if (designCandidatesBox) {
      designCandidatesBox.addEventListener('click', function (e) {
        const play = e.target.closest('[data-play]');
        if (play) {
          e.stopPropagation();
          playDesignCandidate(Number(play.getAttribute('data-play')));
          return;
        }
        const card = e.target.closest('.design-candidate');
        if (card) selectDesignCandidate(Number(card.getAttribute('data-index')));
      });
      designCandidatesBox.addEventListener('keydown', function (e) {
        if (e.key !== 'Enter' && e.key !== ' ') return;
        const card = e.target.closest('.design-candidate');
        if (!card || e.target.closest('[data-play]')) return;
        e.preventDefault();
        selectDesignCandidate(Number(card.getAttribute('data-index')));
      });
    }

    // 资料库
    const libTabs = $('#libraryTabs');
    if (libTabs) {
      libTabs.addEventListener('click', function (e) {
        const b = e.target.closest('button[data-lib]');
        if (b) showLibraryTab(b.getAttribute('data-lib'));
      });
    }
    const openLib = $('#btnOpenLibrary');
    if (openLib) openLib.addEventListener('click', openLibrary);
    const changeVoice = $('#btnChangeVoice');
    if (changeVoice) {
      changeVoice.addEventListener('click', function () {
        const rail = document.querySelector('.studio-rail');
        if (rail) {
          const reduce = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
          rail.scrollIntoView({ behavior: reduce ? 'auto' : 'smooth', block: 'nearest' });
        }
        if (search) search.focus();
      });
    }

    // 采集方式切换
    $('#srcTabs').addEventListener('click', function (e) {
      const b = e.target.closest('button[data-src]');
      if (!b) return;
      state.src = b.getAttribute('data-src');
      $$('#srcTabs button').forEach(function (x) { x.classList.remove('on'); });
      b.classList.add('on');
      $('#paneUpload').classList.toggle('hidden', state.src !== 'upload');
      $('#paneRecord').classList.toggle('hidden', state.src !== 'record');
      if (state.src !== 'record' && recorder && recorder.state === 'recording') stopRec();
    });

    // 上传
    const dz = $('#dropzone');
    dz.addEventListener('click', function () { $('#fileInput').click(); });
    dz.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        $('#fileInput').click();
      }
    });
    dz.addEventListener('dragover', function (e) { e.preventDefault(); dz.classList.add('drag'); });
    dz.addEventListener('dragleave', function () { dz.classList.remove('drag'); });
    dz.addEventListener('drop', function (e) {
      e.preventDefault();
      dz.classList.remove('drag');
      if (e.dataTransfer.files.length) handleFile(e.dataTransfer.files[0]);
    });
    $('#fileInput').addEventListener('change', function (e) {
      if (e.target.files.length) handleFile(e.target.files[0]);
    });

    // 音视频转文字：直接填进合成文本
    const asrBtn = $('#btnAsr');
    if (asrBtn) asrBtn.addEventListener('click', function () { $('#asrFile').click(); });
    const asrInput = $('#asrFile');
    if (asrInput) asrInput.addEventListener('change', function (e) {
      const f = e.target.files && e.target.files[0];
      e.target.value = '';
      if (f) transcribeFile(f);
    });
    $('#fileClear').addEventListener('click', function (e) {
      e.stopPropagation();
      resetPending();
    });

    // 录音
    $('#recBtn').addEventListener('click', function () {
      if (recorder && recorder.state === 'recording') stopRec();
      else startRec();
    });

    $('#btnSaveVoice').addEventListener('click', saveVoice);

    // 音色库
    $('#voiceGrid').addEventListener('change', function (e) {
      if (!e.target.classList.contains('vsel')) return;
      const id = Number(e.target.getAttribute('data-id'));
      if (e.target.checked) state.selVoices.add(id); else state.selVoices.delete(id);
      const card = e.target.closest('.voice-item');
      if (card) card.classList.toggle('sel', e.target.checked);
      updateVoiceBar();
    });
    $('#voiceGrid').addEventListener('click', async function (e) {
      const b = e.target.closest('[data-act]');
      if (!b) return;
      const id = Number(b.getAttribute('data-id'));
      const act = b.getAttribute('data-act');
      if (act === 'del') {
        if (!confirm('确定删除这个音色？')) return;
        try {
          await api.post('/api/tts/voices/delete', { ids: [id] });
          state.selVoices.delete(id);
          if (renamingVoice === id) {
            renamingVoice = 0;
            renameSaving = 0;
            voiceRenameDraft = '';
          }
          toast('已删除', 'ok');
          await loadVoices();
        } catch (err) { toast(err.message, 'err'); }
      } else if (act === 'rename') {
        startVoiceRename(id);
      } else if (act === 'saverename') {
        saveVoiceRename(id);
      } else if (act === 'cancelrename') {
        cancelVoiceRename(id);
      } else if (act === 'langs') {
        const v = state.voices.find(function (x) { return x.id === id; });
        if (!v) return;
        const cur = new Set(v.langs || []);
        const list = [['zh', '中文'], ['zh-TW', '繁體'], ['nan', '闽南语'], ['yue', '粤语'], ['en', 'English'], ['ja', '日本語']];
        const msg = list.map(function (x) {
          return (cur.has(x[0]) ? '●' : '○') + ' ' + x[1] + '（' + x[0] + '）';
        }).join('\n') + '\n\n输入要支持的语言代码，逗号分隔（例如 nan,zh）。输入 0 清空。';
        const input = prompt(msg, (v.langs || []).join(','));
        if (input === null) return;
        const langs = input.trim() === '0'
          ? []
          : input.split(',').map(function (s) { return s.trim(); }).filter(Boolean);
        try {
          await api.patch('/api/tts/voices/' + id + '/langs', { langs: langs });
          await loadVoices();
          renderVoicePicker();
          toast(langs.length ? '语言标签已更新：' + langs.join('、') : '已清空语言标签', 'ok');
        } catch (err) { toast(err.message, 'err'); }
      }
    });
    // 音色名称行内编辑：输入保留草稿，Enter 保存，Esc 取消
    $('#voiceGrid').addEventListener('input', function (e) {
      if (!e.target.classList.contains('voice-name-input')) return;
      voiceRenameDraft = e.target.value;
    });
    $('#voiceGrid').addEventListener('keydown', function (e) {
      const input = e.target.closest('.voice-name-input');
      if (!input || e.isComposing) return;
      const id = Number(input.getAttribute('data-id'));
      if (e.key === 'Enter') {
        e.preventDefault();
        saveVoiceRename(id);
      } else if (e.key === 'Escape') {
        e.preventDefault();
        cancelVoiceRename(id);
      }
    });
    $('#voiceSelAll').addEventListener('change', function (e) {
      state.selVoices.clear();
      if (e.target.checked) myVoices().forEach(function (v) { state.selVoices.add(v.id); });
      renderVoices();
    });
    $('#btnDlVoices').addEventListener('click', function () {
      if (!state.selVoices.size) return;
      location.href = '/api/tts/voices/download?ids=' + Array.from(state.selVoices).join(',');
      toast('正在打包下载 ' + state.selVoices.size + ' 个音色', 'ok');
    });
    $('#btnDelVoices').addEventListener('click', async function () {
      const n = state.selVoices.size;
      if (!n) return;
      if (!confirm('确定删除选中的 ' + n + ' 个音色？此操作不可恢复。')) return;
      try {
        await api.post('/api/tts/voices/delete', { ids: Array.from(state.selVoices) });
        state.selVoices.clear();
        toast('已删除 ' + n + ' 个音色', 'ok');
        await loadVoices();
      } catch (e) { toast(e.message, 'err'); }
    });
    $('#btnClearVoices').addEventListener('click', async function () {
      const mine = myVoices();
      if (!mine.length) { toast('音色库已经是空的'); return; }
      if (!confirm('确定清空你的 ' + mine.length + ' 个音色？官方发布的音色不会被删除。此操作不可恢复。')) return;
      try {
        const res = await api.post('/api/tts/voices/clear', {});
        state.selVoices.clear();
        toast('已清空 ' + res.deleted + ' 个音色', 'ok');
        await loadVoices();
      } catch (e) { toast(e.message, 'err'); }
    });
    $('#btnRefreshVoices').addEventListener('click', loadVoices);

    // 刷新预置音色与克隆音色：后台改完预置后不用整页刷新
    const btnRefreshRefs = $('#btnRefreshRefs');
    if (btnRefreshRefs) {
      btnRefreshRefs.innerHTML = icon('refresh', 14);
      btnRefreshRefs.addEventListener('click', async function () {
        btnRefreshRefs.disabled = true;
        await Promise.all([loadRefVoices(), loadVoices()]);
        renderVoicePicker();
        btnRefreshRefs.disabled = false;
        toast('音色列表已刷新', 'ok');
      });
    }

    // 音色选择：卡片点击（事件委托绑在静态容器上）
    $('#refGroups').addEventListener('click', function (e) {
      if (e.target.closest('[data-open-clone]')) { openCloneDialog(); return; }
      const head = e.target.closest('[data-group]');
      if (head) {
        if (state.search.trim()) return;
        const key = head.getAttribute('data-group');
        state.collapsed[key] = !state.collapsed[key];
        saveCollapsedGroups();
        renderVoicePicker();
        return;
      }
      const play = e.target.closest('.ref-play');
      const card = e.target.closest('.ref-card');
      if (!card) return;
      const v = findVoiceByKey(card.getAttribute('data-key'));
      if (!v) return;
      if (play) { playVoiceDemo(card, v); return; }
      selectVoice(v);
    });
    $('#refGroups').addEventListener('keydown', function (e) {
      if (e.key !== 'Enter' && e.key !== ' ') return;
      if (e.target.closest('.ref-play') || e.target.closest('[data-open-clone]')) return;
      const card = e.target.closest('.ref-card');
      if (!card) return;
      e.preventDefault();
      const v = findVoiceByKey(card.getAttribute('data-key'));
      if (v) selectVoice(v);
    });

    // 自定义音色描述
    $('#btnUseCustom').addEventListener('click', function () {
      const d = $('#designHint').value.trim();
      if (!d) { toast('请先填写音色描述', 'err'); return; }
      state.voice = { key: 'custom', kind: 'design', provider: 'mimo', name: '自定义描述', desc: d, hint: d };
      $$('#refGrid .ref-card').forEach(function (c) { c.classList.remove('sel'); });
      updateNowVoice();
      toast('已选用自定义描述，输入文本即可生成', 'ok');
    });

    // 字数
    $('#ttsText').addEventListener('input', function () {
      const n = $('#ttsText').value.length;
      const max = state.cfg.maxChars || 2000;
      const el = $('#charCount');
      el.textContent = n + ' / ' + max;
      el.style.color = n > max ? 'var(--red)' : 'var(--text-3)';
      renderToneSheet();
    });
    $('#batchMode').addEventListener('change', function (e) {
      $('#batchHint').textContent = e.target.checked
        ? '每一行单独生成一个音频，适合批量配音'
        : '长文本会自动按标点分段合成后拼接';
      renderToneSheet();
    });
    // 逐句语气：输入时只更新本行状态，不重绘，避免光标跳动。
    const toneRowsEl = $('#toneRows');
    if (toneRowsEl) {
      toneRowsEl.addEventListener('input', function (e) {
        const input = e.target.closest('.tone-input');
        if (!input) return;
        const rowEl = input.closest('.tone-row');
        const i = Number(rowEl.getAttribute('data-i'));
        if (state.toneRows[i]) state.toneRows[i].tone = input.value;
        rowEl.classList.toggle('filled', !!input.value.trim());
        updateToneSummary();
      });
    }
    const btnClearTones = $('#btnClearTones');
    if (btnClearTones) {
      btnClearTones.addEventListener('click', function () {
        (state.toneRows || []).forEach(function (r) { r.tone = ''; });
        renderToneSheet();
        const first = $('#toneRows').querySelector('.tone-input');
        if (first) first.focus();
      });
    }
    // 批量生成结果：点任意一段切换试听；行内改语气或强制重生成。
    const segList = $('#segList');
    if (segList) {
      segList.addEventListener('click', function (e) {
        const b = e.target.closest('[data-act]');
        if (!b || b.disabled) return;
        const i = Number(b.getAttribute('data-i'));
        const act = b.getAttribute('data-act');
        if (act === 'playseg') {
          selectBatchResult(i, true);
        } else if (act === 'edittone') {
          openSegTone(i);
        } else if (act === 'canceltone') {
          cancelSegTone(i);
        } else if (act === 'regenseg') {
          forceRegenerateSegment(i);
        } else if (act === 'savetone') {
          const input = segList.querySelector('.seg-edit[data-i="' + i + '"] .seg-tone-input');
          saveSegTone(i, input ? input.value : '');
        }
      });
      segList.addEventListener('keydown', function (e) {
        const input = e.target.closest('.seg-tone-input');
        if (!input) return;
        const i = Number(input.getAttribute('data-i'));
        if (e.key === 'Enter') {
          e.preventDefault();
          saveSegTone(i, input.value);
        } else if (e.key === 'Escape') {
          e.preventDefault();
          cancelSegTone(i);
        }
      });
    }
    $('#enhanceMode').addEventListener('change', function (e) {
      state.enhanceOn = !!e.target.checked;
    });
    const forceMode = $('#forceMode');
    if (forceMode) {
      forceMode.addEventListener('change', function (e) {
        state.forceOn = !!e.target.checked;
      });
    }
    const tradMode = $('#tradMode');
    if (tradMode) {
      tradMode.addEventListener('change', function (e) {
        state.traditional = !!e.target.checked;
      });
    }
    const btnTradCopy = $('#btnTradCopy');
    if (btnTradCopy) {
      btnTradCopy.addEventListener('click', function () {
        const t = $('#tradFinalBody').textContent;
        if (!t) return;
        navigator.clipboard.writeText(t).then(function () {
          toast('繁体文本已复制', 'ok');
        }, function () {
          toast('复制失败，请手动选择复制', 'err');
        });
      });
    }

    const speedRange = $('#speedRange');
    if (speedRange) {
      const syncSpeed = function () {
        const v = parseFloat(speedRange.value) || 1;
        state.speed = v;
        const label = v.toFixed(2).replace(/0$/, '');
        $('#speedVal').textContent = label + '×';
      };
      speedRange.addEventListener('input', syncSpeed);
      syncSpeed();
    }

    $('#btnSynth').addEventListener('click', synthesize);
    $('#btnRefreshRenders').addEventListener('click', loadRenders);

    // 记录
    $('#renderList').addEventListener('change', function (e) {
      if (!e.target.classList.contains('rsel')) return;
      const id = Number(e.target.getAttribute('data-id'));
      if (e.target.checked) state.selRenders.add(id); else state.selRenders.delete(id);
      const row = e.target.closest('.render-item');
      if (row) row.classList.toggle('sel', e.target.checked);
      updateRenderBar();
    });
    $('#renderList').addEventListener('click', async function (e) {
      const b = e.target.closest('[data-act="delrender"]');
      if (!b) return;
      const id = Number(b.getAttribute('data-id'));
      try {
        await api.post('/api/tts/renders/delete', { ids: [id] });
        state.selRenders.delete(id);
        await loadRenders();
      } catch (err) { toast(err.message, 'err'); }
    });
    $('#renderSelAll').addEventListener('change', function (e) {
      state.selRenders.clear();
      if (e.target.checked) state.renders.forEach(function (r) { state.selRenders.add(r.id); });
      renderRenders();
    });
    $('#btnDlRenders').addEventListener('click', function () {
      if (!state.selRenders.size) return;
      location.href = '/api/tts/renders/download?ids=' + Array.from(state.selRenders).join(',');
      toast('正在打包下载 ' + state.selRenders.size + ' 条音频', 'ok');
    });
    $('#btnDelRenders').addEventListener('click', async function () {
      const n = state.selRenders.size;
      if (!n) return;
      if (!confirm('确定删除选中的 ' + n + ' 条记录？')) return;
      try {
        await api.post('/api/tts/renders/delete', { ids: Array.from(state.selRenders) });
        state.selRenders.clear();
        toast('已删除 ' + n + ' 条', 'ok');
        await loadRenders();
      } catch (e) { toast(e.message, 'err'); }
    });
    $('#btnClearRenders').addEventListener('click', async function () {
      if (!state.renders.length) { toast('记录已经是空的'); return; }
      if (!confirm('确定清空全部 ' + state.renders.length + ' 条合成记录？此操作不可恢复。')) return;
      try {
        const res = await api.post('/api/tts/renders/clear', {});
        state.selRenders.clear();
        toast('已清空 ' + res.deleted + ' 条记录', 'ok');
        await loadRenders();
      } catch (e) { toast(e.message, 'err'); }
    });
  }

  // ================= 启动 =================
  async function boot() {
    let bootData;
    try {
      bootData = await api.get('/api/public/bootstrap');
    } catch (e) {
      document.body.innerHTML = '<div style="padding:80px;text-align:center;color:#9aa2ad">无法连接服务</div>';
      return;
    }
    renderHeader($('#header'), bootData.site, 'tts', bootData.me);
    renderFooter($('#footer'), bootData.site);
    renderAds(bootData.ads);

    let cfg;
    try {
      cfg = await api.get('/api/tts/config');
    } catch (e) {
      $('#limitHint').textContent = '音色工坊不可用';
      return;
    }
    state.cfg = cfg;

    const anyProvider = !cfg.providers || ['mimo', 'fish'].some(function (p) {
      return cfg.providers[p] && cfg.providers[p].enabled;
    });
    if (!cfg.enabled || !anyProvider) {
      document.querySelector('.tts-shell').innerHTML =
        '<div class="panel" style="padding:60px;text-align:center;grid-column:1/-1">' +
        '<h2 style="font-size:20px;margin-bottom:10px">音色工坊已关闭</h2>' +
        '<p style="color:var(--text-3);font-size:14px">管理员暂未开放音色服务。</p></div>';
      return;
    }

    // 文字设计入口：FishAudio 或 MiMo 任一可用即可（Fish 失败/未配置时由 MiMo 兜底）
    const fishCfg = (cfg.providers && cfg.providers.fish) || {};
    const mimoCfg = (cfg.providers && cfg.providers.mimo) || {};
    const fishReady = fishCfg.enabled && fishCfg.hasKey;
    const mimoReady = mimoCfg.enabled && mimoCfg.hasKey;
    const designBtn = $('#btnOpenDesign');
    if (designBtn) designBtn.classList.toggle('hidden', !(fishReady || mimoReady));

    // 供应商：默认进入 MiMo；后台单独关闭某个供应商时自动落到仍可用的那个
    if (!cfg.providers) {
      cfg.providers = {
        mimo: { enabled: true, hasKey: !!cfg.hasKey },
        fish: { enabled: false }
      };
    }
    let provider = cfg.provider || 'mimo';
    if (!cfg.providers[provider] || !cfg.providers[provider].enabled) {
      provider = ['mimo', 'fish'].find(function (p) {
        return cfg.providers[p] && cfg.providers[p].enabled;
      }) || 'mimo';
    }
    state.provider = provider;
    setupFishModels();
    renderProviderTabs();
    updateProviderUI();

    $('#limitHint').textContent = '样本 ≤ ' + cfg.maxUploadMb + ' MB · 视频 ≤ ' + (cfg.maxVideoMb || 50) + ' MB';
    $('#dzHint').textContent = '支持 WAV / MP3 / M4A 与常见视频；音频 ≤ ' + cfg.maxUploadMb + ' MB，视频 ≤ ' + (cfg.maxVideoMb || 50) + ' MB';
    $('#charCount').textContent = '0 / ' + (cfg.maxChars || 2000);
    const asr = cfg.asr || {};
    const asrBtn = $('#btnAsr');
    if (asrBtn) {
      if (!asr.provider) {
        asrBtn.classList.add('hidden');
      } else {
        asrBtn.title = asr.provider === 'fish'
          ? '支持音频 / 视频，整段转写后填入合成文本'
          : '支持 WAV / MP3，单次最长 ' + (asr.mimoMaxSec || 120) + ' 秒';
        const hint = $('#asrStatus');
        if (hint) hint.textContent = asr.provider === 'fish' ? '支持音频 / 视频' : '支持 WAV / MP3';
      }
    }
    showLibraryTab('voices');

    // 预置音色下拉由参考音色目录填充（MiMo 预置/原创设计、FishAudio 预置两组）
    loadRefVoices();

    // 风格
    const chips = $('#styleChips');
    chips.innerHTML = (cfg.styles || []).map(function (s, i) {
      return '<button data-prompt="' + esc(s.prompt) + '" class="' + (i === 0 ? 'on' : '') + '">' + esc(s.name) + '</button>';
    }).join('');
    chips.addEventListener('click', function (e) {
      const b = e.target.closest('button');
      if (!b) return;
      $$('#styleChips button').forEach(function (x) { x.classList.remove('on'); });
      b.classList.add('on');
      state.style = b.getAttribute('data-prompt') || '';
    });
    state.style = '';

    $('#dzIcon').innerHTML = icon('upload', 26);

    bind();
    await loadVoices();
    await loadRenders();
  }

  document.addEventListener('DOMContentLoaded', boot);
})();
