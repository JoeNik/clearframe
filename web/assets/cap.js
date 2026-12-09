/* 能力页：通用参数表单 + 音乐能力专用工作台与结果展示 */
(function () {
  'use strict';
  const { $, $$, icon, esc, api, renderHeader, renderFooter, renderAds, toast,
    copy, bytes, highlightJSON } = window.UI;

  let IT = null;      // 接口详情
  let BUSY = false;
  const slug = (location.pathname.split('/').filter(Boolean).pop() || '').replace(/[?#].*$/, '');

  const ICON_OF = {
    dyjx: 'video', svparse: 'grid', wxsph: 'video', zjyh: 'video',
    jimeng: 'video', doubao: 'video', ksjx: 'video', bilibili: 'video',
    dydj: 'play', dytj: 'gauge', bbhj: 'users', dola: 'video',
    pipigx: 'video', domailcx: 'link', dyzz: 'users'
  };

  // 上游访问密钥由服务端注入，前台不展示
  function visibleParams() {
    return (IT.params || []).filter(function (p) {
      return !(p.name === 'key' && /密钥|access key/i.test(p.desc || ''));
    });
  }

  function renderForm() {
    const form = $('#capForm');
    const ps = visibleParams();
    if (!ps.length) {
      form.innerHTML = '<div class="cap-noparam">' + icon('check', 16) +
        ' 这项能力不需要任何参数，直接点「开始执行」即可。</div>';
      return;
    }
    form.innerHTML = ps.map(function (p, i) {
      const id = 'p_' + p.name;
      const isURL = p.name === 'url';
      const placeholder = isURL ? '粘贴作品链接或分享文案' : (p.default || (p.type === 'int' ? '数字' : '请输入'));
      const prefill = !isURL && i === 0 && p.default ? esc(p.default) : '';
      return '<div class="field">' +
        '<label for="' + id + '">' + esc(p.name) +
          (p.required ? '<span class="req">*</span>' : '<span class="opt">选填</span>') +
        '</label>' +
        '<input class="input" id="' + id + '" data-param="' + esc(p.name) + '" ' +
          'data-required="' + (p.required ? '1' : '0') + '" ' +
          'placeholder="' + esc(placeholder) + '" ' +
          (p.type === 'int' ? 'inputmode="numeric" ' : '') +
          'value="' + prefill + '">' +
        (p.desc ? '<div class="pdef">' + esc(p.desc) + '</div>' : '') +
      '</div>';
    }).join('');
  }

  function collect() {
    const out = {};
    const ps = visibleParams();
    for (const p of ps) {
      const el = document.querySelector('[data-param="' + p.name + '"]');
      const v = el ? el.value.trim() : '';
      if (!v) {
        if (p.required) { el.focus(); toast('请填写「' + p.name + '」'); return null; }
        continue;
      }
      out[p.name] = v;
    }
    if (!Object.keys(out).length) {
      const optional = ps.filter(function (p) { return p.default && p.name !== 'url'; })[0];
      if (optional) {
        const el = document.querySelector('[data-param="' + optional.name + '"]');
        if (el) el.value = optional.default;
        out[optional.name] = optional.default;
      } else {
        toast('至少填写一个参数');
        return null;
      }
    }
    return out;
  }

  async function run() {
    if (BUSY || !IT) return;
    const vals = collect();
    if (!vals) return;

    const btn = $('#capRun');
    const st = $('#capStatus');
    const wrap = $('#capResult');
    BUSY = true;
    btn.disabled = true;
    btn.textContent = '执行中…';
    wrap.innerHTML = '';
    st.innerHTML = '<div class="parse-loading"><span class="spinner"></span><span>正在执行…</span></div>';

    const isPost = (IT.method || 'GET').toUpperCase() === 'POST';
    const url = isPost ? '/v1/' + IT.slug : '/v1/' + IT.slug + '?' + new URLSearchParams(vals).toString();

    try {
      const r = await fetch(url, {
        method: isPost ? 'POST' : 'GET',
        headers: isPost
          ? { 'Content-Type': 'application/json', 'Accept': 'application/json' }
          : { 'Accept': 'application/json' },
        body: isPost ? JSON.stringify(vals) : undefined
      });
      const text = await r.text();
      let data = null;
      try { data = JSON.parse(text); } catch (e) { /* 非 JSON */ }

      const rem = r.headers.get('X-Guest-Remaining');
      if (rem !== null) renderQuota(rem);

      const pickMsg = function () {
        if (!data) return '';
        if (typeof data.error === 'string' && data.error) return data.error;
        if (data.error && typeof data.error === 'object') return data.error.message || data.error.code || '';
        return data.message || data.msg || '';
      };

      if (!r.ok) { fail(pickMsg() || ('接口返回 HTTP ' + r.status), r.status); return; }
      if (data && typeof data.code !== 'undefined' && Number(data.code) !== 200) {
        fail(pickMsg() || '执行失败', data.code); return;
      }
      const payload = data && typeof data.data !== 'undefined' ? data.data : data;
      if (payload == null || (Array.isArray(payload) && !payload.length) || payload === '') {
        fail('没有返回内容，可能是参数不匹配或数据不存在', 200); return;
      }
      st.innerHTML = '';
      window.RENDER.show(wrap, Array.isArray(payload) ? payload[0] : payload, {
        sourceLabel: IT.name + ' · 执行完成'
      });
      wrap.scrollIntoView({ behavior: 'smooth', block: 'start' });
    } catch (e) {
      fail('网络异常：' + e.message, 0);
    } finally {
      BUSY = false;
      btn.disabled = false;
      btn.textContent = '开始执行';
    }
  }

  function fail(msg, code) {
    $('#capStatus').innerHTML = '';
    const rate = Number(code) === 429 || /频繁|限流|稍后/.test(String(msg));
    $('#capResult').innerHTML =
      '<div class="result-card err"><div class="err-ico">' + icon('alert', 22) + '</div>' +
      '<div><div class="err-title">' + (rate ? '上游临时限流' : '执行失败') + '</div>' +
      '<div class="err-msg">' + esc(msg) + '</div>' +
      '<div class="err-hint">' + (rate
        ? '等 1 分钟左右再点一次「开始执行」即可，不用改参数；刚查过的内容 60 秒内会直接命中缓存。'
        : (code ? '状态码 ' + esc(String(code)) + '　' : '') + '换个参数试试，或稍后重试。') +
      '</div></div></div>';
  }

  function renderQuota(rem) {
    const el = $('#capQuota');
    if (!el) return;
    const n = Number(rem);
    if (isNaN(n)) return;
    el.innerHTML = n > 0 ? '今日剩余 <b>' + n + '</b> 次' : '今日次数已用完';
  }

  function renderDesc() {
    const box = $('#capDesc');
    const raw = (IT.description || '').trim();
    if (!raw) { box.innerHTML = '<p class="muted">暂无详细说明。</p>'; return; }
    box.innerHTML = raw.split(/\n{2,}/).map(function (p) {
      return '<p>' + esc(p) + '</p>';
    }).join('');
  }

  // ======================================================================
  // 音乐能力：一个输入框 + 六个动作，不再把所有 API 参数摊在页面上
  // ======================================================================

  const MUSIC_MODES = [
    { key: 'search', label: '搜歌', hint: '歌名 / 歌手', icon: 'search', type: 'search',
      input: '搜索关键词', placeholder: '输入歌名、歌手或歌词',
      action: '搜索', loading: '正在搜索',
      tip: '输入歌名或歌手即可，按回车开始搜索。结果里的「播放」会直接播放。' },
    { key: 'song', label: '歌曲信息', hint: '链接 / 歌曲 ID', icon: 'wave', type: 'json',
      input: '歌曲链接或 ID', placeholder: '粘贴链接或输入歌曲 ID',
      action: '查看', loading: '正在读取歌曲',
      tip: '支持 music.163.com 歌曲链接，也可以直接填纯数字 ID。会返回封面、音频地址和歌词。' },
    { key: 'url', label: '播放链接', hint: '可选音质', icon: 'link', type: 'url',
      input: '歌曲链接或 ID', placeholder: '粘贴链接或输入歌曲 ID',
      action: '获取链接', loading: '正在获取播放地址',
      tip: '支持多个歌曲 ID（用逗号分隔）；返回带有效期的临时播放地址，实际音质以接口返回为准。' },
    { key: 'lyric', label: '歌词', hint: '原文 / 翻译', icon: 'log', type: 'lyric',
      input: '歌曲链接或 ID', placeholder: '粘贴链接或输入歌曲 ID',
      action: '看歌词', loading: '正在读取歌词',
      tip: '返回 LRC 原文与翻译；如果有播放地址，歌词可以点击跳转。' },
    { key: 'playlist', label: '歌单', hint: '整张歌单', icon: 'list', type: 'playlist',
      input: '歌单链接或 ID', placeholder: '粘贴歌单链接或输入 ID',
      action: '读取歌单', loading: '正在读取歌单',
      tip: '支持歌单链接里的 id 参数，也可以直接填纯数字歌单 ID。' },
    { key: 'album', label: '专辑', hint: '整张专辑', icon: 'folder', type: 'album',
      input: '专辑链接或 ID', placeholder: '粘贴专辑链接或输入 ID',
      action: '读取专辑', loading: '正在读取专辑',
      tip: '支持专辑链接里的 id 参数，也可以直接填纯数字专辑 ID。' }
  ];

  const MUSIC_QUALITY = [
    ['standard', '标准'], ['exhigh', '较高'], ['lossless', '无损'],
    ['hires', 'Hi-Res'], ['jyeffect', '沉浸环绕'], ['sky', '天空音效'],
    ['jymaster', '超清母带']
  ];

  const MUSIC = {
    mode: 'search',
    busy: false,
    last: null,
    stack: [],
    tracks: {},
    details: {},
    ctx: null,
    currentLine: -1
  };

  function musicMode(key) {
    return MUSIC_MODES.filter(function (m) { return m.key === key; })[0] || MUSIC_MODES[0];
  }

  function safeURL(u) {
    const s = String(u || '').trim();
    // 页面 CSP 只放行 https 图片/媒体；上游偶尔返回 http，统一升级
    if (/^http:\/\//i.test(s)) return 'https://' + s.slice(7);
    return s;
  }

  function isNeteaseOuterURL(u) {
    try {
      const x = new URL(String(u || '').trim());
      return /(^|\.)music\.163\.com$/i.test(x.hostname) && x.pathname.indexOf('/song/media/') === 0;
    } catch (e) {
      return false;
    }
  }

  // 所有音频都经本站转发：跨域 <a download> 会被浏览器忽略；网易云的跳转链接
  // 在版权受限时还会返回 HTML，直接交给 <audio> 会报格式错误。
  function musicAudioURL(u) {
    const s = String(u || '').trim();
    if (!/^https?:\/\//i.test(s)) return s;
    return '/api/public/music/audio?url=' + encodeURIComponent(s);
  }

  function musicDownloadURL(u, name) {
    const s = String(u || '').trim();
    if (!/^https?:\/\//i.test(s)) return s;
    return '/api/public/music/audio?download=1&name=' + encodeURIComponent(name || 'music') +
      '&url=' + encodeURIComponent(s);
  }

  function musicFileName(name, u, label) {
    let base = String(name || 'music').replace(/[\\/:*?"<>|]/g, ' ').replace(/\s+/g, ' ').trim();
    if (!base) base = 'music';
    if (base.length > 80) base = base.slice(0, 80).trim() || 'music';
    let ext = 'mp3';
    try {
      const m = new URL(u).pathname.match(/\.(mp3|flac|m4a|aac|ogg|wav)$/i);
      if (m) ext = m[1].toLowerCase();
      else if (/flac|lossless/i.test(String(label || ''))) ext = 'flac';
    } catch (e) {}
    if (!new RegExp('\\.' + ext + '$', 'i').test(base)) base += '.' + ext;
    return base;
  }

  function fmtMs(msv) {
    const n = Number(msv);
    if (!n || !isFinite(n)) return '';
    const s = Math.round(n / 1000);
    return Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0');
  }

  function fmtLrcTime(msv) {
    const n = Number(msv);
    if (!isFinite(n)) return '';
    const total = Math.max(0, n);
    const m = Math.floor(total / 60000);
    const s = Math.floor((total % 60000) / 1000);
    return m + ':' + String(s).padStart(2, '0');
  }

  function fmtDate(msv) {
    const n = Number(msv);
    if (!n || !isFinite(n)) return '';
    const d = new Date(n);
    if (isNaN(d.getTime())) return '';
    return d.toLocaleDateString('zh-CN');
  }

  function extractID(raw) {
    const s = String(raw || '').trim();
    if (!s) return '';
    if (/^\d+$/.test(s)) return s;
    const m = s.match(/[?&#]id=(\d+)/i) ||
      s.match(/\/(?:song|playlist|album|program)\/(\d+)/i) ||
      s.match(/[?&#]ids=(\d+)/i);
    if (m) return m[1];
    if (!/^https?:\/\//i.test(s)) {
      const n = s.match(/\d{4,}/);
      if (n) return n[0];
    }
    return '';
  }

  function musicPageHTML() {
    const modes = MUSIC_MODES.map(function (m) {
      return '<button class="music-mode" type="button" role="tab" aria-selected="false" data-mode="' + m.key + '">' +
        '<span class="music-mode-ico">' + icon(m.icon, 16) + '</span>' +
        '<span class="music-mode-txt"><b>' + esc(m.label) + '</b><small>' + esc(m.hint) + '</small></span>' +
      '</button>';
    }).join('');

    const quality = MUSIC_QUALITY.map(function (q) {
      return '<option value="' + q[0] + '">' + esc(q[1]) + '</option>';
    }).join('');

    const bars = Array.from({ length: 18 }).map(function (_, i) {
      const h = [36, 62, 44, 78, 52, 90, 40, 68, 56, 84, 46, 72, 34, 64, 50, 80, 42, 58][i] || 50;
      return '<i style="height:' + h + '%"></i>';
    }).join('');

    return '<div class="music-deck-head">' +
        '<span class="music-deck-tag">' + icon('wave', 14) + ' 网易云音乐 · 综合接口</span>' +
        '<h1>找歌，取链接，看歌词。</h1>' +
        '<p>选一个动作，输入歌名或链接。结果会直接变成可播放、可下载的卡片，不用研究接口参数。</p>' +
      '</div>' +
      '<div class="music-eq" aria-hidden="true">' + bars + '</div>' +
      '<div class="music-modes" role="tablist" aria-label="选择操作">' + modes + '</div>' +
      '<div class="music-entry">' +
        '<label class="music-entry-label" for="musicQuery" id="musicLabel">搜索关键词</label>' +
        '<div class="music-entry-row">' +
          '<span class="music-entry-ico" id="musicEntryIco">' + icon('search', 18) + '</span>' +
          '<input class="music-input" id="musicQuery" type="text" autocomplete="off" spellcheck="false" ' +
            'placeholder="输入歌名、歌手或歌词" aria-label="搜索关键词">' +
          '<button class="music-go" id="musicRun" type="button"><span>搜索</span>' + icon('arrow', 16) + '</button>' +
        '</div>' +
        '<div class="music-entry-meta">' +
          '<span class="music-hint" id="musicHint">输入歌名或歌手即可，按回车开始搜索。</span>' +
          '<span class="music-quota" id="musicQuota" hidden></span>' +
          '<button class="music-adv-btn" id="musicAdvToggle" type="button" aria-expanded="false">高级选项</button>' +
        '</div>' +
        '<div class="music-adv" id="musicAdv" hidden>' +
          '<label class="music-field" id="musicLimitWrap"><span>搜索数量</span>' +
            '<select id="musicLimit">' +
              '<option value="10">10 首</option><option value="20" selected>20 首</option>' +
              '<option value="30">30 首</option><option value="50">50 首</option>' +
            '</select></label>' +
          '<label class="music-field" id="musicOffsetWrap"><span>从第几首开始</span>' +
            '<input id="musicOffset" type="number" min="0" step="1" value="0" inputmode="numeric"></label>' +
          '<label class="music-field" id="musicQualityWrap" hidden><span>请求音质</span>' +
            '<select id="musicQuality">' + quality + '</select></label>' +
          '<label class="music-check"><input id="musicRaw" type="checkbox"> 显示原始返回</label>' +
        '</div>' +
      '</div>' +
      '<div class="music-try">' +
        '<span>快速试试</span>' +
        '<button type="button" data-music-act="try-search">搜《若把你》</button>' +
        '<button type="button" data-music-act="try-song">歌曲 865632948</button>' +
        '<button type="button" data-music-act="try-playlist">歌单 3778678</button>' +
      '</div>';
  }

  function musicEmptyHTML() {
    return '<div class="music-empty" id="musicEmpty">' +
      '<span class="music-empty-mark">' + icon('wave', 25) + '</span>' +
      '<h2>结果会出现在这里</h2>' +
      '<p>选一个动作开始。想直接体验，可以点上面的「搜《若把你》」。</p>' +
    '</div>';
  }

  function updateMusicQuota(rem) {
    const el = $('#musicQuota');
    if (!el) return;
    const n = Number(rem);
    if (isNaN(n)) return;
    if (n < 0) { el.hidden = true; return; } // 负值表示游客不限次数
    el.hidden = false;
    el.textContent = n > 0 ? '今日剩余 ' + n + ' 次' : '今日次数已用完';
  }

  function setMusicMode(key) {
    const m = musicMode(key);
    MUSIC.mode = m.key;
    $$('.music-mode').forEach(function (b) {
      const on = b.getAttribute('data-mode') === m.key;
      b.classList.toggle('is-on', on);
      b.setAttribute('aria-selected', on ? 'true' : 'false');
    });
    const label = $('#musicLabel');
    const input = $('#musicQuery');
    const ico = $('#musicEntryIco');
    const action = $('#musicRun span');
    const hint = $('#musicHint');
    if (label) label.textContent = m.input;
    if (input) {
      input.placeholder = m.placeholder;
      input.setAttribute('aria-label', m.input);
    }
    if (ico) ico.innerHTML = icon(m.icon, 18);
    if (action) action.textContent = m.action;
    if (hint) hint.textContent = m.tip;
    const searchOpts = m.key === 'search';
    const qualityOpt = m.key === 'song' || m.key === 'url';
    const lw = $('#musicLimitWrap'), ow = $('#musicOffsetWrap'), qw = $('#musicQualityWrap');
    if (lw) lw.hidden = !searchOpts;
    if (ow) ow.hidden = !searchOpts;
    if (qw) qw.hidden = !qualityOpt;
  }

  function musicBuildParams() {
    const input = $('#musicQuery');
    const raw = input ? input.value.trim() : '';
    if (!raw) {
      if (input) input.focus();
      toast('先输入歌名、链接或 ID');
      return null;
    }
    const m = musicMode(MUSIC.mode);
    const p = { type: m.type };

    if (m.key === 'search') {
      p.keywords = raw;
      const limit = $('#musicLimit');
      const offset = $('#musicOffset');
      if (limit) p.limit = limit.value;
      if (offset && offset.value.trim() && offset.value.trim() !== '0') p.offset = offset.value.trim();
    } else if (m.key === 'song') {
      const id = extractID(raw);
      if (id) p.id = id;
      else if (/^https?:\/\//i.test(raw)) p.url = raw;
      else { toast('没找到歌曲 ID，请粘贴完整链接或输入数字 ID'); return null; }
      const q = $('#musicQuality');
      p.level = q ? q.value : 'standard';
    } else if (m.key === 'url') {
      const ids = raw.split(/[,，\s]+/).map(extractID).filter(Boolean);
      if (!ids.length) { toast('播放链接需要歌曲 ID，请粘贴带 id= 的歌曲链接'); return null; }
      p.ids = ids.join(',');
      const q = $('#musicQuality');
      p.level = q ? q.value : 'standard';
    } else {
      const id = extractID(raw);
      if (!id) { toast('没找到 ID，请粘贴包含 id 的链接，或直接输入数字 ID'); return null; }
      p.id = id;
    }
    return { params: p, mode: m, query: raw };
  }

  function pickMsg(data) {
    if (!data) return '';
    if (typeof data.error === 'string' && data.error) return data.error;
    if (data.error && typeof data.error === 'object') return data.error.message || data.error.code || '';
    return data.message || data.msg || '';
  }

  async function musicFetch(params) {
    const qs = new URLSearchParams(params).toString();
    const r = await fetch('/v1/' + encodeURIComponent(slug) + (qs ? '?' + qs : ''), {
      headers: { 'Accept': 'application/json' },
      credentials: 'same-origin'
    });
    const rem = r.headers.get('X-Guest-Remaining');
    if (rem !== null) updateMusicQuota(rem);
    const text = await r.text();
    let data = null;
    let isJSON = false;
    try { data = JSON.parse(text); isJSON = true; } catch (e) { /* 纯文本返回 */ }
    const msg = pickMsg(data);

    if (!r.ok) throw new Error(msg || ('接口返回 HTTP ' + r.status));
    if (!isJSON) {
      if (!text.trim()) throw new Error('接口没有返回内容');
      return { payload: text, raw: text, text: true };
    }
    if (data && typeof data.code !== 'undefined' && Number(data.code) !== 200) {
      throw new Error(msg || '查询失败');
    }
    const payload = data && typeof data.data !== 'undefined' ? data.data : data;
    if (payload == null || (Array.isArray(payload) && !payload.length) ||
      (typeof payload === 'string' && !payload.trim())) {
      throw new Error(msg || '没有查到内容，换个关键词或 ID 试试');
    }
    return { payload: payload, raw: data, text: false };
  }

  function musicBackBarHTML() {
    if (!MUSIC.stack.length) return '';
    return '<div class="music-backbar">' +
      '<button type="button" data-music-act="back"><span aria-hidden="true">←</span> 返回上一组结果</button>' +
      '<span>' + MUSIC.stack.length + ' 层</span>' +
    '</div>';
  }

  function musicLoading(label) {
    $('#capResult').innerHTML = musicBackBarHTML() +
      '<div class="music-loading"><span class="spinner"></span>' +
        '<div><b>' + esc(label) + '…</b><span>正在请求网易云接口</span></div>' +
      '</div>';
  }

  function musicError(msg, rate) {
    $('#capResult').innerHTML = musicBackBarHTML() +
      '<div class="result-card err music-error">' +
        '<div class="err-ico">' + icon('alert', 22) + '</div>' +
        '<div><div class="err-title">' + (rate ? '上游临时限流' : '没有拿到结果') + '</div>' +
        '<div class="err-msg">' + esc(msg) + '</div>' +
        '<div class="err-hint">' + (rate
          ? '等 1 分钟左右再试一次，刚查过的内容 60 秒内会直接命中缓存。'
          : '检查一下关键词或链接里的 ID 是否正确。也可以先用「搜歌」找到歌曲，再点结果里的「播放」。') +
        '</div></div>' +
      '</div>';
  }

  async function musicRun(opts) {
    opts = opts || {};
    if (MUSIC.busy || !IT) return;
    const built = musicBuildParams();
    if (!built) return;
    if (!opts.keepStack) MUSIC.stack = [];
    MUSIC.ctx = null;
    if (!/^(search|playlist|album)$/.test(built.mode.key)) {
      const rawID = String(built.params.id || (built.params.ids || '').split(',')[0] || extractID(built.query) || '');
      if (rawID && MUSIC.tracks[rawID]) MUSIC.ctx = MUSIC.tracks[rawID];
    }
    MUSIC.busy = true;
    const btn = $('#musicRun');
    const action = btn ? btn.querySelector('span') : null;
    if (btn) btn.disabled = true;
    if (action) action.textContent = built.mode.loading + '…';
    musicLoading(built.mode.loading);

    try {
      const res = await musicFetch(built.params);
      MUSIC.last = {
        mode: built.mode,
        params: built.params,
        query: built.query,
        payload: res.payload,
        raw: res.raw,
        text: res.text
      };
      renderMusicOutput();
      if (opts.autoplay) {
        const audio = document.getElementById('musicAudio');
        if (audio) audio.play().catch(function () {});
      }
      const wrap = $('#capResult');
      if (wrap) wrap.scrollIntoView({ behavior: 'smooth', block: 'start' });
    } catch (e) {
      musicError(e.message || '查询失败', /频繁|限流|稍后|429/.test(String(e.message)));
    } finally {
      MUSIC.busy = false;
      if (btn) btn.disabled = false;
      if (action) action.textContent = built.mode.action;
    }
  }

  function musicResultHTML(mode, payload, query) {
    if (mode.key === 'search') {
      if (Array.isArray(payload)) return musicSearchHTML({ songs: payload, total: payload.length }, query);
      if (payload && Array.isArray(payload.songs)) return musicSearchHTML(payload, query);
    }
    if (mode.key === 'playlist' || mode.key === 'album') {
      return musicCollectionHTML(payload, mode.key, query);
    }
    if (mode.key === 'lyric') return musicLyricSheet(payload, query);
    if (mode.key === 'url') return musicUrlHTML(payload, query);
    if (Array.isArray(payload)) return musicSearchHTML({ songs: payload, total: payload.length }, query);
    if (payload && typeof payload === 'object') {
      if (payload.tracks) return musicCollectionHTML(payload, 'playlist', query);
      if (payload.songs && !payload.name) return musicSearchHTML(payload, query);
      if (payload.urls) return musicUrlHTML(payload, query);
      if (payload.name || payload.title) return musicSongHTML(payload);
      if (payload.lrc || payload.lyric || payload.tlyric) return musicLyricSheet(payload, query);
    }
    return musicRawHTML(payload);
  }

  function renderMusicOutput() {
    if (!MUSIC.last) return;
    const rawToggle = $('#musicRaw');
    const html = rawToggle && rawToggle.checked
      ? musicRawHTML(MUSIC.last.raw)
      : musicResultHTML(MUSIC.last.mode, MUSIC.last.payload, MUSIC.last.query);
    const wrap = $('#capResult');
    wrap.innerHTML = musicBackBarHTML() + html;
    MUSIC.currentLine = -1;
    bindMusicAudio();
  }

  function rememberTrack(s) {
    if (s && s.id != null) MUSIC.tracks[String(s.id)] = s;
  }

  function coverInner(url, size) {
    const u = safeURL(url);
    return '<span class="music-cover-ph">' + icon('wave', size || 17) + '</span>' +
      (u ? '<img class="music-cover-img" src="' + esc(u) + '" alt="" loading="lazy" referrerpolicy="no-referrer">' : '');
  }

  function trackCover(s) {
    return coverInner(s && (s.pic || s.cover), 17);
  }

  function trackMeta(s) {
    const bits = [];
    if (s.singer || s.artist) bits.push(s.singer || s.artist);
    if (s.album) bits.push(s.album);
    return bits.join(' · ') || '未知歌手';
  }

  function musicTrackRow(s, index, extra) {
    rememberTrack(s);
    const id = s.id == null ? '' : String(s.id);
    const disabled = id ? '' : ' disabled';
    return '<article class="music-track' + (extra ? ' is-extra' : '') + '">' +
      '<span class="music-track-no">' + String(index + 1).padStart(2, '0') + '</span>' +
      '<span class="music-track-cover">' + trackCover(s) + '</span>' +
      '<div class="music-track-main"><b>' + esc(s.name || s.title || '未命名歌曲') + '</b>' +
        '<span>' + esc(trackMeta(s)) + '</span></div>' +
      '<span class="music-track-dur">' + fmtMs(s.duration_ms || s.duration) + '</span>' +
      '<div class="music-track-actions">' +
        '<button type="button" class="music-mini is-primary" data-music-act="play" data-id="' + esc(id) + '"' + disabled + '>' +
          icon('play', 11) + ' 播放</button>' +
        '<button type="button" class="music-mini" data-music-act="download" data-id="' + esc(id) + '"' + disabled + '>' +
          icon('download', 11) + ' 下载</button>' +
        '<button type="button" class="music-mini" data-music-act="lyric" data-id="' + esc(id) + '"' + disabled + '>歌词</button>' +
      '</div>' +
    '</article>';
  }

  function musicSearchHTML(payload, query) {
    const songs = Array.isArray(payload && payload.songs) ? payload.songs : [];
    const total = Number(payload && payload.total) || songs.length;
    const list = songs.map(function (s, i) { return musicTrackRow(s, i, false); }).join('');
    return '<section class="music-sheet">' +
      '<header class="music-sheet-head">' +
        '<div><span class="music-overline">搜索完成</span>' +
          '<h2>「' + esc(query || '搜索结果') + '」</h2>' +
          '<p>找到 ' + total + ' 首，当前展示 ' + songs.length + ' 首。点「播放」在本页展开播放器，「下载」直接保存音频，不用跳详情页。</p></div>' +
        '<span class="music-head-badge">' + icon('search', 14) + ' 搜索结果</span>' +
      '</header>' +
      '<div class="music-tracks">' + list + '</div>' +
      (total > songs.length
        ? '<div class="music-sheet-note">还有更多结果，可在「高级选项」里调整数量，或把「从第几首开始」改成 ' + songs.length + ' 继续翻页。</div>'
        : '') +
    '</section>';
  }

  function musicCollectionHTML(payload, kind, query) {
    if (!payload || typeof payload !== 'object') return musicRawHTML(payload);
    const isPlaylist = kind === 'playlist';
    const tracks = (isPlaylist ? payload.tracks : payload.songs) || [];
    const cover = safeURL(isPlaylist ? payload.cover : (payload.cover || payload.pic));
    const count = isPlaylist ? (Number(payload.track_count) || tracks.length) : tracks.length;
    const meta = [];
    if (isPlaylist) {
      if (payload.creator) meta.push('创建者 ' + payload.creator);
    } else {
      if (payload.singer) meta.push(payload.singer);
      if (payload.publish_time) meta.push(fmtDate(payload.publish_time));
    }
    meta.push(count + ' 首');
    const desc = isPlaylist ? payload.description : '';
    const list = tracks.map(function (s, i) {
      return musicTrackRow(s, i, i >= 20);
    }).join('');

    return '<section class="music-sheet music-collection">' +
      '<div class="music-collection-head">' +
        '<div class="music-collection-cover">' + coverInner(cover, 30) + '</div>' +
        '<div class="music-collection-copy">' +
          '<span class="music-overline">' + (isPlaylist ? '歌单' : '专辑') + '</span>' +
          '<h2>' + esc(payload.name || query || '未命名') + '</h2>' +
          '<p class="music-collection-meta">' + esc(meta.join(' · ')) + '</p>' +
          (desc ? '<p class="music-collection-desc">' + esc(desc) + '</p>' : '') +
        '</div>' +
      '</div>' +
      '<div class="music-tracks" id="musicTrackList">' + list + '</div>' +
      (tracks.length > 20
        ? '<div class="music-more"><button type="button" data-music-act="expand-tracks">显示全部 ' + tracks.length + ' 首</button></div>'
        : '') +
      (payload.truncated ? '<div class="music-sheet-note">歌单曲目过多，上游只返回了前 ' + tracks.length + ' 首。</div>' : '') +
    '</section>';
  }

  function musicSongHTML(s) {
    const title = s.name || s.title || '未命名歌曲';
    const singer = s.singer || s.artist || '未知歌手';
    const cover = safeURL(s.pic || s.cover);
    const audio = String(s.url || s.play_url || '').trim();
    const downloadName = title + (singer && singer !== '未知歌手' ? ' - ' + singer : '');
    const playSrc = musicAudioURL(audio);
    const downloadHref = musicDownloadURL(audio, downloadName);
    const downloadFileName = musicFileName(downloadName, audio, s.label || s.level);
    const restricted = !!audio && isNeteaseOuterURL(audio);
    const tags = [];
    if (s.label) tags.push('<span class="tag tag-accent">' + esc(s.label) + '</span>');
    else if (s.level) tags.push('<span class="tag tag-accent">' + esc(s.level) + '</span>');
    if (restricted) tags.push('<span class="tag tag-off">版权受限</span>');
    if (s.br) tags.push('<span class="tag">' + Math.round(Number(s.br) / 1000) + ' kbps</span>');
    if (s.size_label || s.size) tags.push('<span class="tag">' + esc(s.size_label || bytes(s.size)) + '</span>');
    if (s.id != null) tags.push('<span class="tag">ID ' + esc(String(s.id)) + '</span>');

    const lyricHTML = musicLyricsHTML(s.lrc || s.lyric || '', s.tlyric || '',
      s.romalrc || '', s.klyric || '', { open: false });
    const actions = [];
    if (audio && !restricted) {
      actions.push('<a class="music-btn is-primary" href="' + esc(downloadHref) + '" download="' +
        esc(downloadFileName) + '" data-music-download="1">' +
        icon('download', 14) + ' 下载音频</a>');
      actions.push('<button class="music-btn" type="button" data-music-act="copy-url" data-copy="' + esc(audio) + '">' +
        icon('copy', 14) + ' 复制直链</button>');
    }
    if (s.id != null) {
      actions.push('<a class="music-btn" href="https://music.163.com/song?id=' +
        encodeURIComponent(String(s.id)) + '" target="_blank" rel="noopener">在网易云打开</a>');
    }

    const playerHTML = !audio
      ? '<div class="music-note">这次返回没有播放地址，可能受版权或上游限制。可以换个音质档位再试。</div>'
      : restricted
        ? '<div class="music-note">这首歌上游只返回了网易云版权跳转链接，当前接口没有 VIP 权限，拿不到音频。可以返回搜索结果，换一个翻唱或合唱版本。</div>'
        : '<audio id="musicAudio" controls preload="metadata" src="' + esc(playSrc) + '"></audio>';

    return '<section class="music-song">' +
      '<div class="music-song-main">' +
        '<div class="music-song-cover">' + coverInner(cover, 40) + '</div>' +
        '<div class="music-song-info">' +
          '<span class="music-overline">歌曲信息</span>' +
          '<h2>' + esc(title) + '</h2>' +
          '<p class="music-song-by">' + esc(singer) + (s.album ? ' · ' + esc(s.album) : '') + '</p>' +
          (tags.length ? '<div class="music-song-tags">' + tags.join('') + '</div>' : '') +
          playerHTML +
          '<div class="music-song-actions">' + actions.join('') + '</div>' +
        '</div>' +
      '</div>' +
      lyricHTML +
    '</section>';
  }

  function musicUrlHTML(payload, query) {
    const urls = (payload && payload.urls) || [];
    if (!urls.length) {
      if (payload && payload.url) {
        return musicSongHTML({ name: query, url: payload.url, level: payload.level, label: payload.label, size: payload.size, size_label: payload.size_label });
      }
      return '<section class="music-sheet"><header class="music-sheet-head"><div>' +
        '<span class="music-overline">播放链接</span><h2>没有拿到播放地址</h2>' +
        '<p>这首歌可能受版权限制，或者当前音质不可用。换一个音质档位再试。</p>' +
      '</div></header></section>';
    }
    const cards = urls.map(function (u) {
      const src = String(u.url || '').trim();
      const label = u.label || u.level || '音频';
      const downloadName = label + (query ? ' - ' + query : '');
      const playSrc = musicAudioURL(src);
      const downloadHref = musicDownloadURL(src, downloadName);
      const downloadFileName = musicFileName(downloadName, src, label);
      const restricted = !src || isNeteaseOuterURL(src);
      return '<div class="music-url-card">' +
        '<div class="music-url-head"><span class="tag tag-accent">' + esc(label) + '</span>' +
          (isNeteaseOuterURL(src) ? '<span class="tag tag-off">版权受限</span>' : '') +
          '<b>' + (u.br ? Math.round(Number(u.br) / 1000) + ' kbps' : '播放地址') + '</b>' +
          '<span>' + esc(u.size_label || (u.size ? bytes(u.size) : '')) + '</span></div>' +
        (restricted
          ? '<div class="music-note">这个音质只返回了网易云版权跳转链接，当前接口拿不到音频。换一个音质或换一首歌试试。</div>'
          : '<audio controls preload="metadata" src="' + esc(playSrc) + '"></audio>' +
            '<div class="music-url-actions">' +
              '<a class="music-btn is-primary" href="' + esc(downloadHref) + '" download="' +
                esc(downloadFileName) + '" data-music-download="1">' +
                icon('download', 14) + ' 下载音频</a>' +
              '<button class="music-btn" type="button" data-music-act="copy-url" data-copy="' + esc(src) + '">' +
                icon('copy', 14) + ' 复制直链</button>' +
            '</div>') +
      '</div>';
    }).join('');
    return '<section class="music-sheet">' +
      '<header class="music-sheet-head"><div><span class="music-overline">播放链接</span>' +
        '<h2>可播放地址</h2><p>链接带有时效性，过期后重新获取即可。实际音质以接口返回为准。</p></div>' +
        '<span class="music-head-badge">' + icon('link', 14) + ' ' + urls.length + ' 条</span>' +
      '</header>' +
      '<div class="music-url-list">' + cards + '</div>' +
    '</section>';
  }

  function parseLRC(raw) {
    if (!raw) return [];
    const lines = String(raw).split(/\r?\n/);
    const out = [];
    lines.forEach(function (line) {
      if (!line.trim()) return;
      const times = [];
      let m;
      const re = /\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]/g;
      while ((m = re.exec(line))) {
        const frac = m[3] ? Number((m[3] + '000').slice(0, 3)) : 0;
        times.push((Number(m[1]) * 60 + Number(m[2])) * 1000 + frac);
      }
      const text = line.replace(/\[[^\]]*\]/g, '').trim();
      if (!text) return;
      if (times.length) {
        times.forEach(function (t) { out.push({ t: t, text: text }); });
      } else {
        out.push({ t: null, text: text });
      }
    });
    out.sort(function (a, b) {
      return (a.t == null ? Infinity : a.t) - (b.t == null ? Infinity : b.t);
    });
    return out;
  }

  function musicLyricsHTML(lrc, tlyric, romalrc, klyric, opts) {
    opts = opts || {};
    let main = parseLRC(lrc);
    let trans = parseLRC(tlyric);
    let roma = parseLRC(romalrc);
    if (!main.length && trans.length) { main = trans; trans = []; }
    if (!main.length && !trans.length) {
      if (opts.standalone) {
        return '<div class="music-note">这首没有返回歌词，可能受版权限制。</div>';
      }
      return '';
    }

    const byTime = function (list) {
      const map = {};
      list.forEach(function (line) {
        if (line.t != null) map[Math.round(line.t / 100)] = line.text;
      });
      return map;
    };
    const transMap = byTime(trans);
    const romaMap = byTime(roma);
    const hasTrans = trans.length > 0;
    const hasRoma = roma.length > 0;

    const rows = main.map(function (line, i) {
      const key = line.t != null ? Math.round(line.t / 100) : null;
      const tr = key != null ? transMap[key] : (trans[i] && trans[i].text);
      const ro = key != null ? romaMap[key] : (roma[i] && roma[i].text);
      const extras = [
        ro ? '<span class="music-lyric-sub is-roma">' + esc(ro) + '</span>' : '',
        tr ? '<span class="music-lyric-sub is-trans">' + esc(tr) + '</span>' : ''
      ].join('');
      return '<div class="music-lyric-line' + (line.t != null ? ' is-seekable' : '') + '"' +
        (line.t != null ? ' data-t="' + line.t + '" tabindex="0" role="button" title="点击跳到这句"' : '') + '>' +
        '<span class="music-lyric-time">' + fmtLrcTime(line.t) + '</span>' +
        '<span class="music-lyric-text">' + esc(line.text) + extras + '</span>' +
      '</div>';
    }).join('');

    const meta = [];
    if (hasTrans) meta.push('翻译');
    if (hasRoma) meta.push('音译');
    const body = '<div class="music-lyrics-body">' + rows + '</div>';
    if (opts.noDetails) return body;
    return '<details class="music-lyrics"' + (opts.open ? ' open' : '') + '>' +
      '<summary><span>歌词</span><span class="music-lyrics-count">' + main.length + ' 行' +
        (meta.length ? ' · ' + meta.join(' / ') : '') + '</span></summary>' +
      body +
    '</details>';
  }

  function musicLyricSheet(payload, query) {
    const lrc = (payload && (payload.lrc || payload.lyric)) || '';
    const trans = (payload && payload.tlyric) || '';
    const roma = (payload && payload.romalrc) || '';
    const kid = payload && payload.id != null ? String(payload.id) : extractID(query);
    const ctx = MUSIC.ctx && (!kid || String(MUSIC.ctx.id) === kid) ? MUSIC.ctx : null;
    const title = (ctx && ctx.name) || query || '歌词';
    const by = ctx ? [ctx.singer, ctx.album].filter(Boolean).join(' · ') : '';
    const body = musicLyricsHTML(lrc, trans, roma, '', { open: true, noDetails: true, standalone: true });
    return '<section class="music-sheet music-lyric-sheet">' +
      '<header class="music-sheet-head"><div><span class="music-overline">歌词</span>' +
        '<h2>' + esc(title) + '</h2>' +
        (by ? '<p class="music-lyric-by">' + esc(by) + '</p>' : '') +
        '<p>' + (trans ? '包含原文与翻译，可对照阅读。' : '按时间轴排列，原文与歌词保持同步。') + '</p></div>' +
        '<span class="music-head-badge">' + icon('log', 14) + ' LRC</span>' +
      '</header>' +
      '<div class="music-lyrics-standalone">' + body + '</div>' +
      (kid ? '<div class="music-more"><button type="button" data-music-act="info-by-id" data-id="' + esc(kid) + '">' +
        icon('wave', 14) + ' 查看歌曲信息</button></div>' : '') +
    '</section>';
  }

  function musicRawHTML(raw) {
    const isObj = raw != null && typeof raw === 'object';
    const pretty = isObj ? JSON.stringify(raw, null, 2) : String(raw == null ? '' : raw);
    const content = isObj ? highlightJSON(pretty) : esc(pretty);
    return '<section class="music-sheet music-raw">' +
      '<header class="music-sheet-head"><div><span class="music-overline">原始返回</span>' +
        '<h2>接口内容</h2><p>显示服务端返回的完整 JSON，方便排查。</p></div>' +
        '<button class="music-mini" type="button" data-music-act="copy-raw">复制 JSON</button>' +
      '</header>' +
      '<pre class="json-pre" id="musicRawPre">' + content + '</pre>' +
    '</section>';
  }

  function bindMusicAudio() {
    $$('#capResult audio').forEach(function (audio) {
      if (audio.getAttribute('data-audio-bound') === '1') return;
      audio.setAttribute('data-audio-bound', '1');
      audio.addEventListener('error', function () {
        if (audio.getAttribute('data-audio-failed') === '1') return;
        audio.setAttribute('data-audio-failed', '1');
        const holder = audio.closest('.music-song-info') || audio.closest('.music-url-card') ||
          audio.closest('.music-track-inline');
        if (holder) {
          $$('[data-music-download]', holder).forEach(function (el) {
            el.setAttribute('aria-disabled', 'true');
            el.classList.add('is-disabled');
          });
        }
        let note = holder ? holder.querySelector('.music-note') : null;
        if (!note) {
          note = document.createElement('div');
          note.className = 'music-note';
          audio.insertAdjacentElement('afterend', note);
        }
        note.textContent = '音频加载失败，可能受版权限制或链接已过期。可以换一首，或在网易云打开。';
        audio.hidden = true;
      });
    });

    const audio = document.getElementById('musicAudio');
    if (!audio) return;
    const lines = $$('.music-lyric-line[data-t]', $('#capResult'));
    if (!lines.length) return;
    MUSIC.currentLine = -1;

    function setCurrent(idx) {
      if (idx === MUSIC.currentLine) return;
      if (MUSIC.currentLine >= 0 && lines[MUSIC.currentLine]) {
        lines[MUSIC.currentLine].classList.remove('is-current');
      }
      MUSIC.currentLine = idx;
      if (idx >= 0 && lines[idx]) lines[idx].classList.add('is-current');
    }
    function sync() {
      const t = audio.currentTime * 1000 + 120;
      let idx = -1;
      for (let i = 0; i < lines.length; i++) {
        if (Number(lines[i].getAttribute('data-t')) <= t) idx = i;
        else break;
      }
      setCurrent(idx);
    }
    audio.addEventListener('timeupdate', sync);
    lines.forEach(function (line, idx) {
      const seek = function () {
        audio.currentTime = Number(line.getAttribute('data-t')) / 1000;
        audio.play().catch(function () {});
        setCurrent(idx);
      };
      line.addEventListener('click', seek);
      line.addEventListener('keydown', function (e) {
        if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); seek(); }
      });
    });
  }

  function restoreMusicBack() {
    const prev = MUSIC.stack.pop();
    if (!prev) return;
    MUSIC.last = prev.last;
    const input = $('#musicQuery');
    if (input) input.value = prev.input;
    setMusicMode(prev.mode);
    $('#capResult').innerHTML = prev.html;
    MUSIC.currentLine = -1;
    bindMusicAudio();
    window.scrollTo({ top: prev.scrollY || 0, behavior: 'smooth' });
  }

  // ---------- 搜索结果内联播放 / 下载 ----------
  // 搜索结果只有歌曲元数据，音频地址要再查一次歌曲详情。结果按 ID 缓存在
  // MUSIC.details，播放、下载、歌词共用，重复点击不再打上游。
  async function ensureTrackDetail(id) {
    const key = String(id);
    if (MUSIC.details[key]) return MUSIC.details[key];
    const known = MUSIC.tracks[key];
    if (known && (known.url || known.play_url)) {
      MUSIC.details[key] = known;
      return known;
    }
    const q = $('#musicQuality');
    const res = await musicFetch({ type: 'json', id: key, level: q ? q.value : 'standard' });
    let s = res.payload;
    if (Array.isArray(s)) s = s[0];
    if (!s || typeof s !== 'object') throw new Error('没有拿到歌曲信息，换一首试试');
    MUSIC.details[key] = s;
    rememberTrack(s);
    return s;
  }

  function trackInlineHTML(s, id, mode) {
    const title = s.name || s.title || '未命名歌曲';
    const singer = s.singer || s.artist || '未知歌手';
    const audio = String(s.url || s.play_url || '').trim();
    const restricted = !!audio && isNeteaseOuterURL(audio);
    const name = musicFileName(title + (singer && singer !== '未知歌手' ? ' - ' + singer : ''),
      audio, s.label || s.level);
    let body;
    if (!audio) {
      body = '<div class="music-note">这次返回没有播放地址，可能受版权或上游限制。换一个音质档位或换一首试试。</div>';
    } else if (restricted) {
      body = '<div class="music-note">这首歌上游只返回了网易云版权跳转链接，当前接口没有 VIP 权限，拿不到音频。换一个翻唱或合唱版本试试。</div>';
    } else {
      body = '<audio controls preload="metadata"' + (mode === 'play' ? ' autoplay' : '') +
          ' src="' + esc(musicAudioURL(audio)) + '"></audio>' +
        '<div class="music-track-inline-actions">' +
          '<a class="music-mini is-primary" href="' + esc(musicDownloadURL(audio, name)) + '" download="' +
            esc(name) + '" data-music-download="1">' + icon('download', 11) + ' 下载音频</a>' +
          '<button type="button" class="music-mini" data-music-act="copy-url" data-copy="' + esc(audio) + '">' +
            icon('copy', 11) + ' 复制直链</button>' +
          '<button type="button" class="music-mini" data-music-act="info-by-id" data-id="' + esc(String(id)) + '">完整信息</button>' +
        '</div>';
    }
    const lyrics = musicLyricsHTML(s.lrc || s.lyric || '', s.tlyric || '', s.romalrc || '',
      s.klyric || '', { open: mode === 'lyric' });
    return '<div class="music-track-inline" data-mode="' + esc(mode) + '">' + body + lyrics + '</div>';
  }

  function closeTrackInline(exceptRow) {
    $$('.music-track-inline', $('#capResult')).forEach(function (el) {
      if (exceptRow && el.closest('.music-track') === exceptRow) return;
      const a = el.querySelector('audio');
      if (a) { a.pause(); a.removeAttribute('src'); }
      el.remove();
    });
  }

  async function openTrackInline(btn, mode) {
    const id = btn.getAttribute('data-id');
    if (!id) return;
    const row = btn.closest('.music-track');
    if (!row) return;
    const current = row.querySelector('.music-track-inline');
    if (current && current.getAttribute('data-mode') === mode) {
      const a = current.querySelector('audio');
      if (a) a.pause();
      current.remove();
      return;
    }
    closeTrackInline(row);
    if (current) current.remove();

    const panel = document.createElement('div');
    panel.className = 'music-track-inline is-loading';
    panel.setAttribute('data-mode', mode);
    panel.innerHTML = '<div class="music-inline-loading"><span class="spinner"></span> 正在读取音频…</div>';
    row.appendChild(panel);
    try {
      const s = await ensureTrackDetail(id);
      panel.outerHTML = trackInlineHTML(s, id, mode);
      const opened = row.querySelector('.music-track-inline');
      if (opened && mode === 'lyric') opened.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
      bindMusicAudio();
    } catch (e) {
      panel.classList.remove('is-loading');
      panel.innerHTML = '<div class="music-note">' + esc(e.message) + '</div>' +
        '<div class="music-track-inline-actions">' +
          '<button type="button" class="music-mini" data-music-act="info-by-id" data-id="' + esc(id) + '">打开详情页</button>' +
        '</div>';
    }
  }

  async function downloadTrackInline(btn) {
    const id = btn.getAttribute('data-id');
    if (!id) return;
    const old = btn.innerHTML;
    btn.disabled = true;
    btn.textContent = '准备中…';
    try {
      const s = await ensureTrackDetail(id);
      const audio = String(s.url || s.play_url || '').trim();
      if (!audio) throw new Error('这次返回没有播放地址，可能受版权限制');
      if (isNeteaseOuterURL(audio)) throw new Error('这首歌受版权限制，当前接口拿不到音频');
      const title = s.name || s.title || 'music';
      const singer = s.singer || s.artist || '';
      const name = musicFileName(title + (singer && singer !== '未知歌手' ? ' - ' + singer : ''),
        audio, s.label || s.level);
      const a = document.createElement('a');
      a.href = musicDownloadURL(audio, name);
      a.download = name;
      a.rel = 'noopener';
      a.style.display = 'none';
      document.body.appendChild(a);
      a.click();
      a.remove();
      toast('已开始下载：' + name, 'ok', 4000);
    } catch (e) {
      toast(e.message, 'err');
    }
    btn.disabled = false;
    btn.innerHTML = old;
  }

  function openMusicTrack(id, target, autoplay) {
    if (!id) return;
    const modeKey = target === 'lyric' ? 'lyric' : 'song';
    if (MUSIC.last && /^(search|playlist|album)$/.test(MUSIC.last.mode.key)) {
      MUSIC.stack.push({
        html: $('#capResult').innerHTML,
        last: MUSIC.last,
        input: $('#musicQuery') ? $('#musicQuery').value : '',
        mode: MUSIC.mode,
        scrollY: window.scrollY
      });
    }
    setMusicMode(modeKey);
    const input = $('#musicQuery');
    if (input) input.value = String(id);
    musicRun({ keepStack: true, autoplay: !!autoplay });
  }

  function handleMusicDownload(e, link) {
    if (link.getAttribute('aria-disabled') === 'true') {
      e.preventDefault();
      toast('这首歌暂时拿不到音频，可能受版权限制', 'err');
    }
  }

  function bindMusicEvents() {
    const deck = $('#capMusic');
    if (!deck || deck.getAttribute('data-bound') === '1') return;
    deck.setAttribute('data-bound', '1');

    deck.addEventListener('click', function (e) {
      const modeBtn = e.target.closest('[data-mode]');
      if (modeBtn) {
        setMusicMode(modeBtn.getAttribute('data-mode'));
        const input = $('#musicQuery');
        if (input) input.focus();
        return;
      }
      const runBtn = e.target.closest('#musicRun');
      if (runBtn) { musicRun(); return; }
      const advBtn = e.target.closest('#musicAdvToggle');
      if (advBtn) {
        const box = $('#musicAdv');
        if (!box) return;
        const open = box.hidden;
        box.hidden = !open;
        advBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
        advBtn.textContent = open ? '收起选项' : '高级选项';
        return;
      }
      const tryBtn = e.target.closest('[data-music-act]');
      if (tryBtn) {
        const act = tryBtn.getAttribute('data-music-act');
        if (act === 'try-search') {
          setMusicMode('search');
          $('#musicQuery').value = '若把你';
          musicRun();
        } else if (act === 'try-song') {
          setMusicMode('song');
          $('#musicQuery').value = '865632948';
          musicRun();
        } else if (act === 'try-playlist') {
          setMusicMode('playlist');
          $('#musicQuery').value = '3778678';
          musicRun();
        }
      }
    });

    deck.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' && e.target && e.target.id === 'musicQuery') {
        e.preventDefault();
        musicRun();
      }
    });

    const raw = $('#musicRaw');
    if (raw) raw.addEventListener('change', function () { if (MUSIC.last) renderMusicOutput(); });

    document.addEventListener('error', function (e) {
      const img = e.target;
      if (img && img.tagName === 'IMG' && img.classList.contains('music-cover-img')) {
        img.style.display = 'none';
      }
    }, true);

    const result = $('#capResult');
    result.addEventListener('click', function (e) {
      const dl = e.target.closest('[data-music-download]');
      if (dl) {
        handleMusicDownload(e, dl);
        return;
      }
      const el = e.target.closest('[data-music-act]');
      if (!el) return;
      const act = el.getAttribute('data-music-act');
      if (act === 'back') { restoreMusicBack(); return; }
      if (act === 'play') { openTrackInline(el, 'play'); return; }
      if (act === 'download') { downloadTrackInline(el); return; }
      if (act === 'info-by-id') { openMusicTrack(el.getAttribute('data-id'), 'song'); return; }
      if (act === 'lyric') { openTrackInline(el, 'lyric'); return; }
      if (act === 'copy-id') { copy(el.getAttribute('data-id'), '歌曲 ID 已复制'); return; }
      if (act === 'copy-url') { copy(el.getAttribute('data-copy'), '播放直链已复制'); return; }
      if (act === 'copy-raw') {
        if (MUSIC.last) {
          const rawVal = MUSIC.last.raw;
          copy(typeof rawVal === 'string' ? rawVal : JSON.stringify(rawVal, null, 2), '接口 JSON 已复制');
        }
        return;
      }
      if (act === 'expand-tracks') {
        const list = $('#musicTrackList');
        if (!list) return;
        const open = list.classList.toggle('is-open');
        el.textContent = open ? '收起曲目' : '显示全部曲目';
        if (open) {
          const count = list.querySelectorAll('.music-track').length;
          el.textContent = '收起（共 ' + count + ' 首）';
        }
      }
    });
  }

  function renderMusicPage() {
    const hero = $('#capHero');
    const standard = $('#capStandard');
    const deck = $('#capMusic');
    if (hero) hero.classList.add('hidden');
    if (standard) standard.classList.add('hidden');
    if (deck) {
      deck.hidden = false;
      deck.innerHTML = musicPageHTML();
    }
    const main = document.querySelector('.cap-main');
    if (main) main.classList.add('music-main');
    const wrap = $('#capResult');
    if (wrap) {
      wrap.innerHTML = musicEmptyHTML();
      wrap.classList.add('music-result-wrap');
    }
    if ($('#capTitle')) $('#capTitle').textContent = IT.name;
    document.title = IT.name + ' · ' + ((window.__SITE_NAME__) || '清影 ClearFrame');
    setMusicMode('search');
    bindMusicEvents();

    // 深链接：/cap/xxx?type=search&keywords=... 或 ?url=...
    const sp = new URLSearchParams(location.search);
    const typeMap = {
      search: 'search', song: 'song', json: 'song', music: 'song',
      url: 'url', lyric: 'lyric', playlist: 'playlist', album: 'album'
    };
    let deepMode = '';
    const type = (sp.get('type') || '').toLowerCase();
    if (typeMap[type]) deepMode = typeMap[type];
    else if (sp.get('keywords') || sp.get('s')) deepMode = 'search';
    else if (sp.get('ids') || sp.get('id') || sp.get('url')) deepMode = 'song';
    if (deepMode) {
      setMusicMode(deepMode);
      const input = $('#musicQuery');
      const val = sp.get('keywords') || sp.get('s') || sp.get('id') || sp.get('ids') || sp.get('url') || '';
      if (input && val) {
        input.value = val;
        setTimeout(function () { musicRun(); }, 260);
      }
    }
  }

  async function boot() {
    let BOOT = null;
    try { BOOT = await api.get('/api/public/bootstrap'); } catch (e) { /* 忽略 */ }
    const site = (BOOT && BOOT.site) || {};
    window.__SITE_NAME__ = site.name || '';
    renderHeader($('#header'), site, 'caps', BOOT && BOOT.me);
    renderFooter($('#footer'), site);
    if (BOOT) renderAds(BOOT.ads);

    try {
      const d = await api.get('/api/public/interfaces/' + encodeURIComponent(slug));
      IT = d.interface;
    } catch (e) {
      $('#capTitle').textContent = '能力不存在';
      $('#capSummary').textContent = '这项能力可能已下线，或者链接输错了。';
      $('#capForm').innerHTML = '<div class="cap-noparam">' + icon('alert', 16) +
        ' <a href="/#capabilities">返回能力清单</a></div>';
      $('#capRun').disabled = true;
      return;
    }

    document.title = IT.name + ' · ' + (site.name || '清影 ClearFrame');
    $('#crumbName').textContent = IT.name;
    $('#capTitle').textContent = IT.name;
    $('#capSummary').textContent = IT.summary || '';

    if (/网抑云|网易云音乐/.test((IT.name || '') + ' ' + (IT.summary || ''))) {
      $('#capIco').innerHTML = icon('wave', 22);
      renderMusicPage();
      if (window.FX) window.FX.init();
      return;
    }

    $('#capIco').innerHTML = icon(ICON_OF[IT.slug] || 'bolt', 22);
    $('#capKind').textContent = IT.category === 'data' ? '数据分析' : IT.category === 'tool' ? '实用工具' : '视频解析';

    const tags = [];
    // 计费标签：跟随上游同步状态，不硬编码
    tags.push(IT.pricingMode === 'paid'
      ? '<span class="tag tag-warn">¥' + (Number(IT.price) || 0) + ' / ' + esc(IT.priceUnit || '次') + '</span>'
      : '<span class="tag tag-accent">免费</span>');
    tags.push('<span class="tag">' + (IT.category === 'data' ? '数据分析' : IT.category === 'tool' ? '实用工具' : '视频解析') + '</span>');
    if (IT.requiresLogin) tags.push('<span class="tag">需登录</span>');
    if (IT.popularity) tags.push('<span class="tag">' + (IT.popularity / 10).toFixed(0) + '% 热度</span>');
    $('#capTags').innerHTML = tags.join('');

    renderForm();
    renderDesc();

    // 支持深链接：/cap/dyjx?url=xxx 自动填参并执行
    const sp = new URLSearchParams(location.search);
    let filled = false;
    visibleParams().forEach(function (p) {
      const v = sp.get(p.name);
      if (!v) return;
      const el = document.querySelector('[data-param="' + p.name + '"]');
      if (el) { el.value = v; filled = true; }
    });
    if (filled) setTimeout(run, 150);

    $('#capRun').addEventListener('click', run);
    $('#capReset').addEventListener('click', function () {
      $$('#capForm input').forEach(function (el) { el.value = ''; });
      $('#capResult').innerHTML = '';
      $('#capStatus').innerHTML = '';
    });
    $('#capForm').addEventListener('submit', function (e) { e.preventDefault(); run(); });
    $('#capForm').addEventListener('keydown', function (e) {
      if (e.key === 'Enter' && e.target.tagName === 'INPUT') { e.preventDefault(); run(); }
    });

    if (window.FX) window.FX.init();
  }

  document.addEventListener('DOMContentLoaded', boot);
})();
