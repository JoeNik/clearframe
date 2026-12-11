/* 能力页：通用参数表单 + 音乐能力专用工作台与结果展示 */
(function () {
  'use strict';
  const { $, $$, icon, esc, api, safeHref, renderHeader, renderFooter, renderAds, toast,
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

  // 能力来源：本站自研（isLocal 且无第三方标签）或第三方上游（名称带【xxx】）
  function capSourceTag(it) {
    const m = /【(.+?)】/.exec(it.name || '');
    if (m) return '<span class="tag tag-src">上游：' + esc(m[1]) + '</span>';
    if (it.isLocal) return '<span class="tag tag-src">本站自研</span>';
    return '<span class="tag tag-src">上游转发</span>';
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
      const el = document.querySelector('[data-param="' + CSS.escape(String(p.name)) + '"]');
      const v = el ? el.value.trim() : '';
      if (!v) {
        if (p.required && el) {
          el.classList.add('invalid');
          el.addEventListener('input', function () { el.classList.remove('invalid'); }, { once: true });
          el.focus(); toast('请填写「' + p.name + '」'); return null;
        }
        continue;
      }
      out[p.name] = v;
    }
    if (!Object.keys(out).length) {
      const optional = ps.filter(function (p) { return p.default && p.name !== 'url'; })[0];
      if (optional) {
        const el = document.querySelector('[data-param="' + CSS.escape(String(optional.name)) + '"]');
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
    btn.innerHTML = '<span class="spinner"></span> 执行中';
    st.innerHTML = '';
    wrap.innerHTML = skeletonHTML();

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
      btn.innerHTML = '开始执行';
    }
  }

  function skeletonHTML() {
    return '<div class="skel-card" aria-busy="true" aria-label="正在执行">' +
      '<div class="skel h"></div><div class="skel w8"></div><div class="skel w6"></div>' +
      '<div class="skel block"></div></div>';
  }

  function emptyHTML() {
    return '<div class="cap-empty"><span class="cap-empty-mark">' + icon('bolt', 18) + '</span>' +
      '<div><b>结果会显示在这里</b>填好参数后点「开始执行」，或在输入框里按回车。</div></div>';
  }

  // 返回：站内来源走历史返回（保留上一页滚动位置），外部直达则回到能力清单
  function bindBackButton() {
    const btn = $('#capBack');
    if (!btn) return;
    btn.addEventListener('click', function () {
      let sameOrigin = false;
      try { sameOrigin = !!document.referrer && new URL(document.referrer).origin === location.origin; } catch (e) { /* 忽略 */ }
      if (sameOrigin && history.length > 1) {
        const pushed = (history.state && history.state.musicHist) || 0;
        history.go(-(pushed + 1));
      } else {
        location.href = '/#capabilities';
      }
    });
  }

  function fail(msg, code) {
    $('#capStatus').innerHTML = '';
    const rate = Number(code) === 429 || /频繁|限流|稍后/.test(String(msg));
    const quota = /额度|余额不足|起零数据/.test(String(msg));
    const title = quota ? '上游额度不足' : rate ? '上游临时限流' : '执行失败';
    const hint = quota
      ? '这项能力走第三方上游计费通道，今天额度已用完会自动暂停，明天恢复；站内的「本站自研」能力不受影响，可以先用同类能力替代。'
      : rate
        ? '等 1 分钟左右再点一次「开始执行」即可，不用改参数；刚查过的内容 60 秒内会直接命中缓存。'
        : (code ? '状态码 ' + esc(String(code)) + '　' : '') + '换个参数试试，或稍后重试。';
    $('#capResult').innerHTML =
      '<div class="result-card err"><div class="err-ico">' + icon('alert', 22) + '</div>' +
      '<div><div class="err-title">' + title + '</div>' +
      '<div class="err-msg">' + esc(msg) + '</div>' +
      '<div class="err-hint">' + hint + '</div></div></div>';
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

  // 汽水音乐：搜索 → 单曲（qualities[] 音质档 + 歌词）→ MV
  const QISHUI_MODES = [
    { key: 'search', label: '搜歌', hint: '歌名 / 歌手', icon: 'search', type: 'search',
      input: '搜索关键词', placeholder: '输入歌名或歌手',
      action: '搜索', loading: '正在搜索',
      tip: '输入歌名或歌手，按回车搜索。结果里点「播放」直接试听。' },
    { key: 'song', label: '单曲解析', hint: '录音室 / 无损', icon: 'wave', type: 'music',
      input: '分享链接或曲目 ID', placeholder: '粘贴汽水音乐分享链接或曲目 ID',
      action: '解析', loading: '正在解析音频',
      tip: '支持 qishui.douyin.com 分享链接或曲目 ID，返回录音室 / 无损 / AAC 多档音质与歌词。' },
    { key: 'mv', label: 'MV', hint: '视频档位', icon: 'video', type: 'mv',
      input: '分享链接或曲目 ID', placeholder: '粘贴分享链接或曲目 ID',
      action: '解析 MV', loading: '正在解析 MV',
      tip: '并非每首歌都有 MV；没有时会提示未找到。' }
  ];

  // 音乐来源注册表：以后新增音乐能力，在这里加一条即可
  const MUSIC_SOURCES = [
    { key: 'netease', name: '网易云音乐', match: /网抑云|网易云音乐/, modes: MUSIC_MODES,
      detailType: 'json', quality: MUSIC_QUALITY, slug: '',
      openURL: function (id) { return 'https://music.163.com/song?id=' + encodeURIComponent(id); },
      tryList: [['search', '若把你', '搜《若把你》'], ['song', '865632948', '歌曲 865632948'], ['playlist', '3778678', '歌单 3778678']] },
    { key: 'qishui', name: '汽水音乐', match: /汽水音乐/, modes: QISHUI_MODES,
      detailType: 'music', slug: 'qishui',
      quality: [['hi_res', '录音室'], ['lossless', '无损'], ['highest', '极高'], ['higher', '较高'], ['medium', '标准'], ['low', '低']],
      openURL: null,
      tryList: [['search', '晴天', '搜《晴天》'], ['song', '7676337516358617115', '曲目 7676337516358617115']] }
  ];

  function musicSourceFor(it) {
    if (!it) return null;
    const text = (it.name || '') + ' ' + (it.summary || '');
    return MUSIC_SOURCES.filter(function (s) {
      return (s.slug && s.slug === it.slug) || s.match.test(text);
    })[0] || null;
  }

  // ============ 起零数据 10 个适配页 ============
  // 每项：slug 匹配、kind（决定结果怎么渲染）、字段定义、示例文案。
  // 表单与结果区共用 cap 页骨架，结果区按 kind 出专属版式。
  const IST_ICONS = {
    list: 'users', table: 'gauge', timeline: 'tool', pager: 'gauge',
    image: 'link', calc: 'gauge', schedule: 'calendar', games: 'play',
    weather: 'gauge', oil: 'gauge', boxoffice: 'gauge', news: 'link',
    quake: 'gauge', steamstats: 'gauge', md5: 'tool', ssl: 'tool',
    whois: 'tool', domain: 'tool', ip: 'link', exam: 'users'
  };

  const IST_PAGES = [
    { slug: 'baidutop', kind: 'list', kindLabel: '实时热榜', fields: [],
      empty: '点「立即刷新」拉取当前百度热搜前 50 条。' },
    { slug: 'qqnews', kind: 'list', kindLabel: '新闻热点', fields: [],
      empty: '点「立即刷新」拉取腾讯新闻热点榜。' },
    { slug: 'goldprice', kind: 'table', kindLabel: '贵金属行情', fields: [],
      empty: '点「立即刷新」获取上金所实时行情。' },
    { slug: 'doubanmovie', kind: 'list', kindLabel: '影视口碑榜', fields: [],
      empty: '点「立即刷新」看豆瓣近期口碑榜。' },
    { slug: 'epicfree', kind: 'games', kindLabel: '限免情报',
      fields: [{ name: 'lang', label: '语言', type: 'select', opts: [['cn', '中文'], ['en', '英文']], def: 'cn' }],
      empty: '点「立即刷新」看 Epic 现在免费送什么。' },
    { slug: 'holiday', kind: 'schedule', kindLabel: '放假安排',
      fields: [{ name: 'year', label: '年份', type: 'number', def: String(new Date().getFullYear()), ph: '2014-2027' }],
      empty: '输入年份查全年放假与调休安排。' },
    { slug: 'kuaidi', kind: 'timeline', kindLabel: '快递轨迹',
      fields: [
        { name: 'com', label: '快递公司编码', type: 'text', req: true, ph: 'zhongtong / yunda / shunfeng…' },
        { name: 'num', label: '快递单号', type: 'text', req: true, ph: '粘贴运单号' }
      ],
      empty: '填公司编码和单号，查全程物流轨迹。' },
    { slug: 'foodcal', kind: 'pager', kindLabel: '热量查询',
      fields: [
        { name: 'food', label: '食物名称', type: 'text', req: true, ph: '榴莲、米饭、拿铁…' },
        { name: 'page', label: '页码', type: 'number', def: '1' }
      ],
      empty: '输入食物名查每 100g 热量，支持翻页。' },
    { slug: 'qrcode', kind: 'image', kindLabel: '二维码',
      fields: [{ name: 'text', label: '内容', type: 'textarea', req: true, ph: '链接或任意文本' }],
      empty: '输入链接或文本，生成即用二维码。' },
    { slug: 'fxrate', kind: 'calc', kindLabel: '汇率换算',
      fields: [
        { name: 'price', label: '金额', type: 'number', req: true, ph: '500' },
        { name: 'form', label: '原始币种', type: 'text', req: true, ph: 'USD', def: 'USD' },
        { name: 'to', label: '目标币种', type: 'text', req: true, ph: 'CNY', def: 'CNY' }
      ],
      empty: '填金额和两种币种代码，双向汇率一起出。' },
    // ---- 第二批 20 个 ----
    { slug: 'dyhot', kind: 'list', kindLabel: '抖音热点', fields: [],
      empty: '点「立即刷新」拉取抖音实时热点榜。' },
    { slug: 'bilihot', kind: 'list', kindLabel: 'B站热搜', fields: [],
      empty: '点「立即刷新」拉取 B 站搜索热榜。' },
    { slug: 'kshot', kind: 'list', kindLabel: '快手热榜', fields: [],
      empty: '点「立即刷新」拉取快手实时热榜。' },
    { slug: 'tiebahot', kind: 'list', kindLabel: '贴吧热议', fields: [],
      empty: '点「立即刷新」看贴吧热议话题。' },
    { slug: 'sohot', kind: 'list', kindLabel: '360热搜', fields: [],
      empty: '点「立即刷新」拉取 360 实时热点。' },
    { slug: 'wynews', kind: 'list', kindLabel: '网易新闻', fields: [],
      empty: '点「立即刷新」看网易新闻热点。' },
    { slug: 'weather', kind: 'weather', kindLabel: '实时天气',
      fields: [{ name: 'city', label: '城市', type: 'text', req: true, ph: '长沙' }],
      empty: '输入城市名查实时天气。' },
    { slug: 'oilprice', kind: 'oil', kindLabel: '今日油价',
      fields: [{ name: 'keyword', label: '省份/城市', type: 'text', req: true, ph: '成都' }],
      empty: '输入省份或城市查当地油价。' },
    { slug: 'boxoffice', kind: 'boxoffice', kindLabel: '全球票房', fields: [],
      empty: '点「立即刷新」看全球影史票房榜。' },
    { slug: 'steamfree', kind: 'news', kindLabel: 'Steam喜加一', fields: [],
      empty: '点「立即刷新」看最新 Steam 限免情报。' },
    { slug: 'quake', kind: 'quake', kindLabel: '地震记录',
      fields: [
        { name: 'm', label: '最低震级', type: 'text', ph: '3.1' },
        { name: 'startTime', label: '开始日期', type: 'text', ph: '2024-01-01（留空最近 30 天）' },
        { name: 'endTime', label: '结束日期', type: 'text', ph: '2024-12-31（留空至今天）' },
        { name: 'page', label: '页码', type: 'number', def: '1' }
      ],
      empty: '按震级和时间段查历史地震，留空默认最近 30 天。' },
    { slug: 'steamstats', kind: 'steamstats', kindLabel: 'Steam在线', fields: [],
      empty: '点「立即刷新」看 Steam 当前在线与走势。' },
    { slug: 'md5', kind: 'md5', kindLabel: 'MD5加密',
      fields: [{ name: 'text', label: '内容', type: 'textarea', req: true, ph: '要加密的文本' }],
      empty: '输入文本生成 32 位 MD5 摘要。' },
    { slug: 'sslcert', kind: 'ssl', kindLabel: 'SSL证书',
      fields: [{ name: 'domain', label: '域名', type: 'text', req: true, ph: 'baidu.com' }],
      empty: '输入域名查 HTTPS 证书详情。' },
    { slug: 'whois', kind: 'whois', kindLabel: 'Whois',
      fields: [{ name: 'domain', label: '域名', type: 'text', req: true, ph: 'baidu.com' }],
      empty: '输入域名查 Whois 注册信息。' },
    { slug: 'domaincheck', kind: 'domain', kindLabel: '域名注册',
      fields: [{ name: 'domain', label: '域名', type: 'text', req: true, ph: 'example.com' }],
      empty: '查域名是否可注册、价格与备案支持。' },
    { slug: 'ipquery', kind: 'ip', kindLabel: 'IP归属地',
      fields: [{ name: 'ip', label: 'IP 地址', type: 'text', req: true, ph: '150.255.170.96' }],
      empty: '输入 IPv4 查省市区与经纬度。' },
    { slug: 'university', kind: 'pager', kindLabel: '高校查询',
      fields: [
        { name: 'name', label: '名称/城市', type: 'text', ph: '杭州' },
        { name: 'page', label: '页码', type: 'number', def: '1' }
      ],
      empty: '按名称或城市搜全国高校。' },
    { slug: 'drivingexam', kind: 'exam', kindLabel: '驾考题库',
      fields: [
        { name: 'keyword', label: '题干关键词', type: 'text', req: true, ph: '人行横道' },
        { name: 'page', label: '页码', type: 'number', def: '1' }
      ],
      empty: '按关键词搜驾考题目，带答案解析。' }
  ];

  function istPageFor(it) {
    if (!it) return null;
    return IST_PAGES.filter(function (p) { return p.slug === it.slug; })[0] || null;
  }

  // 表单：按字段定义渲染（select/number/textarea/text），风格与通用表单一致但更紧凑
  function renderIstForm(page) {
    const form = $('#capForm');
    if (!page.fields.length) {
      form.innerHTML = '<div class="cap-noparam">' + icon('check', 16) +
        ' 这项能力不需要参数，点「立即刷新」即可。</div>';
      return;
    }
    form.innerHTML = page.fields.map(function (f) {
      const id = 'ist_' + f.name;
      let ctrl;
      if (f.type === 'select') {
        ctrl = '<select class="input" id="' + id + '" data-param="' + esc(f.name) + '">' +
          f.opts.map(function (o) {
            return '<option value="' + esc(o[0]) + '"' + (f.def === o[0] ? ' selected' : '') + '>' + esc(o[1]) + '</option>';
          }).join('') + '</select>';
      } else if (f.type === 'textarea') {
        ctrl = '<textarea class="input" id="' + id + '" data-param="' + esc(f.name) + '" rows="3" placeholder="' + esc(f.ph || '') + '">' + esc(f.def || '') + '</textarea>';
      } else {
        ctrl = '<input class="input" id="' + id + '" data-param="' + esc(f.name) + '" type="' +
          (f.type === 'number' ? 'number' : 'text') + '" placeholder="' + esc(f.ph || '') + '" value="' + esc(f.def || '') + '">';
      }
      return '<div class="field"><label for="' + id + '">' + esc(f.label) +
        (f.req ? '<span class="req">*</span>' : '<span class="opt">选填</span>') + '</label>' + ctrl + '</div>';
    }).join('');
  }

  function istEmptyHTML(page) {
    return '<div class="cap-empty ist-empty"><span class="cap-empty-mark">' + icon(IST_ICONS[page.kind] || 'gauge', 18) + '</span>' +
      '<div>' + esc(page.empty) + '</div></div>';
  }

  function bindIstRun(page, opts) {
    const btn = $('#capRun');
    if (!btn) return;
    btn.innerHTML = page.fields.length ? '立即查询' : '立即刷新';
    const handler = function (e) {
      if (e) e.preventDefault();
      if (IST.busy) return;
      // 必填校验
      let missing = null;
      page.fields.forEach(function (f) {
        if (!f.req) return;
        const el = document.querySelector('[data-param="' + CSS.escape(f.name) + '"]');
        if (el && !el.value.trim()) {
          el.classList.add('invalid');
          if (!missing) missing = f;
        } else if (el) el.classList.remove('invalid');
      });
      if (missing) {
        failIst('请先填「' + missing.label + '」');
        return;
      }
      IST.busy = true;
      IST.page = page;
      btn.disabled = true;
      btn.innerHTML = '<span class="spinner"></span> 查询中';
      const wrap = $('#capResult');
      wrap.innerHTML = skeletonHTML();
      $('#capStatus').innerHTML = page.kindLabel + ' · 请求中';
      const qs = page.fields.map(function (f) {
        const el = document.querySelector('[data-param="' + CSS.escape(f.name) + '"]');
        return f.name + '=' + encodeURIComponent(el ? el.value.trim() : '');
      }).join('&');
      api.get('/v1/ist/' + page.slug + (qs ? '?' + qs : ''))
        .then(function (d) {
          $('#capStatus').innerHTML = page.kindLabel + ' · 更新于 ' + new Date().toLocaleTimeString('zh-CN') +
            ' <button type="button" class="ist-refresh" data-ist-refresh>刷新</button>';
          wrap.innerHTML = istRender(page, (d.data || {}).items, (d.data || {}));
          if (window.FX) window.FX.init();
        })
        .catch(function (e) {
          $('#capStatus').innerHTML = '';
          const quota = /额度|余额不足|起零数据/.test(String(e.message || ''));
          fail(e.message || '查询失败', quota ? 503 : 0);
        })
        .then(function () {
          IST.busy = false;
          btn.disabled = false;
          btn.innerHTML = page.fields.length ? '立即查询' : '立即刷新';
        });
    };
    IST.run = handler;
    btn.addEventListener('click', handler);
    $('#capForm').addEventListener('submit', handler);
    $('#capForm').addEventListener('keydown', function (e) {
      if (e.key === 'Enter' && e.target.tagName === 'INPUT') { e.preventDefault(); handler(); }
    });
    // 结果区状态行里的小刷新按钮（结果出现后免回滚到表单重新点）
    const statusBox = $('#capStatus');
    if (statusBox) statusBox.addEventListener('click', function (e) {
      if (e.target.closest && e.target.closest('[data-ist-refresh]')) handler();
    });
    // 重置
    const reset = $('#capReset');
    if (reset) reset.addEventListener('click', function () {
      page.fields.forEach(function (f) {
        const el = document.querySelector('[data-param="' + CSS.escape(f.name) + '"]');
        if (el) { el.value = f.def || ''; el.classList.remove('invalid'); }
      });
      wrapReset(page);
    });
    // 没有必填字段的页面（榜单、天气、Steam 等）：进入即自动查询，打开就有数据。
    // 有深链接参数时由调用方触发，避免重复请求消耗额度。
    const auto = !opts || opts.auto !== false;
    if (auto && !page.fields.some(function (f) { return f.req; })) {
      setTimeout(function () { if (!IST.busy) handler(); }, 120);
    }
  }

  function wrapReset(page) {
    $('#capResult').innerHTML = istEmptyHTML(page);
    $('#capStatus').innerHTML = '';
  }

  function failIst(msg) {
    $('#capStatus').innerHTML = '';
    $('#capResult').innerHTML =
      '<div class="result-card err"><div class="err-ico">' + icon('alert', 22) + '</div>' +
      '<div><div class="err-title">还差一点</div><div class="err-msg">' + esc(msg) + '</div></div></div>';
  }

  const IST = { busy: false, page: null };

  // ---------- 各 kind 的结果渲染 ----------

  function istRender(page, items, meta) {
    if (items == null) return istEmptyHTML(page);
    switch (page.kind) {
      case 'list': return istRenderList(page, items);
      case 'table': return istRenderTable(items);
      case 'timeline': return istRenderKuaidi(items);
      case 'pager': return istRenderFood(items, meta);
      case 'image': return istRenderQR(items);
      case 'calc': return istRenderFX(items);
      case 'schedule': return istRenderHoliday(items);
      case 'games': return istRenderGames(items);
      case 'weather': return istRenderWeather(items);
      case 'oil': return istRenderOil(items);
      case 'boxoffice': return istRenderBoxoffice(items);
      case 'news': return istRenderNews(items);
      case 'quake': return istRenderQuake(items, meta);
      case 'steamstats': return istRenderSteam(items);
      case 'md5': return istRenderKV(items, 'MD5 摘要', 'md5');
      case 'ssl': return istRenderSSL(items);
      case 'whois': return istRenderWhois(items);
      case 'domain': return istRenderDomain(items);
      case 'ip': return istRenderIP(items);
      case 'exam': return istRenderExam(items, meta);
      default: return '<pre class="ist-raw">' + esc(JSON.stringify(items, null, 2)) + '</pre>';
    }
  }

  // 天气：主数字是温度
  function istRenderWeather(d) {
    const w = (d && d.weatherData) || {}, c = (d && d.cityData) || {};
    if (!w.temp) return istEmptyHTML(IST.page || { fields: [] });
    return '<div class="ist-weather">' +
      '<div class="ist-weather-head"><span class="ist-weather-city">' + esc(c.name || '') + '</span>' +
      '<span class="ist-weather-prov">' + esc(c.province || '') + '</span></div>' +
      '<div class="ist-weather-main"><b class="ist-weather-temp">' + esc(w.temp) + '°</b>' +
      '<span class="ist-weather-text">' + esc(w.text || '') + ' · 体感 ' + esc(w.feelsLike || '—') + '°</span></div>' +
      '<div class="ist-weather-grid">' +
        istWeatherCell('湿度', (w.humidity || '—') + '%') +
        istWeatherCell('风向', esc(w.windDir || '—') + ' ' + esc(w.windScale || '') + '级') +
        istWeatherCell('降水量', (w.precip || '0') + 'mm') +
        istWeatherCell('能见度', (w.vis || '—') + 'km') +
        istWeatherCell('气压', (w.pressure || '—') + 'hPa') +
        istWeatherCell('云量', (w.cloud || '—') + '%') +
      '</div>' +
      (w.obsTime ? '<div class="ist-foot">观测时间 ' + esc(String(w.obsTime).replace('T', ' ').replace('+08:00', '')) + '</div>' : '') +
      '</div>';
  }
  function istWeatherCell(k, v) {
    return '<div class="ist-weather-cell"><span>' + k + '</span><b>' + v + '</b></div>';
  }

  // 油价：四档数字卡
  function istRenderOil(d) {
    if (!d || !d.p92) return istEmptyHTML(IST.page || { fields: [] });
    const cell = function (label, o, key) {
      if (!o) return '';
      const chg = parseFloat(o.change);
      return '<div class="ist-oil-card"><span class="ist-oil-label">' + label + '</span>' +
        '<b class="ist-oil-price">' + esc(o.price || '—') + '<i>元/L</i></b>' +
        '<span class="ist-oil-chg' + (chg > 0 ? ' up' : chg < 0 ? ' down' : '') + '">' +
        (chg > 0 ? '↑' : chg < 0 ? '↓' : '') + esc(o.change || '0') + '</span></div>';
    };
    return '<div class="ist-oil">' +
      '<div class="ist-oil-head">' + esc(d.name || d.keyword || '') + (d.date ? '<span class="ist-date"> · ' + esc(d.date) + '</span>' : '') + '</div>' +
      '<div class="ist-oil-grid">' + cell('92#', d.p92) + cell('95#', d.p95) + cell('98#', d.p98) + cell('0# 柴油', d.p0) + '</div></div>';
  }

  // 全球票房：rank + 片名 + 亿美元
  function istRenderBoxoffice(items) {
    if (!Array.isArray(items) || !items.length) return istEmptyHTML(IST.page || { fields: [] });
    return '<div class="ist-rank">' + items.map(function (x, i) {
      return '<a class="ist-rank-row" href="' + safeHref('https://movie.douban.com') + '" target="_blank" rel="noopener" style="pointer-events:none">' +
        '<span class="ist-rank-n">' + (i + 1) + '</span>' +
        '<span class="ist-rank-main"><span class="ist-rank-t">' + esc(x.movieName || '') + '</span>' +
        '<span class="ist-rank-d">' + esc(x.releaseTime || '') + ' 年上映</span></span>' +
        '<span class="ist-rank-hot">' + esc(x.box || '—') + ' 亿美元</span></a>';
    }).join('') + '</div>';
  }

  // 资讯流（Steam喜加一）：图卡列表
  function istRenderNews(items) {
    if (!Array.isArray(items) || !items.length) return istEmptyHTML(IST.page || { fields: [] });
    return '<div class="ist-news">' + items.map(function (n) {
      return '<a class="ist-news-item" href="' + safeHref(n.url) + '" target="_blank" rel="noopener" referrerpolicy="no-referrer">' +
        (n.cover ? '<img src="' + safeHref(n.cover) + '" alt="" loading="lazy" referrerpolicy="no-referrer" onerror="this.remove()">' : '') +
        '<span class="ist-news-main"><span class="ist-news-t">' + esc(n.title || '') + '</span>' +
        '<span class="ist-news-d">' + esc((n.desc || '').slice(0, 90)) + '</span></span></a>';
    }).join('') + '</div>';
  }

  // 地震：紧凑表格 + 分页
  function istRenderQuake(d, meta) {
    const list = (d && d.lists) || (Array.isArray(d) ? d : []);
    if (!list.length) return istEmptyHTML(IST.page || { fields: [] });
    const rows = list.map(function (x) {
      const m = parseFloat(x.m);
      return '<tr><td class="ist-quake-m' + (m >= 5 ? ' big' : '') + '">M' + esc(x.m || '') + '</td>' +
        '<td class="mono">' + esc(x.time || '') + '</td>' +
        '<td>' + esc(x.location || '') + '</td>' +
        '<td class="mono">' + esc(x.lat || '') + ', ' + esc(x.long || '') + '</td>' +
        '<td class="mono">' + (x.deph != null ? esc(String(x.deph)) + 'km' : '—') + '</td></tr>';
    }).join('');
    const pager = (d && d.pageCount && Number(d.pageCount) > 1)
      ? '<div class="ist-food-pager">第 ' + esc(String((d && d.currentPage) || 1)) + ' / ' + esc(String(d.pageCount)) + ' 页，共 ' + fmtNum(d.total) + ' 条 · 改页码再查</div>' : '';
    return '<div class="ist-table-wrap"><table class="tbl ist-gold"><thead><tr>' +
      '<th>震级</th><th>时间</th><th>地点</th><th>经纬度</th><th>深度</th>' +
      '</tr></thead><tbody>' + rows + '</tbody></table></div>' + pager;
  }

  // Steam 在线：三个大数字
  function istRenderSteam(d) {
    const s = (d && d.statistics) || {};
    if (s.now == null) return istEmptyHTML(IST.page || { fields: [] });
    const hist = (d && d.histroy) || [];
    const last = hist.length ? hist[hist.length - 1] : null;
    return '<div class="ist-steam">' +
      '<div class="ist-steam-main"><b>' + fmtNum(s.now) + '</b><span>当前在线</span></div>' +
      '<div class="ist-steam-grid">' +
        '<div class="ist-weather-cell"><span>今日峰值</span><b>' + fmtNum(s.max) + '</b></div>' +
        '<div class="ist-weather-cell"><span>今日最低</span><b>' + fmtNum(s.min) + '</b></div>' +
        '<div class="ist-weather-cell"><span>最近采样</span><b>' + (last ? esc(last.time) : '—') + '</b></div>' +
      '</div>' +
      (hist.length ? '<div class="ist-steam-hist mono">' + hist.slice(-12).map(function (h) { return esc(h.time.slice(11, 16)) + ' ' + fmtNum(h.data); }).join(' · ') + '</div>' : '') +
      '</div>';
  }

  // MD5：键值结果
  function istRenderKV(d, label, key) {
    const v = d && (d[key] || d.result);
    if (v == null) return istEmptyHTML(IST.page || { fields: [] });
    return '<div class="ist-kv"><div class="ist-kv-label">' + label + '</div>' +
      '<code class="ist-kv-value mono">' + esc(String(v)) + '</code>' +
      '<button class="btn btn-ghost btn-sm" onclick="navigator.clipboard.writeText(\'' + esc(String(v)) + '\');this.textContent=\'已复制\'">复制</button>' +
      '</div>';
  }

  // SSL 证书：有效期 + 剩余天数
  function istRenderSSL(d) {
    if (!d || !d.valid_time_to) return istEmptyHTML(IST.page || { fields: [] });
    const to = new Date(String(d.valid_time_to).replace(' ', 'T'));
    const days = isNaN(to) ? null : Math.floor((to - Date.now()) / 86400000);
    const subj = d.subject || {};
    return '<div class="ist-kv"><div class="ist-kv-label">' + esc(d.domain || '') + ' 证书状态</div>' +
      '<div class="ist-ssl-days' + (days != null && days < 30 ? ' warn' : '') + '">' +
      (days != null ? (days > 0 ? '剩余 <b>' + days + '</b> 天' : '已过期 <b>' + (-days) + '</b> 天') : '—') + '</div>' +
      '<div class="ist-holiday-list" style="margin-top:10px">' +
        istKVRow('签发者 CN', subj.CN) + istKVRow('组织', subj.O) + istKVRow('序列号', d.serialNumber) +
        istKVRow('生效时间', d.valid_time_from) + istKVRow('到期时间', d.valid_time_to) +
      '</div></div>';
  }
  function istKVRow(k, v) {
    if (v == null || v === '') return '';
    return '<div class="ist-holiday-block"><b>' + k + '</b><span class="mono">' + esc(String(v)) + '</span></div>';
  }

  // Whois：关键字段行
  function istRenderWhois(d) {
    const det = (d && d.detail) || d || {};
    if (!det.domain_name) return istEmptyHTML(IST.page || { fields: [] });
    return '<div class="ist-kv"><div class="ist-kv-label">' + esc(det.domain_name || '') + ' Whois</div>' +
      '<div class="ist-holiday-list">' +
        istKVRow('注册商', det.registrar && (det.registrar.name || det.registrar_url)) +
        istKVRow('注册时间', det.creation_date) + istKVRow('到期时间', det.expiry_date || det.registrar_expiry_date) +
        istKVRow('更新时间', det.updated_date) + istKVRow('注册邮箱', det.registrant_email) +
        istKVRow('域名状态', Array.isArray(det.status) ? det.status.join('；') : det.status) +
      '</div></div>';
  }

  // 域名注册：主判定大字
  function istRenderDomain(d) {
    if (!d || d.available == null) return istEmptyHTML(IST.page || { fields: [] });
    const avail = !!d.available;
    return '<div class="ist-kv"><div class="ist-ssl-days ' + (avail ? '' : 'warn') + '">' +
      (avail ? '<b>可注册</b>' : '<b>已注册</b>') + '</div>' +
      '<div class="ist-holiday-list" style="margin-top:10px">' +
        istKVRow('说明', d.reason || d.describe) +
        istKVRow('价格', d.real_price != null ? '¥' + d.real_price + (d.premium ? '（溢价域名）' : '') : null) +
        istKVRow('续费价', d.fee_renew != null && d.fee_renew > 0 ? '¥' + d.fee_renew : null) +
        istKVRow('支持备案', d.record_support != null ? (d.record_support ? '是' : '否') : null) +
      '</div></div>';
  }

  // IP 归属：地址主视觉
  function istRenderIP(d) {
    if (!d || !d.address) return istEmptyHTML(IST.page || { fields: [] });
    const det = d.address_detail || {}, loc = d.location || {};
    return '<div class="ist-kv"><div class="ist-fx-to" style="font-size:30px">' + esc(d.address) + '</div>' +
      '<div class="ist-holiday-list" style="margin-top:12px">' +
        istKVRow('省份', det.province) + istKVRow('城市', det.city) + istKVRow('区县', det.district) +
        istKVRow('行政区划', det.adcode) + istKVRow('经纬度', loc.lng != null ? loc.lng + ', ' + loc.lat : null) +
      '</div></div>';
  }

  // 驾考题：题卡 + 正确答案高亮
  function istRenderExam(d, meta) {
    const list = (d && d.lists) || (Array.isArray(d) ? d : []);
    if (!list.length) return istEmptyHTML(IST.page || { fields: [] });
    const cards = list.map(function (q) {
      const answers = String(q.answer || '').split(',');
      const opts = (q.option || []).map(function (o) {
        const letter = (o.match(/^[A-Z]/) || [''])[0];
        const hit = answers.indexOf(letter) >= 0;
        return '<div class="ist-exam-opt' + (hit ? ' hit' : '') + '">' + esc(o) + '</div>';
      }).join('');
      return '<div class="ist-exam-card"><div class="ist-exam-q"><span class="ist-exam-sub">' + esc(q.subject || '') + '</span>' +
        esc(q.question || '') + '</div>' + opts + '</div>';
    }).join('');
    const pager = (d && d.pageCount && Number(d.pageCount) > 1)
      ? '<div class="ist-food-pager">第 ' + esc(String((d && d.currentPage) || 1)) + ' / ' + esc(String(d.pageCount)) + ' 页 · 改页码继续刷</div>' : '';
    return cards + pager;
  }

  // 榜单：rank 大数字衬底 + 标题 + 热度。三家榜单字段不同，统一适配。
  function istRenderList(page, items) {
    if (!Array.isArray(items) || !items.length) return istEmptyHTML(page);
    const rows = items.map(function (x, i) {
      if (page.slug === 'baidutop') {
        return istRankRow(x.rank || i + 1, esc(x.title || ''), esc((x.desc || '').slice(0, 90)), esc(x.hot || ''), x.url, x.pic);
      }
      if (page.slug === 'qqnews') {
        const a = x.author || {};
        const meta = [a.name, x.time].filter(Boolean).map(esc).join(' · ');
        const stats = (x.readCount ? '读 ' + fmtNum(x.readCount) : '') + (x.likeCount ? ' · 赞 ' + fmtNum(x.likeCount) : '') + (x.comments ? ' · 评 ' + fmtNum(x.comments) : '');
        return istRankRow(x.ranking || i + 1, esc(x.title || ''), meta + (stats ? '<span class="ist-sub-r">' + esc(stats) + '</span>' : ''),
          '', x.url, x.cover, x.abstract);
      }
      // doubanmovie
      const r = x.rating || {};
      const sub = esc(x.card_subtitle || '');
      return '<a class="ist-rank-row" href="' + safeHref(x.url) + '" target="_blank" rel="noopener" referrerpolicy="no-referrer">' +
        '<span class="ist-rank-n">' + (i + 1) + '</span>' +
        '<span class="ist-rank-main"><span class="ist-rank-t">' + esc(x.title || '') +
        (x.is_new ? '<span class="ist-new">新</span>' : '') + '</span>' +
        '<span class="ist-rank-d">' + sub + '</span></span>' +
        '<span class="ist-rank-score"><b>' + (r.value != null ? r.value : '—') + '</b><i>' + fmtNum(r.count) + ' 人评</i></span></a>';
    });
    return '<div class="ist-rank">' + rows.join('') + '</div>';
  }

  function istRankRow(rank, title, sub, hot, url, pic, abstract) {
    const img = pic ? '<img class="ist-rank-img" src="' + safeHref(pic) + '" alt="" loading="lazy" referrerpolicy="no-referrer" onerror="this.remove()">' : '';
    return '<a class="ist-rank-row" href="' + safeHref(url) + '" target="_blank" rel="noopener" referrerpolicy="no-referrer">' +
      '<span class="ist-rank-n">' + esc(rank) + '</span>' + img +
      '<span class="ist-rank-main"><span class="ist-rank-t">' + title + '</span>' +
      (abstract ? '<span class="ist-rank-d">' + esc(String(abstract).slice(0, 110)) + '</span>' : '') +
      (sub ? '<span class="ist-rank-d">' + sub + '</span>' : '') + '</span>' +
      (hot ? '<span class="ist-rank-hot">' + esc(hot) + '</span>' : '') + '</a>';
  }

  function fmtNum(n) {
    if (n == null || isNaN(Number(n))) return n == null || n === '' ? '' : esc(String(n));
    n = Number(n);
    if (n >= 1e8) return (n / 1e8).toFixed(1) + '亿';
    if (n >= 1e4) return (n / 1e4).toFixed(1) + '万';
    return String(n);
  }

  // 行情表：涨跌幅染色
  function istRenderTable(items) {
    if (!Array.isArray(items) || !items.length) return istEmptyHTML(IST.page || { fields: [] });
    const rows = items.map(function (x) {
      const chg = parseFloat(x.changepercent);
      const cls = chg > 0 ? 'up' : chg < 0 ? 'down' : 'flat';
      return '<tr><td class="ist-gold-name">' + esc(x.title || x.dir || '') + '</td>' +
        '<td class="ist-gold-price">' + esc(x.price || '—') + '</td>' +
        '<td class="ist-chg ' + cls + '">' + (chg > 0 ? '+' : '') + esc(x.changepercent || '0.00') + '%</td>' +
        '<td class="mono">' + esc(x.maxprice || '—') + '</td>' +
        '<td class="mono">' + esc(x.minprice || '—') + '</td>' +
        '<td class="mono">' + esc(x.openingprice || '—') + '</td></tr>';
    }).join('');
    const date = items[0] && items[0].date ? '<span class="ist-date">行情日期 ' + esc(items[0].date) + '</span>' : '';
    return '<div class="ist-table-wrap"><table class="tbl ist-gold"><thead><tr>' +
      '<th>品种</th><th>现价</th><th>涨跌幅</th><th>最高</th><th>最低</th><th>开盘</th>' +
      '</tr></thead><tbody>' + rows + '</tbody></table></div><div class="ist-foot">' + date + '</div>';
  }

  // 物流时间线
  function istRenderKuaidi(d) {
    if (!d || !Array.isArray(d.info)) return istEmptyHTML(IST.page || { fields: [] });
    const stateMap = { '0': '运输中', '1': '已揽收', '2': '疑难件', '3': '已签收', '4': '已退签', '5': '派件中', '8': '清关中', '14': '已拒签' };
    const state = stateMap[String(d.state)] || '未知状态';
    const done = String(d.state) === '3';
    const steps = (d.info || []).map(function (x, i) {
      const last = i === 0;
      return '<li class="ist-step' + (last ? ' now' : '') + '">' +
        '<span class="ist-step-dot"></span>' +
        '<span class="ist-step-time">' + esc(x.time || '') + '</span>' +
        '<span class="ist-step-body">' + esc(x.content || '') + '</span></li>';
    }).join('');
    return '<div class="ist-kuaidi-head"><span class="ist-kuaidi-no mono">' + esc(d.number || '') + '</span>' +
      '<span class="ist-state' + (done ? ' done' : '') + '">' + esc(state) + '</span>' +
      '<span class="ist-kuaidi-co">' + esc(d.company || '') + '</span></div>' +
      '<ol class="ist-steps">' + steps + '</ol>';
  }

  // 食物热量：分页数字卡
  function istRenderFood(d, meta) {
    const list = Array.isArray(d) ? d : (d && d.list) || [];
    if (!list.length) return istEmptyHTML(IST.page || { fields: [] });
    const cards = list.map(function (x) {
      return '<div class="ist-food"><span class="ist-food-name">' + esc(x.name || '') + '</span>' +
        '<span class="ist-food-cal"><b>' + esc(String(x.calorie || '—')) + '</b><i>kcal/100g</i></span></div>';
    }).join('');
    const cur = (meta && meta.currentPage) || (IST.page ? 1 : 1);
    const pages = (meta && meta.pageCount) || '';
    const pager = pages && Number(pages) > 1
      ? '<div class="ist-food-pager">第 ' + esc(String(cur)) + ' / ' + esc(String(pages)) + ' 页，改页码再查一次即可翻页</div>' : '';
    return '<div class="ist-food-grid">' + cards + '</div>' + pager;
  }

  // 二维码：base64 直接出图
  function istRenderQR(d) {
    const b64 = (d && (d.qrcode || d.data || d)) || '';
    let src = '';
    if (typeof b64 === 'string' && b64) {
      src = b64.indexOf('data:') === 0 ? b64 : (b64.indexOf('base64,') >= 0 ? 'data:image/png;base64,' + b64.split('base64,')[1] : 'data:image/png;base64,' + b64);
    }
    if (!src || src === 'data:image/png;base64,') return failIst('上游没有返回二维码图片') || '';
    const val = '';
    return '<div class="ist-qr"><img src="' + safeHref(src) + '" alt="二维码" referrerpolicy="no-referrer">' +
      '<div class="ist-qr-tip">扫码即达；右键或长按图片可保存</div></div>';
  }

  // 汇率：答案数字为主视觉
  function istRenderFX(d) {
    if (!d || d.number2 == null) return istEmptyHTML(IST.page || { fields: [] });
    return '<div class="ist-fx">' +
      '<div class="ist-fx-main"><span class="ist-fx-from">' + esc(String(d.number1 || '')) + ' ' + esc(d.currency1 || '') + '</span>' +
      '<span class="ist-fx-arrow">→</span>' +
      '<b class="ist-fx-to">' + esc(String(d.number2 || '')) + '</b><span class="ist-fx-cur">' + esc(d.currency2 || '') + '</span></div>' +
      ((d.content1 || d.content2) ? '<div class="ist-fx-sub"><span>' + esc(d.content1 || '') + '</span><span>' + esc(d.content2 || '') + '</span></div>' : '') +
      (d.update_time ? '<div class="ist-foot">汇率更新于 ' + esc(d.update_time) + '</div>' : '') +
      '</div>';
  }

  // 节假日：按假期分块
  function istRenderHoliday(d) {
    if (!d) return istEmptyHTML(IST.page || { fields: [] });
    const name = d.name || '';
    let list = d.hoilday || d.holiday || [];
    if (!Array.isArray(list)) list = [list];
    if (typeof list[0] === 'string') {
      return '<div class="ist-holiday"><div class="ist-holiday-year">' + esc(name || (IST.page && IST.page.year) || '') + '</div>' +
        '<div class="ist-holiday-list">' + list.map(function (x) { return '<span class="ist-holiday-item">' + esc(String(x)) + '</span>'; }).join('') + '</div></div>';
    }
    // 对象列表：逐项渲染
    return '<div class="ist-holiday"><div class="ist-holiday-year">' + esc(name) + '</div>' +
      '<div class="ist-holiday-list">' + list.map(function (x) {
        if (x && typeof x === 'object') {
          return '<div class="ist-holiday-block"><b>' + esc(x.name || '') + '</b>' +
            '<span class="mono">' + esc(x.hoilday || x.holiday || x.date || JSON.stringify(x)) + '</span></div>';
        }
        return '<span class="ist-holiday-item">' + esc(String(x)) + '</span>';
      }).join('') + '</div></div>';
  }

  // Epic 限免：图卡
  function istRenderGames(items) {
    if (!Array.isArray(items) || !items.length) return istEmptyHTML(IST.page || { fields: [] });
    return '<div class="ist-games">' + items.map(function (g) {
      const img = (g.images || []).filter(function (i) { return i && i.url; })
        .sort(function (a, b) { return (b.type || '').length - (a.type || '').length; })[0] || {};
      return '<a class="ist-game" href="' + safeHref(g.url) + '" target="_blank" rel="noopener" referrerpolicy="no-referrer">' +
        (img.url ? '<img src="' + safeHref(img.url) + '" alt="" loading="lazy" referrerpolicy="no-referrer" onerror="this.remove()">' : '') +
        '<span class="ist-game-t">' + esc(g.title || '') + '</span>' +
        '<span class="ist-game-d">' + esc((g.description || '').slice(0, 80)) + '</span>' +
        (g.publishDate ? '<span class="ist-game-date">' + esc(g.publishDate) + '</span>' : '') + '</a>';
    }).join('') + '</div>';
  }

  const MUSIC = {
    src: MUSIC_SOURCES[0],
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
    const modes = (MUSIC.src && MUSIC.src.modes) || MUSIC_MODES;
    return modes.filter(function (m) { return m.key === key; })[0] || modes[0];
  }

  function safeURL(u) {
    const s = String(u || '').trim();
    // 页面 CSP 只放行 https 图片/媒体；上游偶尔返回 http，统一升级
    if (/^http:\/\//i.test(s)) return 'https://' + s.slice(7);
    // 只放行 https 与站内相对路径，拦截 javascript:/data: 等危险协议
    if (/^https:\/\//i.test(s) || /^\/(?!\/)/.test(s)) return s;
    return '';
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
    const modes = MUSIC.src.modes.map(function (m) {
      return '<button class="music-mode" type="button" role="tab" aria-selected="false" data-mode="' + m.key + '">' +
        '<span class="music-mode-ico">' + icon(m.icon, 16) + '</span>' +
        '<span class="music-mode-txt"><b>' + esc(m.label) + '</b><small>' + esc(m.hint) + '</small></span>' +
      '</button>';
    }).join('');

    const quality = (MUSIC.src.quality || MUSIC_QUALITY).map(function (q) {
      return '<option value="' + q[0] + '">' + esc(q[1]) + '</option>';
    }).join('');

    const bars = Array.from({ length: 18 }).map(function (_, i) {
      const h = [36, 62, 44, 78, 52, 90, 40, 68, 56, 84, 46, 72, 34, 64, 50, 80, 42, 58][i] || 50;
      return '<i style="height:' + h + '%"></i>';
    }).join('');

    return '<div class="music-deck-head">' +
        '<div class="music-src-switch" role="tablist" aria-label="音乐来源">' +
          MUSIC_SOURCES.filter(function (s) { return !!s.slug; }).map(function (s) {
            const on = s === MUSIC.src;
            return '<button type="button" role="tab" class="music-src' + (on ? ' is-on' : '') + '" aria-selected="' + on + '" data-music-src="' + s.key + '">' +
              icon('wave', 13) + ' ' + esc(s.name) + '</button>';
          }).join('') +
        '</div>' +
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
        (MUSIC.src.tryList || []).map(function (t) {
          return '<button type="button" data-music-act="try" data-try-mode="' + esc(t[0]) + '" data-try-val="' + esc(t[1]) + '">' + esc(t[2]) + '</button>';
        }).join('') +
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
      if (id) p.id = id;
      else if (m.key === 'mv' && /^https?:\/\//i.test(raw)) p.url = raw;
      else { toast('没找到 ID，请粘贴包含 id 的链接，或直接输入数字 ID'); return null; }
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
    const r = await fetch('/v1/' + encodeURIComponent(MUSIC.src.slug || slug) + (qs ? '?' + qs : ''), {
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
        '<div><b>' + esc(label) + '…</b><span>正在请求' + esc(MUSIC.src.name) + '接口</span></div>' +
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
    if (mode.key === 'mv') return musicMvHTML(payload, query);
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

  // MV：按 qualities[] 列出画质档，播放器不带 Referer（抖音系 CDN 会对外站 Referer 返回 403）
  function musicMvHTML(p, query) {
    if (!p || typeof p !== 'object') return musicRawHTML(p);
    const qs = (Array.isArray(p.qualities) ? p.qualities : []).filter(function (q) { return q && q.url; });
    const main = safeURL(p.url || (qs[0] && qs[0].url));
    if (!main) return musicRawHTML(p);
    const chips = qs.map(function (q, i) {
      return '<button type="button" class="music-q' + (i ? '' : ' is-on') + '" data-music-act="mv-quality" data-url="' + esc(safeURL(q.url)) + '">' +
        esc(q.label || q.level || ('档位 ' + (i + 1))) + (q.size_label ? '<small>' + esc(q.size_label) + '</small>' : '') + '</button>';
    }).join('');
    return '<section class="music-sheet music-mv">' +
      '<header class="music-sheet-head"><div><span class="music-overline">MV</span>' +
        '<h2>' + esc(p.name || p.title || query || 'MV') + '</h2>' +
        '<p>' + esc(p.singer || '') + '</p></div></header>' +
      '<video id="musicMv" class="media-video" controls playsinline preload="metadata" referrerpolicy="no-referrer" src="' + esc(main) + '"' +
        (p.cover ? ' poster="' + esc(safeURL(p.cover)) + '"' : '') + '></video>' +
      (chips ? '<div class="music-qbar"><span>画质</span>' + chips + '</div>' : '') +
      '<div class="music-song-actions"><a class="music-btn is-primary" id="musicMvDl" href="' + esc(main) + '" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer">' +
        icon('download', 14) + ' 打开 / 下载 MV</a></div>' +
    '</section>';
  }

  // 多音质档（汽水 qualities[]）：切换时换音源并保留播放进度
  function musicQualityBar(s) {
    const qs = (Array.isArray(s.qualities) ? s.qualities : []).filter(function (q) { return q && q.url; });
    if (qs.length < 2) return '';
    const cur = String(s.url || '');
    return '<div class="music-qbar"><span>音质</span>' + qs.map(function (q) {
      const on = q.url === cur;
      const title = (s.name || 'music') + (s.singer ? ' - ' + s.singer : '') + ' [' + (q.label || q.level || '') + ']';
      return '<button type="button" class="music-q' + (on ? ' is-on' : '') + '" data-music-act="quality"' +
        ' data-url="' + esc(q.url) + '" data-name="' + esc(musicFileName(title, q.url, q.label || q.level)) + '">' +
        esc(q.label || q.level) + (q.size_label ? '<small>' + esc(q.size_label) + '</small>' : '') + '</button>';
    }).join('') + '</div>';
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
    if (s.id != null && MUSIC.src.openURL) {
      actions.push('<a class="music-btn" href="' + esc(MUSIC.src.openURL(String(s.id))) +
        '" target="_blank" rel="noopener">在' + esc(MUSIC.src.name) + '打开</a>');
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
          playerHTML + musicQualityBar(s) +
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
    const res = await musicFetch({ type: MUSIC.src.detailType || 'json', id: key, level: q ? q.value : ((MUSIC.src.quality || MUSIC_QUALITY)[0][0]) });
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
    // 写入一条历史记录：浏览器返回 / 手机侧滑时回到上一层结果，而不是离开页面
    if (MUSIC.stack.length) {
      try {
        const prevH = (history.state && history.state.musicHist) || 0;
        history.pushState({ musicDepth: MUSIC.stack.length, musicHist: prevH + 1 }, '', location.href);
      } catch (e) { /* 忽略 */ }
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
      const srcBtn = e.target.closest('[data-music-src]');
      if (srcBtn) { switchMusicSource(srcBtn.getAttribute('data-music-src')); return; }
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
        if (act === 'try') {
          setMusicMode(tryBtn.getAttribute('data-try-mode'));
          $('#musicQuery').value = tryBtn.getAttribute('data-try-val') || '';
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

    window.addEventListener('popstate', function (ev) {
      const target = (ev.state && ev.state.musicDepth) || 0;
      // 后退：逐层还原到目标深度
      while (MUSIC.stack.length > target) restoreMusicBack();
      // 新搜索清栈后残留的历史条目、或前进到已无快照的层：自动跳过，避免用户空按返回
      if (MUSIC.stack.length < target) history.back();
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
      if (act === 'back') {
        // 页内「返回」与浏览器返回走同一条路径，保持历史栈一致
        if (history.state && history.state.musicDepth) history.back();
        else restoreMusicBack();
        return;
      }
      if (act === 'quality') {
        const a = document.getElementById('musicAudio');
        const u = el.getAttribute('data-url');
        if (a && u) {
          const t = a.currentTime, playing = !a.paused;
          a.removeAttribute('data-audio-failed'); a.hidden = false;
          a.src = musicAudioURL(u);
          a.addEventListener('loadedmetadata', function () { a.currentTime = t; if (playing) a.play().catch(function () {}); }, { once: true });
          const dl = el.closest('.music-song-info') && el.closest('.music-song-info').querySelector('[data-music-download]');
          const name = el.getAttribute('data-name') || 'music';
          if (dl) { dl.href = musicDownloadURL(u, name); dl.setAttribute('download', name); }
          const cp = el.closest('.music-song-info') && el.closest('.music-song-info').querySelector('[data-music-act="copy-url"]');
          if (cp) cp.setAttribute('data-copy', u);
        }
        $$('.music-q', el.parentNode).forEach(function (b) { b.classList.toggle('is-on', b === el); });
        return;
      }
      if (act === 'mv-quality') {
        const v = document.getElementById('musicMv');
        const u = el.getAttribute('data-url');
        if (v && u) { const t = v.currentTime; v.src = u; v.addEventListener('loadedmetadata', function () { v.currentTime = t; v.play().catch(function () {}); }, { once: true }); }
        const dl = document.getElementById('musicMvDl');
        if (dl && u) dl.href = u;
        $$('.music-q', el.parentNode).forEach(function (b) { b.classList.toggle('is-on', b === el); });
        return;
      }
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

  // 统一工作台切换来源：原地重绘，地址同步为对应能力页，刷新 / 分享都能回到同一来源
  function switchMusicSource(key) {
    const next = MUSIC_SOURCES.filter(function (s) { return s.key === key; })[0];
    if (!next || next === MUSIC.src || !next.slug || MUSIC.busy) return;
    MUSIC.src = next;
    MUSIC.stack = []; MUSIC.last = null; MUSIC.tracks = {}; MUSIC.details = {}; MUSIC.ctx = null;
    try { history.replaceState(history.state, '', '/cap/' + encodeURIComponent(next.slug)); } catch (e) { /* 忽略 */ }
    $('#capMusic').innerHTML = musicPageHTML();
    $('#capResult').innerHTML = musicEmptyHTML();
    setMusicMode('search');
    const input = $('#musicQuery');
    if (input) input.focus();
  }

  // 用能力清单补齐各来源的 slug；清单里不存在（未上架）的来源不显示切换按钮
  async function resolveMusicSlugs() {
    try {
      const d = await api.get('/api/public/interfaces');
      let list = d.data || d.items || d.interfaces || d;
      if (!Array.isArray(list)) list = (list && list.items) || [];
      MUSIC_SOURCES.forEach(function (s) {
        if (s === MUSIC.src) return;
        const hit = list.filter(function (it) { return musicSourceFor(it) === s; })[0];
        s.slug = hit ? hit.slug : '';
      });
    } catch (e) { /* 拿不到清单时只显示当前来源 */ }
  }

  async function renderMusicPage() {
    await resolveMusicSlugs();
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

  // 面包屑「首页 / 能力清单」：若是从首页点进来的，直接历史返回，保留原滚动位置
  function bindCrumbBack() {
    let fromHome = false;
    try {
      const ref = document.referrer ? new URL(document.referrer) : null;
      fromHome = !!ref && ref.origin === location.origin && ref.pathname === '/' && history.length > 1;
    } catch (e) { fromHome = false; }
    if (!fromHome) return;
    $$('.crumb a[href="/"], .crumb a[href="/#capabilities"]').forEach(function (a) {
      a.addEventListener('click', function (e) {
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
        e.preventDefault();
        // 用累计压栈数而不是当前栈深，清栈后残留的条目也一并跳过
        const pushed = (history.state && history.state.musicHist) || 0;
        history.go(-(pushed + 1));
      });
    });
  }

  async function boot() {
    bindCrumbBack();
    bindBackButton();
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

    const msrc = musicSourceFor(IT);
    if (msrc) {
      MUSIC.src = msrc;
      if (!msrc.slug) msrc.slug = IT.slug;
      $('#capIco').innerHTML = icon('wave', 22);
      renderMusicPage()
        .then(function () { if (window.FX) window.FX.init(); })
        .catch(function (e) { console.error(e); toast('音乐工作台加载失败，请刷新重试'); });
      return;
    }

    // 起零数据 10 个适配页：专属渲染（榜单大数字、行情表、物流时间线、二维码预览等）
    const istPage = istPageFor(IT);
    if (istPage) {
      $('#capIco').innerHTML = icon(IST_ICONS[istPage.kind] || 'gauge', 22);
      $('#capKind').textContent = istPage.kindLabel;
      renderIstForm(istPage);
      renderDesc();
      $('#capResult').innerHTML = istEmptyHTML(istPage);
      const sp2 = new URLSearchParams(location.search);
      let filled2 = false;
      istPage.fields.forEach(function (f) {
        const v = sp2.get(f.name);
        if (v) {
          const el = document.querySelector('[data-param="' + CSS.escape(f.name) + '"]');
          if (el) { el.value = v; filled2 = true; }
        }
      });
      bindIstRun(istPage, { auto: !filled2 });
      if (filled2) setTimeout(function () { if (IST.run) IST.run(); }, 150);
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
    // 来源标签：本站自研 / 第三方上游（名称里带来源），让用户知道每次调用走的是谁
    tags.push(capSourceTag(IT));
    if (IT.requiresLogin) tags.push('<span class="tag">需登录</span>');
    if (IT.popularity) tags.push('<span class="tag">' + (IT.popularity / 10).toFixed(0) + '% 热度</span>');
    $('#capTags').innerHTML = tags.join('');

    renderForm();
    renderDesc();
    $('#capResult').innerHTML = emptyHTML();
    // 小屏默认收起说明，让结果紧跟在表单下面
    if (window.matchMedia('(max-width: 760px)').matches && $('#capSide')) $('#capSide').open = false;

    // 支持深链接：/cap/dyjx?url=xxx 自动填参并执行
    const sp = new URLSearchParams(location.search);
    let filled = false;
    visibleParams().forEach(function (p) {
      const v = sp.get(p.name);
      if (!v) return;
      const el = document.querySelector('[data-param="' + CSS.escape(String(p.name)) + '"]');
      if (el) { el.value = v; filled = true; }
    });
    if (filled) setTimeout(run, 150);

    $('#capRun').addEventListener('click', run);
    $('#capReset').addEventListener('click', function () {
      $$('#capForm input').forEach(function (el) { el.value = ''; el.classList.remove('invalid'); });
      $('#capResult').innerHTML = emptyHTML();
      $('#capStatus').innerHTML = '';
      const first = $('#capForm input');
      if (first) first.focus();
    });
    $('#capForm').addEventListener('submit', function (e) { e.preventDefault(); run(); });
    $('#capForm').addEventListener('keydown', function (e) {
      if (e.key === 'Enter' && e.target.tagName === 'INPUT') { e.preventDefault(); run(); }
    });

    if (window.FX) window.FX.init();
  }

  document.addEventListener('DOMContentLoaded', boot);
})();
