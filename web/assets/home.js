/* 首页：解析工具 + 能力矩阵 */
(function () {
  'use strict';
  const { $, $$, icon, esc, api, renderHeader, renderFooter, renderAds, toast } = window.UI;

  // 首页默认从顶部进入：刷新、前进/后退时不再沿用浏览器恢复的旧滚动位置。
  if ('scrollRestoration' in history) history.scrollRestoration = 'manual';

  function navigationType() {
    try {
      const nav = performance.getEntriesByType('navigation')[0];
      return nav && nav.type ? nav.type : 'navigate';
    } catch (e) {
      return 'navigate';
    }
  }

  // 只有真正从链接/地址栏进入带锚点的 URL 才允许跳区块；
  // 刷新或历史返回时一律回到页面顶部。
  const initialNavType = navigationType();
  const initialHashID = location.hash.length > 1 ? location.hash.slice(1) : '';
  const honorInitialHash = !!initialHashID && initialNavType === 'navigate';
  // 从能力页「返回」时还原离开前的位置（异步渲染后再滚），而不是跳回顶部。
  const SCROLL_KEY = 'home:scrollY';
  let restoreY = 0;
  try {
    if (initialNavType === 'back_forward') restoreY = Number(sessionStorage.getItem(SCROLL_KEY)) || 0;
  } catch (e) { restoreY = 0; }
  if (!honorInitialHash && !restoreY) window.scrollTo(0, 0);
  function saveScroll() {
    try { sessionStorage.setItem(SCROLL_KEY, String(Math.round(window.scrollY || 0))); } catch (e) { /* 隐私模式 */ }
  }
  window.addEventListener('pagehide', saveScroll);
  document.addEventListener('click', function (e) {
    if (e.target.closest && e.target.closest('a[href^="/cap/"]')) saveScroll();
  }, true);

  let BOOT = null;
  let IFACES = [];
  let CATS = [];
  let BUSY = false;

  // 平台识别规则：命中后按通道路由。chain 是解析通道顺序：
  // 优先该平台专属能力，失败再依次尝试其他通道（小红书有本站自研 + 起零数据两条线，
  // 不会因为一条线路失败就误报「不支持小红书」）。
  const RULES = [
    { re: /(douyin|iesdouyin)\.com|v\.douyin/i, label: '抖音', chain: ['dyjx', 'svparse', 'istvideo'] },
    { re: /kuaishou\.com|v\.kuaishou|gifshow/i, label: '快手', chain: ['ksjx', 'svparse', 'istvideo'] },
    { re: /(bilibili|b23\.tv|bili2233|acg\.tv)/i, label: 'B站', chain: ['bilibili', 'svparse', 'istvideo'] },
    { re: /(weixin|channels|finder|wxapp)/i, label: '视频号', chain: ['wxsph', 'svparse'] },
    { re: /pipix/i, label: '皮皮搞笑', chain: ['pipigx', 'svparse'] },
    { re: /doubao/i, label: '豆包', chain: ['doubao', 'svparse'] },
    { re: /jimeng/i, label: '即梦', chain: ['jimeng', 'svparse'] },
    { re: /dola/i, label: 'Dola', chain: ['dola', 'svparse'] },
    // 小红书：上游聚合通道（svparse）本身不认小红书链接，直接排除；
    // 主通道是本站自研，备用是起零数据（需管理员开启且当日额度未耗尽）。
    { re: /(xiaohongshu|xhslink)/i, label: '小红书', chain: ['xhsjx', 'istxhs'] }
  ];

  // 通道展示名：失败汇总与「正在通过…」提示用
  const CHANNEL_LABEL = {
    dyjx: '抖音解析', ksjx: '快手解析', bilibili: 'B站解析', wxsph: '视频号解析',
    pipigx: '皮皮搞笑解析', doubao: '豆包解析', jimeng: '即梦解析', dola: 'Dola 解析',
    xhsjx: '本站自研通道', istxhs: '起零数据备份', istvideo: '起零数据解析', svparse: '聚合通道'
  };

  const CHIPS = [
    { label: '抖音', slug: 'dyjx', demo: '' },
    { label: '作品数据', slug: 'dytj', demo: 'https://www.douyin.com/video/7699804945230384411' },
    { label: '快手', slug: 'ksjx', demo: 'https://v.kuaishou.com/KAjGG5zb' },
    { label: 'B站', slug: 'bilibili', demo: 'https://www.bilibili.com/video/BV1GJ411x7h7' },
    { label: '视频号', slug: 'wxsph', demo: '' },
    { label: '小红书', slug: 'svparse', demo: '' },
    { label: '即梦', slug: 'jimeng', demo: 'https://jimeng.jianying.com/s/5I-I8pYkPFU/?t=8011' },
    { label: '豆包', slug: 'doubao', demo: '' },
    { label: '聚合解析', slug: 'svparse', demo: '' }
  ];

  const ICON_OF = {
    dyjx: 'video', svparse: 'grid', wxsph: 'video', zjyh: 'video',
    jimeng: 'video', doubao: 'video', ksjx: 'video', bilibili: 'video',
    dydj: 'play', dytj: 'gauge', bbhj: 'users', dola: 'video',
    pipigx: 'video', domailcx: 'link'
  };

  function pick(url) {
    for (const r of RULES) if (r.re.test(url)) {
      return { chain: r.chain.slice(), label: r.label };
    }
    return { chain: ['svparse', 'istvideo'], label: '聚合解析' };
  }

  // 通道是否可用：能力清单里存在（被管理员下线的能力不会出现在清单里）。
  // 清单为空（加载失败）时不拦截，交给服务端返回真实的停用原因。
  function chainAvailable(slug) {
    if (!IFACES.length) return true;
    return IFACES.some(function (it) { return it.slug === slug; });
  }

  function extractUrl(text) {
    // 分享文案常把中文说明直接粘在链接后面；URL 里不会出现裸中文/全角标点，遇到就截断。
    const m = String(text || '').match(/https?:\/\/[^\s　-〿一-鿿＀-￯"'）)】\]]+/);
    let url = m ? m[0] : String(text || '').trim();
    // 分享文案常在链接末尾紧跟中文标点或右括号；它们不是 URL 的一部分。
    return url.replace(/[。！？；：、，…]+$/, '').replace(/[）)\]】》」』”’]+$/, '');
  }

  // ---------- 调用 ----------
  async function call(slug, url) {
    const r = await fetch('/v1/' + slug + '?url=' + encodeURIComponent(url), {
      method: 'GET',
      headers: { 'Accept': 'application/json' }
    });
    const text = await r.text();
    let data = null;
    try { data = JSON.parse(text); } catch (e) { /* 非 JSON */ }

    const remaining = r.headers.get('X-Guest-Remaining');
    const out = { ok: false, media: null, msg: '', code: r.status, remaining };

    const pickMsg = function () {
      if (!data) return '';
      if (typeof data.error === 'string' && data.error) return data.error;
      if (data.error && typeof data.error === 'object') return data.error.message || data.error.code || '';
      return data.message || data.msg || '';
    };

    if (!r.ok) {
      out.msg = pickMsg() || ('接口返回 HTTP ' + r.status);
      out.code = (data && typeof data.code !== 'undefined') ? data.code : r.status;
      return out;
    }
    if (data && typeof data.code !== 'undefined' && Number(data.code) !== 200) {
      out.msg = pickMsg() || '解析失败';
      out.code = data.code;
      return out;
    }
    const media = data && data.data;
    if (!media || (Array.isArray(media) && media.length === 0)) {
      out.msg = '没有解析到内容，可能是链接失效、作品已删除或平台暂不支持';
      out.code = 200;
      return out;
    }
    out.ok = true;
    out.code = 200;
    out.media = Array.isArray(media) ? media[0] : media;
    return out;
  }

  // ---------- 解析 ----------
  async function parse() {
    if (BUSY) return;
    const raw = $('#urlInput').value.trim();
    if (!raw) { $('#urlInput').focus(); toast('先粘贴一个分享链接'); return; }
    const url = extractUrl(raw);
    if (!/^https?:\/\//i.test(url)) { toast('没有识别到有效链接，请粘贴完整分享文案'); return; }

    const target = pick(url);
    // 过滤掉被停用的通道；全被过滤时保留原链，让服务端给出准确原因
    let chain = target.chain.filter(chainAvailable);
    if (!chain.length) chain = target.chain.slice();
    const btn = $('#btnParse');
    const st = $('#parseStatus');
    const wrap = $('#resultWrap');
    BUSY = true;
    btn.disabled = true;
    $('#btnParseText').textContent = '解析中';
    wrap.innerHTML = '';

    try {
      let res = null;
      let usedSlug = '';
      const tried = [];
      for (let i = 0; i < chain.length; i++) {
        const slug = chain[i];
        const chLabel = CHANNEL_LABEL[slug] || slug;
        st.innerHTML = '<div class="parse-loading"><span class="scan-line"></span>' +
          '<span class="spinner"></span><span>正在通过「' + esc(chLabel) + '」解析' +
          (chain.length > 1 ? '（通道 ' + (i + 1) + '/' + chain.length + '）' : '') + '…</span></div>';
        res = await call(slug, url);
        if (res.ok) { usedSlug = slug; break; }
        tried.push(chLabel);
        // 额度/登录/限流类错误换通道也没意义，直接停下
        if (/额度|次数已用完|免费次数|登录|请先|停用|维护/.test(String(res.msg || ''))) break;
        if (i < chain.length - 1) {
          st.innerHTML = '<div class="parse-loading"><span class="spinner"></span>' +
            '<span>「' + esc(chLabel) + '」未成功，正在切换备用通道…</span></div>';
        }
      }
      if (!res || !res.ok) {
        showError(res ? res.msg : '解析失败', res ? res.code : 0, target.label, tried);
        return;
      }

      st.innerHTML = '';
      const usedLabel = CHANNEL_LABEL[usedSlug] || target.label;
      const note = tried.length ? '已自动切换「' + usedLabel + '」解析成功' : res.note;
      window.RENDER.show(wrap, res.media, { sourceLabel: target.label + ' · 已去除水印', note: note });
      wrap.scrollIntoView({ behavior: 'smooth', block: 'start' });
      if (res.remaining !== null) renderQuota(res.remaining);
    } catch (e) {
      showError('网络异常：' + e.message, 0, target.label, []);
    } finally {
      BUSY = false;
      btn.disabled = false;
      $('#btnParseText').textContent = '立即解析';
    }
  }

  function showError(msg, code, label, tried) {
    $('#parseStatus').innerHTML = '';
    const text = String(msg || '');
    const quota = /额度|次数已用完|免费次数/.test(text);
    const config = /网关已暂停|gateway_disabled|上游密钥未配置|尚未配置上游地址|已被管理员停用/.test(text);
    const rate = !quota && !config &&
      (Number(code) === 429 || /频繁|限流|rate limit|too many requests/i.test(text));
    const triedLine = (tried && tried.length)
      ? '已尝试：' + tried.map(function (x) { return esc(x); }).join(' → ') + '。'
      : '';
    const xhsHint = label === '小红书'
      ? '本站小红书有独立解析通道（本站自研 + 起零备份），这次都未成功：可能是链接过期、笔记已删除或平台临时风控。' +
        '其他平台链接不受影响，可稍后重试或重新复制分享文案。' +
        (triedLine ? '（' + triedLine + '）' : '')
      : (/参数.*平台|平台.*参数/.test(text)
        ? '请用 App 里刚复制的完整分享文案（保留链接里的参数）；裸链接、手拼链接或过期短链会被上游拒绝。'
        : '');
    const title = quota ? '今日次数已用完' : config ? '解析服务暂停' : rate ? '上游临时限流' : (label + '链接解析失败');
    const hint = quota
      ? '登录后额度更高，或明天再来。'
      : config
        ? '对应解析通道已被管理员停用或未配置，请在管理后台检查后重试。'
        : rate
          ? '等 1 分钟左右再点一次「立即解析」即可，不用换链接；刚解析过的内容 60 秒内会直接命中缓存。'
          : (xhsHint || (triedLine + '可以换一个平台或稍后重试。'));
    $('#resultWrap').innerHTML =
      '<div class="result-card err">' +
        '<div class="err-ico">' + icon('alert', 22) + '</div>' +
        '<div><div class="err-title">' + title + '</div>' +
          '<div class="err-msg">' + esc(msg) + '</div>' +
          '<div class="err-hint">' + hint + '</div></div>' +
      '</div>';
  }

  function renderQuota(rem) {
    const el = $('#parseQuota');
    if (!el) return;
    const n = Number(rem);
    if (isNaN(n)) { el.textContent = ''; return; }
    const me = BOOT && BOOT.me;
    if (me) {
      el.innerHTML = n > 0 ? '今日还可解析 <b>' + n + '</b> 次' : '今日额度已用完，明天再来';
      return;
    }
    el.innerHTML = n > 0
      ? '游客今日还可解析 <b>' + n + '</b> 次 · <a href="/console" style="color:var(--accent)">登录后额度更高</a>'
      : '今日免费次数已用完 · <a href="/console" style="color:var(--accent)">登录 / 注册</a> 继续解析';
  }

  // ---------- 能力矩阵 ----------
  function capCard(it, wide, demo) {
    const ico = ICON_OF[it.slug] || (it.category === 'data' ? 'gauge' : it.category === 'tool' ? 'tool' : 'video');
    const badge = it.category === 'data'
      ? '<span class="cap-badge data">数据分析</span>'
      : it.category === 'tool'
        ? '<span class="cap-badge tool">实用工具</span>'
        : '';
    // 计费徽标：跟随上游同步状态
    const priceBadge = it.pricingMode === 'paid'
      ? '<span class="cap-badge paid">¥' + (Number(it.price) || 0) + '/' + esc(it.priceUnit || '次') + '</span>'
      : '<span class="cap-badge free">免费</span>';
    const flags = (it.isNew ? '<span class="cap-badge new">新接入</span>' : '') +
      (!it.adapted ? '<span class="cap-badge pending">适配中</span>' : '');
    // 来源徽标：名称带【xxx】=第三方上游；isLocal=本站自研；否则上游转发
    const srcM = /【(.+?)】/.exec(it.name || '');
    const srcBadge = srcM
      ? '<span class="cap-badge src">上游 · ' + esc(srcM[1]) + '</span>'
      : it.isLocal ? '<span class="cap-badge src">本站自研</span>' : '';
    return '<a class="cap-card' + (wide ? ' cap-wide' : '') + '" href="/cap/' + esc(it.slug) + '" data-spot>' +
      '<div class="cap-glow"></div>' +
      '<div class="cap-top"><span class="cap-ico">' + icon(ico, 18) + '</span>' + badge + priceBadge +
        '<span class="cap-arrow">' + icon('arrow', 15) + '</span></div>' +
      '<div class="cap-name">' + esc(it.name) + '</div>' +
      '<div class="cap-desc">' + esc(it.summary || '') + '</div>' +
      (srcBadge ? '<div class="cap-flags">' + srcBadge + '</div>' : '') +
      (flags ? '<div class="cap-flags">' + flags + '</div>' : '') +
      (demo ? '<div class="cap-demo">' + miniSpark() + '</div>' : '') +
      '<div class="cap-foot"><span class="cap-go">立即使用</span>' +
        (it.popularity ? '<span class="cap-heat">' + (it.popularity / 10).toFixed(0) + '% 热度</span>' : '') +
      '</div></a>';
  }

  // 装饰用迷你波形，仅出现在宽卡上
  function miniSpark() {
    const pts = [12, 18, 14, 26, 22, 34, 30, 44, 38, 52, 46, 62];
    const W = 260, H = 56, max = 62;
    const d = pts.map(function (v, i) {
      return (i ? 'L' : 'M') + (i * (W / (pts.length - 1))).toFixed(1) + ' ' + (H - (v / max) * H).toFixed(1);
    }).join(' ');
    return '<svg viewBox="0 0 ' + W + ' ' + H + '" preserveAspectRatio="none" aria-hidden="true">' +
      '<path d="' + d + ' L' + W + ' ' + H + ' L0 ' + H + ' Z" style="fill:rgba(194,65,12,.07)"/>' +
      '<path d="' + d + '" style="fill:none;stroke:var(--accent);stroke-width:1.6;stroke-linecap:round"/></svg>';
  }

  const GROUP_META = [
    { slug: 'parse', title: '视频解析', desc: '粘贴链接即可拿到无水印原画视频、图集与实况照片' },
    { slug: 'data', title: '数据分析', desc: '把作品背后的播放、互动、趋势数据摊开来看' },
    { slug: 'tool', title: '实用工具', desc: '顺手用的小工具，解决偶发需求' }
  ];

  function renderCapabilities() {
    const box = $('#capGrid');
    if (!box) return;
    let html = '';
    GROUP_META.forEach(function (g) {
      const list = IFACES.filter(function (i) { return i.category === g.slug; });
      if (!list.length) return;
      html += '<div class="cap-group" data-reveal>' +
        '<div class="cap-group-head">' +
          '<h3>' + esc(g.title) + '<span class="cap-count">' + list.length + '</span></h3>' +
          '<p>' + esc(g.desc) + '</p>' +
        '</div>' +
        '<div class="cap-grid">' + list.map(function (it) {
          const wide = (it.slug === 'svparse') && list.length >= 3;
          const demo = it.category === 'data' || it.slug === 'svparse';
          return capCard(it, wide, demo);
        }).join('') + '</div></div>';
    });
    box.innerHTML = html || '<div class="empty">暂无可用能力</div>';
  }

  function renderPlatformChips() {
    const box = $('#platformChips');
    if (!box) return;
    box.innerHTML = CHIPS.map(function (c, i) {
      return '<button class="chip chip-sm' + (i === 0 ? ' on' : '') + '" data-idx="' + i + '">' + esc(c.label) + '</button>';
    }).join('');
    box.addEventListener('click', function (e) {
      const b = e.target.closest('.chip');
      if (!b) return;
      $$('#platformChips .chip').forEach(function (x) { x.classList.remove('on'); });
      b.classList.add('on');
      const c = CHIPS[Number(b.getAttribute('data-idx'))];
      if (!c) return;
      if (!c.demo) { toast('把「' + c.label + '」的分享链接粘进来即可'); $('#urlInput').focus(); return; }
      $('#urlInput').value = c.demo;
      $('#urlInput').focus();
    });
  }

  // ---------- 启动 ----------
  async function boot() {
    try {
      BOOT = await api.get('/api/public/bootstrap');
    } catch (e) {
      document.body.innerHTML = '<div style="padding:80px;text-align:center;color:var(--text-3)">服务暂不可用，请稍后刷新</div>';
      return;
    }
    const site = BOOT.site || {};
    renderHeader($('#header'), site, 'home', BOOT.me);
    renderFooter($('#footer'), site);
    renderAds(BOOT.ads);

    if (site.showAnnounce && site.announcement) {
      const a = $('#announce');
      a.className = 'announce';
      a.innerHTML = '<div class="announce-inner"><i class="dot dot-live"></i><span>' +
        esc(site.announcement) + '</span></div>';
    }
    if (site.desc) $('#heroSub').textContent = site.desc;

    CATS = BOOT.categories || [];
    const capsOn = site.capabilitiesEnabled !== false;
    if (!capsOn) {
      const capSec = $('#capabilities');
      if (capSec) capSec.classList.add('hidden');
      const cnt = $('#capCount');
      if (cnt) cnt.textContent = '—';
    } else {
      try {
        const res = await api.get('/api/public/interfaces?limit=300');
        IFACES = res.items || [];
      } catch (e) { IFACES = []; }
      renderCapabilities();
      const cnt = $('#capCount');
      if (cnt) cnt.textContent = String(IFACES.length);
    }

    renderPlatformChips();

    $('#btnParse').addEventListener('click', parse);
    $('#urlInput').addEventListener('keydown', function (e) { if (e.key === 'Enter') parse(); });
    $('#urlInput').addEventListener('paste', function () {
      setTimeout(function () {
        const v = $('#urlInput').value;
        if (v && /^https?:\/\//i.test(extractUrl(v))) parse();
      }, 60);
    });

    const q = new URLSearchParams(location.search).get('url');
    if (q) { $('#urlInput').value = q; parse(); }

    if (window.FX) window.FX.init();

    // 能力区是异步渲染的，锚点要等渲染完再定位。首页默认位置始终是顶部。
    if (restoreY) {
      requestAnimationFrame(function () {
        window.scrollTo(0, Math.min(restoreY, document.documentElement.scrollHeight));
      });
    } else if (honorInitialHash) {
      const target = document.getElementById(initialHashID);
      if (target) setTimeout(function () {
        target.scrollIntoView({ block: 'start' });
      }, 60);
    } else {
      window.scrollTo(0, 0);
    }
  }

  document.addEventListener('DOMContentLoaded', boot);
})();
