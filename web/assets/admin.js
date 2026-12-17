/* Admin console */
(function () {
  const { $, $$, icon, esc, api, toast, money, bytes, ms, timeAgo, copy } = window.UI;

  let ME = null;
  let CATS = [];
  let SETTINGS = null;
  let CUR_VIEW = 'overview';
  const IFACES = [];

  const TITLES = {
    overview: '概览', interfaces: '能力管理', categories: '分类管理',
    tts: '音色工坊', settings: '全局设置', ads: '广告位',
    users: '账号管理', activity: '行为监控', logs: '行为监控', data: '导入导出'
  };

  // ============ 通用 UI ============
  // 弹窗与浏览器历史联动：返回键 / 手机侧滑先关闭弹窗，而不是切走分区
  let modalHistory = false;
  let backPending = false; // closeModal 发起的 history.back() 尚未完成
  function pushModalState() {
    try { history.pushState({ admDlg: 1 }, '', location.href); modalHistory = true; } catch (_) {}
  }
  window.addEventListener('popstate', function () {
    if (backPending) {
      // 我们自己撤掉的记录：若期间又打开了新弹窗，此时再补记一条
      backPending = false;
      if ($('#modalRoot').innerHTML.trim() && !modalHistory) pushModalState();
      return;
    }
    if (!modalHistory) return;
    modalHistory = false;
    closeModal(true);
  });

  function modal(title, body, footHTML) {
    const root = $('#modalRoot');
    if (!root.innerHTML.trim() && !modalHistory && !backPending) pushModalState();
    root.innerHTML =
      '<div class="modal-mask" id="mask"><div class="modal">' +
      '<div class="modal-head"><h3>' + esc(title) + '</h3><span class="sp"></span>' +
      '<button class="iconbtn" id="mClose">' + icon('x', 14) + '</button></div>' +
      '<div class="modal-body">' + body + '</div>' +
      '<div class="modal-foot">' + (footHTML || '') + '</div>' +
      '</div></div>';
    $('#mClose').addEventListener('click', closeModal);
    $('#mask').addEventListener('mousedown', function (e) {
      if (e.target.id === 'mask') closeModal();
    });
    document.addEventListener('keydown', escClose);
    return root;
  }
  function escClose(e) { if (e.key === 'Escape') closeModal(); }
  function closeModal(fromPop) {
    if (fromPop !== true && modalHistory) { modalHistory = false; backPending = true; history.back(); }
    if (window.__stopFishPreview) window.__stopFishPreview();
    $('#modalRoot').innerHTML = '';
    document.removeEventListener('keydown', escClose);
  }
  window.__closeModal = closeModal;

  // FishAudio 试听：预置列表与公共音色库共用一支音频，避免叠音；
  // 后台接口按 refId 缓存，同一音色反复试听不会重复消耗额度。
  let FISH_PREVIEW_AUDIO = null;
  let FISH_PREVIEW_BTN = null;
  let FISH_PREVIEW_URL = null;

  function stopFishPreview() {
    if (FISH_PREVIEW_AUDIO) {
      FISH_PREVIEW_AUDIO.pause();
      FISH_PREVIEW_AUDIO = null;
    }
    if (FISH_PREVIEW_URL) {
      URL.revokeObjectURL(FISH_PREVIEW_URL);
      FISH_PREVIEW_URL = null;
    }
    if (FISH_PREVIEW_BTN) {
      FISH_PREVIEW_BTN.textContent = '▶';
      FISH_PREVIEW_BTN.classList.remove('on');
      FISH_PREVIEW_BTN = null;
    }
  }
  window.__stopFishPreview = stopFishPreview;

  async function playFishPreview(btn, refId) {
    if (FISH_PREVIEW_BTN === btn && FISH_PREVIEW_AUDIO) {
      stopFishPreview();
      return;
    }
    stopFishPreview();
    FISH_PREVIEW_BTN = btn;
    btn.textContent = '…';
    btn.classList.add('on');
    try {
      // 试听跟随当前填写的默认模型，避免后台已改免费模型、试听仍按旧的付费模型调用
      const modelEl = $('#adminContent').querySelector('[data-k="fish.defaultModel"]');
      const model = modelEl ? String(modelEl.value || '').trim() : '';
      const res = await fetch('/api/admin/tts/fish-demo?refId=' + encodeURIComponent(refId || '') +
        (model ? '&model=' + encodeURIComponent(model) : ''),
        { credentials: 'same-origin' });
      if (!res.ok) {
        const data = await res.json().catch(function () { return null; });
        throw new Error((data && data.message) || ('试听失败（HTTP ' + res.status + '）'));
      }
      const blob = await res.blob();
      if (FISH_PREVIEW_BTN !== btn) return; // 已经切到别的音色
      FISH_PREVIEW_URL = URL.createObjectURL(blob);
      FISH_PREVIEW_AUDIO = new Audio(FISH_PREVIEW_URL);
      FISH_PREVIEW_AUDIO.addEventListener('ended', stopFishPreview);
      FISH_PREVIEW_AUDIO.addEventListener('error', function () {
        stopFishPreview();
        toast('试听播放失败，请重试', 'err');
      });
      await FISH_PREVIEW_AUDIO.play();
      btn.textContent = '⏸';
    } catch (e) {
      if (FISH_PREVIEW_BTN === btn) stopFishPreview();
      toast(e.message, 'err');
    }
  }

  function field(label, inner, hint) {
    return '<div class="field"><label>' + label + '</label>' + inner +
      (hint ? '<div class="field-hint">' + hint + '</div>' : '') + '</div>';
  }
  function input(k, val, ph, type) {
    return '<input class="input" data-k="' + k + '" type="' + (type || 'text') + '" value="' +
      esc(val == null ? '' : val) + '" placeholder="' + esc(ph || '') + '">';
  }
  function num(k, val, ph) {
    return '<input class="input" data-k="' + k + '" type="number" step="any" value="' +
      (val == null ? '' : val) + '" placeholder="' + esc(ph || '') + '">';
  }
  function sw(k, on, label) {
    return '<label class="switchline" style="margin-bottom:14px"><input type="checkbox" data-k="' + k + '"' +
      (on ? ' checked' : '') + '> ' + esc(label) + '</label>';
  }
  function ta(k, val, ph, rows) {
    return '<textarea class="textarea" data-k="' + k + '" rows="' + (rows || 3) + '" placeholder="' +
      esc(ph || '') + '" style="font-family:var(--mono);font-size:12.5px">' + esc(val || '') + '</textarea>';
  }

  // 收集表单值为对象，支持 a.b 嵌套
  function collect(root) {
    const out = {};
    root.querySelectorAll('[data-k]').forEach(function (el) {
      const k = el.getAttribute('data-k');
      let v;
      if (el.type === 'checkbox') v = el.checked;
      else if (el.type === 'number') v = el.value === '' ? 0 : Number(el.value);
      else v = el.value;
      const parts = k.split('.');
      let cur = out;
      for (let i = 0; i < parts.length - 1; i++) {
        cur[parts[i]] = cur[parts[i]] || {};
        cur = cur[parts[i]];
      }
      cur[parts[parts.length - 1]] = v;
    });
    return out;
  }

  // ============ 登录 ============
  function showLogin() {
    $('#loginView').classList.remove('hidden');
    $('#adminView').classList.add('hidden');
    setTimeout(function () { $('#loginUser').focus(); }, 100);
  }

  function showAdmin() {
    $('#loginView').classList.add('hidden');
    $('#adminView').classList.remove('hidden');
    $('#whoami').innerHTML = '<i class="dot dot-live"></i>' + esc(ME.username);
    $$('#adminNav a').forEach(function (a) {
      const i = a.getAttribute('data-i');
      a.insertAdjacentHTML('afterbegin', icon(i, 15));
    });
    route();
  }

  async function doLogin(e) {
    e.preventDefault();
    const btn = $('#loginBtn');
    const err = $('#loginErr');
    err.textContent = '';
    btn.disabled = true;
    btn.innerHTML = '<span class="spinner"></span> 登录中';
    try {
      const u = await api.post('/api/auth/login', {
        username: $('#loginUser').value.trim(),
        password: $('#loginPass').value
      });
      if (u.role !== 'admin') {
        await api.post('/api/auth/logout', {});
        throw new Error('该账号没有管理权限');
      }
      ME = u;
      showAdmin();
      if (u.mustChangePass) showForcePass();
    } catch (ex) {
      err.textContent = ex.message;
      btn.disabled = false;
      btn.textContent = '登录';
    }
  }

  // ============ 首次登录强制改密 ============
  function showForcePass() {
    if ($('#forcePass')) return;
    const el = document.createElement('div');
    el.id = 'forcePass';
    el.style.cssText = 'position:fixed;inset:0;z-index:999;background:rgba(8,10,14,.75);display:grid;place-items:center;backdrop-filter:blur(4px)';
    el.innerHTML =
      '<div class="panel" style="width:min(430px,92vw);padding:26px">' +
      '<h3 style="margin:0 0 6px;font-size:16px">请先修改默认密码</h3>' +
      '<p style="margin:0 0 16px;font-size:12.5px;color:var(--text-3)">当前账号仍在使用默认密码。修改完成前，后台功能暂不可用。</p>' +
      '<div style="display:grid;gap:10px">' +
      '<input id="fpOld" type="password" class="input" placeholder="当前密码" autocomplete="current-password">' +
      '<input id="fpNew" type="password" class="input" placeholder="新密码（至少 8 位）" autocomplete="new-password">' +
      '<input id="fpNew2" type="password" class="input" placeholder="再次输入新密码" autocomplete="new-password">' +
      '<div id="fpErr" style="font-size:12px;color:var(--red);min-height:16px"></div>' +
      '<button id="fpSave" class="btn btn-primary">确认修改并继续</button>' +
      '</div></div>';
    document.body.appendChild(el);
    setTimeout(function () { $('#fpOld').focus(); }, 100);
    $('#fpSave').addEventListener('click', async function () {
      const o = $('#fpOld').value, n = $('#fpNew').value, n2 = $('#fpNew2').value;
      const errEl = $('#fpErr');
      if (!o || !n) { errEl.textContent = '请填写当前密码与新密码'; return; }
      if (n.length < 8) { errEl.textContent = '新密码至少 8 位'; return; }
      if (n !== n2) { errEl.textContent = '两次输入的新密码不一致'; return; }
      const btn = $('#fpSave');
      btn.disabled = true; btn.innerHTML = '<span class="spinner"></span> 提交中';
      try {
        await api.post('/api/auth/password', { old: o, new: n });
        toast('密码已修改，正在进入后台…', 'ok');
        setTimeout(function () { location.reload(); }, 700);
      } catch (ex) {
        errEl.textContent = ex.message || '修改失败';
        btn.disabled = false; btn.textContent = '确认修改并继续';
      }
    });
  }

  // ============ 路由 ============
  function route() {
    let v = location.hash.replace(/^#\/?/, '') || 'overview';
    if (v === 'logs') v = 'activity'; // 旧书签兼容
    if (!TITLES[v]) v = 'overview';
    CUR_VIEW = v;
    $('#pageTitle').textContent = TITLES[v];
    const quickAdd = $('#btnQuickAdd');
    if (quickAdd) quickAdd.style.display = (v === 'overview' || v === 'interfaces') ? '' : 'none';
    $$('#adminNav a').forEach(function (a) {
      a.classList.toggle('on', a.getAttribute('data-v') === v);
    });
    $('#adminContent').innerHTML = '<div class="skeleton" style="height:120px"></div>';
    VIEWS[v]();
  }

  // ============ 概览 ============
  async function viewOverview() {
    let d;
    try { d = await api.get('/api/admin/overview'); }
    catch (e) { $('#adminContent').innerHTML = '<div class="empty">' + esc(e.message) + '</div>'; return; }
    const s = d.stats || {};
    $('#adminContent').innerHTML =
      '<div class="stat-grid">' +
      stat('接口总数', s.total, s.online + ' 个在线', false) +
      stat('免费接口', s.free, s.paid + ' 个收费', true) +
      stat('今日调用', (s.today || 0).toLocaleString('en-US'), '累计 ' + (s.calls || 0).toLocaleString('en-US'), false) +
      stat('账号数', d.users, '含管理员', false) +
      '</div>' +
      '<div style="display:grid;grid-template-columns:1.6fr 1fr;gap:14px;align-items:start" class="ov-grid">' +
      '<div class="panel"><div class="panel-head"><h3>最近请求</h3><span class="sp"></span>' +
      '<a class="btn btn-quiet btn-sm" href="#/activity">全部</a></div>' +
      '<div class="table-wrap" style="border:0;border-radius:0">' +
      '<table class="tbl"><thead><tr><th>时间</th><th>方法</th><th>路径</th><th>状态</th><th>耗时</th></tr></thead><tbody>' +
      (d.recentLogs || []).map(function (l) {
        return '<tr><td class="mono" style="font-size:11.5px;color:var(--text-3)">' +
          new Date(l.ts).toLocaleTimeString('zh-CN') + '</td>' +
          '<td class="mono" style="font-size:11.5px">' + esc(l.method) + '</td>' +
          '<td class="mono" style="font-size:11.5px;color:var(--text-2)">' + esc(l.path) + '</td>' +
          '<td><span style="font-family:var(--mono);font-size:11.5px;color:' +
          (l.status < 400 ? 'var(--green)' : 'var(--red)') + '">' + l.status + '</span></td>' +
          '<td class="mono" style="font-size:11.5px;color:var(--text-3)">' + l.ms + 'ms</td></tr>';
      }).join('') + '</tbody></table></div></div>' +
      '<div style="display:flex;flex-direction:column;gap:14px">' +
      '<div class="panel"><div class="panel-head"><h3>音色工坊</h3></div><div class="panel-body">' +
      '<div class="kv"><span>音色样本</span><b>' + d.voices + ' 个 · ' + bytes(d.voiceBytes) + '</b></div>' +
      '<div class="kv"><span>合成记录</span><b>' + d.renders + ' 条 · ' + bytes(d.renderBytes) + '</b></div>' +
      '<div class="kv"><span>服务密钥</span><b>' +
      (SETTINGS && SETTINGS.tts.apiKey ? '<span style="color:var(--green)">已配置</span>' : '<span style="color:var(--red)">未配置</span>') +
      '</b></div>' +
      '<a class="btn btn-ghost btn-sm btn-block" href="#/tts" style="margin-top:14px">前往配置</a>' +
      '</div></div>' +
      '<div class="panel"><div class="panel-head"><h3>快捷操作</h3></div><div class="panel-body" ' +
      'style="display:flex;flex-direction:column;gap:8px">' +
      '<button class="btn btn-ghost btn-sm" id="qaAdd">新增能力</button>' +
      '<a class="btn btn-ghost btn-sm" href="#/settings">修改站点信息</a>' +
      '<a class="btn btn-ghost btn-sm" href="#/ads">管理广告位</a>' +
      '</div></div>' +
      '</div></div>';

    $('#qaAdd').addEventListener('click', function () { openIfaceEditor(null); });
  }

  function stat(k, v, s, accent) {
    return '<div class="stat"><div class="k">' + esc(k) + '</div>' +
      '<div class="v' + (accent ? ' accent' : '') + '">' + (v == null ? '—' : v) + '</div>' +
      '<div class="s">' + esc(s || '') + '</div></div>';
  }

  // ============ 接口管理 ============
  async function viewInterfaces() {
    let res;
    try { res = await api.get('/api/admin/interfaces?limit=500'); }
    catch (e) { $('#adminContent').innerHTML = '<div class="empty">' + esc(e.message) + '</div>'; return; }
    IFACES.length = 0;
    (res.items || []).forEach(function (x) { IFACES.push(x); });

    $('#adminContent').innerHTML =
      '<div class="toolbar">' +
      '<div class="searchbox"><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.2-3.2"/></svg>' +
      '<input id="admSearch" placeholder="搜索名称 / 路径 / 标签"></div>' +
      '<select class="select" id="admStatus" style="width:130px"><option value="">全部状态</option>' +
      '<option value="online">已上线</option><option value="offline">已下线</option>' +
      '<option value="maintenance">维护中</option></select>' +
      '<select class="select" id="admPay" style="width:118px"><option value="">全部计费</option>' +
      '<option value="free">免费</option><option value="paid">收费</option></select>' +
      '<select class="select" id="admCat" style="width:150px"><option value="">全部分类</option>' +
      CATS.map(function (c) { return '<option value="' + esc(c.slug) + '">' + esc(c.name) + '</option>'; }).join('') +
      '</select>' +
      '<select class="select" id="admSrc" style="width:150px"><option value="">全部来源</option>' +
      '<option value="local">本站自研</option>' +
      '<option value="istero">起零数据</option>' +
      '<option value="upstream">上游转发</option></select>' +
      '<span style="margin-left:auto;font-family:var(--mono);font-size:12px;color:var(--text-3)" id="admCount"></span>' +
      '<button class="btn btn-ghost btn-sm" id="admSync" title="从上游接口市场拉取最新清单">' +
        icon('download', 14) + ' 从上游同步</button>' +
      '<button class="btn btn-primary btn-sm" id="admAdd">' + icon('plus', 14) + ' 新增能力</button>' +
      '</div>' +
      '<div class="table-wrap"><table class="tbl" id="admTable"><thead><tr>' +
      '<th>接口</th><th style="width:100px">分类</th><th style="width:180px">路径</th>' +
      '<th style="width:168px">计费</th><th style="width:72px">需登录</th>' +
      '<th style="width:76px">上线</th><th style="width:92px"></th>' +
      '</tr></thead><tbody id="admBody"></tbody></table></div>';

    renderIfaceRows();
    $('#admSearch').addEventListener('input', renderIfaceRows);
    $('#admStatus').addEventListener('change', renderIfaceRows);
    $('#admPay').addEventListener('change', renderIfaceRows);
    $('#admCat').addEventListener('change', renderIfaceRows);
    $('#admSrc').addEventListener('change', renderIfaceRows);
    const syncBtn = $('#admSync');
    if (syncBtn) {
      syncBtn.addEventListener('click', async function () {
        if (!window.confirm('将从上游接口市场拉取接口清单：同名接口会更新；上游已下架的接口会从本地删除；上游已收费的接口会自动下线。继续？')) return;
        syncBtn.disabled = true;
        syncBtn.innerHTML = '<span class="spinner"></span> 同步中';
        try {
          const r = await api.post('/api/admin/sync', {});
          const warns = (r.warnings || []).filter(Boolean);
          const bits = [];
          if ((r.removed || []).length) bits.push('删除 ' + r.removed.length + ' 个已下架接口');
          if ((r.offlined || []).length) bits.push('下线 ' + r.offlined.length + ' 个收费接口');
          const summary = '已同步 ' + r.synced + ' 个接口' + (bits.length ? ' · ' + bits.join(' · ') : '');
          if (warns.length) {
            // 上游转收费、下架删除等联动提醒需要管理员看到，直接展示内容
            toast(summary + ' · ' + warns.slice(0, 3).join('；') + (warns.length > 3 ? ' 等 ' + warns.length + ' 条' : ''), 'warn', 6000);
          } else {
            toast(summary, 'ok');
          }
          viewInterfaces();
        } catch (e) {
          toast(e.message || '同步失败', 'error');
          syncBtn.disabled = false;
          syncBtn.innerHTML = '从上游同步';
        }
      });
    }

    $('#admAdd').addEventListener('click', function () { openIfaceEditor(null); });
    bindIfaceTable();
  }

  // ifaceSource 判定能力来源：名称带【xxx】=第三方上游（取括号内做展示）；isLocal=本站自研；其余=上游转发
  function ifaceSource(it) {
    const m = /【(.+?)】/.exec(it.name || '');
    if (m) return { key: 'upstream3rd', label: m[1], raw: 'upstream3rd' };
    if (it.isLocal) return { key: 'local', label: '本站自研', raw: 'local' };
    return { key: 'upstream', label: '上游转发', raw: 'upstream' };
  }

  function filteredIfaces() {
    const q = ($('#admSearch') ? $('#admSearch').value : '').trim().toLowerCase();
    const st = $('#admStatus') ? $('#admStatus').value : '';
    const pay = $('#admPay') ? $('#admPay').value : '';
    const cat = $('#admCat') ? $('#admCat').value : '';
    const src = $('#admSrc') ? $('#admSrc').value : '';
    return IFACES.filter(function (x) {
      if (st && x.status !== st) return false;
      if (pay && (x.pricingMode === 'paid') !== (pay === 'paid')) return false;
      if (cat && x.category !== cat) return false;
      if (src) {
        // istero 筛选项命中所有带第三方来源标签的接口；local 只命中本站自研；upstream 命中上游转发
        const s = ifaceSource(x);
        if (src === 'local' && s.key !== 'local') return false;
        if (src === 'istero' && s.key !== 'upstream3rd') return false;
        if (src === 'upstream' && s.key !== 'upstream') return false;
      }
      if (q) {
        const hay = (x.name + ' ' + x.slug + ' ' + x.path + ' ' + (x.tags || []).join(' ') +
          (x.isNew ? ' 新接口' : '') + (x.adapted ? '' : ' 未适配') + ' ' + ifaceSource(x).label).toLowerCase();
        if (hay.indexOf(q) < 0) return false;
      }
      return true;
    });
  }

  function renderIfaceRows() {
    const list = filteredIfaces();
    $('#admCount').textContent = list.length + ' / ' + IFACES.length;
    const body = $('#admBody');
    if (!list.length) {
      body.innerHTML = '<tr><td colspan="7"><div class="empty" style="border:0;padding:40px">没有匹配的接口</div></td></tr>';
      return;
    }
    body.innerHTML = list.map(function (it) {
      const paid = it.pricingMode === 'paid';
      // 上游计费状态快照（由「从上游同步」写入，仅供对照，不影响本地计费）
      const upTxt = it.upstreamPricing === 'paid'
        ? '收费 ¥' + money(it.upstreamPrice) + '/' + esc(it.upstreamPriceUnit || '次')
        : it.upstreamPricing === 'free' ? '免费' : '未同步';
      const upColor = it.upstreamPricing === 'paid' ? 'var(--amber)'
        : it.upstreamPricing === 'free' ? 'var(--green)' : 'var(--text-3)';
      const flags = (it.isNew ? '<span class="tag tag-accent" style="height:18px;font-size:10px;margin-right:5px">新接口</span>' : '') +
        (!it.adapted ? '<span class="tag tag-warn" style="height:18px;font-size:10px">未适配</span>' : '');
      const src = ifaceSource(it);
      const srcTag = '<span class="tag ' + (src.key === 'local' ? 'tag-free' : 'tag-src-adm') +
        '" style="height:18px;font-size:10px;margin-right:5px" title="能力来源">' + esc(src.label) + '</span>';
      return '<tr data-id="' + it.id + '">' +
        '<td><div style="display:flex;align-items:center;gap:5px;font-size:13.5px;color:var(--text);font-weight:500">' +
        esc(it.name) + srcTag + flags + '</div>' +
        '<div class="mono" style="font-size:11px;color:var(--text-3)">' + esc(it.slug) + '</div></td>' +
        '<td style="font-size:12.5px">' + esc(catName(it.category)) + '</td>' +
        '<td><div class="mono" style="font-size:11px;color:var(--text-2)"><span style="color:var(--accent)">' +
        esc(it.method) + '</span> ' + esc(it.path) + '</div></td>' +
        '<td><div style="display:flex;flex-direction:column;gap:3px;align-items:flex-start">' +
        '<div style="display:flex;align-items:center;gap:7px">' +
        '<label class="switch" title="切换免费 / 收费"><input type="checkbox" data-t="paid"' + (paid ? ' checked' : '') + '><i></i></label>' +
        '<span class="mono" data-price-span style="font-size:10.5px;white-space:nowrap;color:' + (paid ? 'var(--amber)' : 'var(--green)') + '">' +
        (paid ? '¥' + money(it.price) + '/' + esc(it.priceUnit) : '免费') + '</span></div>' +
        '<span class="mono" style="font-size:10px;white-space:nowrap;color:' + upColor + '" title="上游计费状态，由「从上游同步」更新，不影响本地设置">上游: ' + upTxt + '</span>' +
        '</div></td>' +
        '<td><label class="switch"><input type="checkbox" data-t="login"' + (it.requiresLogin ? ' checked' : '') + '><i></i></label></td>' +
        '<td><label class="switch"><input type="checkbox" data-t="online"' + (it.status === 'online' ? ' checked' : '') + '><i></i></label></td>' +
        '<td><div class="tbl-actions">' +
        '<button class="iconbtn" data-act="adapt" title="' + (it.adapted ? '标记为未适配' : '标记为已适配') + '">' +
        icon(it.adapted ? 'x' : 'check', 12) + '</button>' +
        '<button class="iconbtn" data-act="edit" title="编辑">' + icon('edit', 12) + '</button>' +
        '<button class="iconbtn" data-act="view" title="查看文档">' + icon('link', 12) + '</button>' +
        '<button class="iconbtn danger" data-act="del" title="删除">' + icon('trash', 12) + '</button>' +
        '</div></td></tr>';
    }).join('');
  }

  function bindIfaceTable() {
    const body = $('#admBody');
    body.addEventListener('change', async function (e) {
      const cb = e.target.closest('input[data-t]');
      if (!cb) return;
      const tr = cb.closest('tr');
      const id = Number(tr.getAttribute('data-id'));
      const kind = cb.getAttribute('data-t');
      const patch = {};
      if (kind === 'online') patch.status = cb.checked ? 'online' : 'offline';
      else if (kind === 'paid') patch.pricingMode = cb.checked ? 'paid' : 'free';
      else if (kind === 'login') patch.requiresLogin = cb.checked;

      cb.disabled = true;
      try {
        const res = await api.patch('/api/admin/interfaces/' + id, patch);
        const idx = IFACES.findIndex(function (x) { return x.id === id; });
        if (idx >= 0) IFACES[idx] = res.interface;
        const it = res.interface;
        if (kind === 'paid') {
          const span = tr.querySelector('[data-price-span]');
          span.textContent = it.pricingMode === 'paid' ? '¥' + money(it.price) + '/' + it.priceUnit : '免费';
          span.style.color = it.pricingMode === 'paid' ? 'var(--amber)' : 'var(--green)';
        }
        toast('已更新', 'ok');
      } catch (ex) {
        cb.checked = !cb.checked;
        toast(ex.message, 'err');
      }
      cb.disabled = false;
    });

    body.addEventListener('click', async function (e) {
      const b = e.target.closest('[data-act]');
      if (!b) return;
      const tr = b.closest('tr');
      const id = Number(tr.getAttribute('data-id'));
      const it = IFACES.find(function (x) { return x.id === id; });
      const act = b.getAttribute('data-act');
      if (act === 'edit') openIfaceEditor(it);
      else if (act === 'adapt') {
        try {
          const res = await api.patch('/api/admin/interfaces/' + id, { adapted: !it.adapted });
          const idx = IFACES.findIndex(function (x) { return x.id === id; });
          if (idx >= 0) IFACES[idx] = res.interface;
          renderIfaceRows();
          toast(res.interface.adapted ? '已标记为适配完成' : '已标记为未适配', 'ok');
        } catch (ex) { toast(ex.message, 'err'); }
      }
      else if (act === 'view') window.open('/interface/' + encodeURIComponent(it.slug), '_blank');
      else if (act === 'del') {
        if (!confirm('确定删除接口「' + it.name + '」？此操作不可恢复。')) return;
        try {
          await api.del('/api/admin/interfaces/' + id);
          const idx = IFACES.findIndex(function (x) { return x.id === id; });
          IFACES.splice(idx, 1);
          renderIfaceRows();
          toast('已删除', 'ok');
        } catch (ex) { toast(ex.message, 'err'); }
      }
    });
  }

  function paramRowHTML(p) {
    const types = ['string', 'integer', 'number', 'boolean', 'array', 'object'];
    return '<div class="param-row" data-row>' +
      '<input data-f="name" placeholder="参数名" value="' + esc(p.name || '') + '">' +
      '<select data-f="type">' + types.map(function (t) {
        return '<option value="' + t + '"' + ((p.type || 'string') === t ? ' selected' : '') + '>' + t + '</option>';
      }).join('') + '</select>' +
      '<label style="display:flex;align-items:center;justify-content:center;height:32px">' +
      '<input type="checkbox" data-f="required"' + (p.required ? ' checked' : '') + ' title="必填"></label>' +
      '<input data-f="default" placeholder="默认值" value="' + esc(p.default || '') + '">' +
      '<input data-f="desc" placeholder="说明" value="' + esc(p.desc || '') + '">' +
      '<button class="iconbtn danger" data-delrow>' + icon('x', 11) + '</button>' +
      '</div>';
  }

  function openIfaceEditor(it) {
    const isNew = !it;
    const d = it || {
      name: '', slug: '', category: CATS.length ? CATS[0].slug : 'chat', method: 'POST',
      path: '/v1/', summary: '', description: '', params: [], bodyExample: '', responseExample: '',
      pricingMode: 'free', price: 0, priceUnit: '次', freeQuota: 0, requiresLogin: false,
      status: 'online', latencyMs: 0, popularity: 0, tags: [], sort: 0, isLocal: true
    };

    const body =
      '<div class="form-grid">' +
      '<div class="full">' + field('接口名称 <span class="req">*</span>', input('name', d.name, '例如：GPT-4o mini 对话')) + '</div>' +
      field('接口标识 slug <span class="req">*</span>', input('slug', d.slug, 'chat-gpt-4o-mini'),
        '用于 URL，只能包含字母、数字与短横线') +
      field('分类', '<select class="select" data-k="category">' + CATS.map(function (c) {
        return '<option value="' + esc(c.slug) + '"' + (d.category === c.slug ? ' selected' : '') + '>' + esc(c.name) + '</option>';
      }).join('') + '</select>') +
      field('请求方法', '<select class="select" data-k="method">' +
        ['POST', 'GET', 'PUT', 'PATCH', 'DELETE'].map(function (m) {
          return '<option' + (d.method === m ? ' selected' : '') + '>' + m + '</option>';
        }).join('') + '</select>') +
      '<div class="full">' + field('对外路径 <span class="req">*</span>', input('path', d.path, '/v1/chat/completions'),
        '客户端调用的地址，必须以 /v1/ 开头，网关按此路径匹配') + '</div>' +
      field('上游路径', input('upstreamPath', d.upstreamPath, '留空自动推导'),
        '留空 = 上游地址 + 上游前缀 + 去掉 /v1 的路径') +
      field('上游方法', input('upstreamMethod', d.upstreamMethod, '留空同对外方法')) +
      '<div class="full">' + field('一句话简介', input('summary', d.summary, '展示在卡片与列表上，建议 20~40 字')) + '</div>' +
      '<div class="full">' + field('详细说明', ta('description', d.description, '支持空行分段，会渲染为多个段落', 4)) + '</div>' +
      '</div>' +
      '<div style="border-top:1px solid var(--line);margin:6px 0 18px"></div>' +
      '<div class="form-grid">' +
      field('计费模式', '<select class="select" data-k="pricingMode">' +
        '<option value="free"' + (d.pricingMode === 'free' ? ' selected' : '') + '>免费</option>' +
        '<option value="paid"' + (d.pricingMode === 'paid' ? ' selected' : '') + '>收费</option></select>') +
      field('单价', num('price', d.price, '0.0015')) +
      field('计价单位', input('priceUnit', d.priceUnit, '千 tokens / 次 / 张 / 条')) +
      (d.upstreamPricing
        ? '<div class="full">' + field('上游计费状态（只读，随「从上游同步」更新）',
          '<div style="font-size:12.5px;color:var(--text-2);padding:7px 0">上游' +
          (d.upstreamPricing === 'paid'
            ? '收费 ¥' + money(d.upstreamPrice) + ' / ' + esc(d.upstreamPriceUnit || '次')
            : '免费') + '　<span class="mono" style="font-size:11px;color:var(--text-3)">本站计费设置独立于此，同步不会覆盖</span></div>') + '</div>'
        : '') +
      field('免费额度', num('freeQuota', d.freeQuota, '0 表示无免费额度')) +
      field('平均延迟 (ms)', num('latencyMs', d.latencyMs, '620')) +
      field('排序权重', num('sort', d.sort, '数字越小越靠前')) +
      '<div class="full">' + field('标签（英文逗号分隔）', input('tagsRaw', (d.tags || []).join(','), 'OpenAI 兼容, 流式')) + '</div>' +
      '</div>' +
      '<div style="display:flex;gap:28px;flex-wrap:wrap;margin-bottom:8px">' +
      '<label class="switchline"><input type="checkbox" data-k="requiresLogin"' + (d.requiresLogin ? ' checked' : '') + '> 需要登录才能调用</label>' +
      '<label class="switchline"><input type="checkbox" data-k="isLocal"' + (d.isLocal ? ' checked' : '') + '> 本地能力（不参与上游同步，不会被同步删除）</label>' +
      '<label class="switchline">状态：<select class="select" data-k="status" style="width:110px;height:30px">' +
      '<option value="online"' + (d.status === 'online' ? ' selected' : '') + '>已上线</option>' +
      '<option value="offline"' + (d.status === 'offline' ? ' selected' : '') + '>已下线</option>' +
      '<option value="maintenance"' + (d.status === 'maintenance' ? ' selected' : '') + '>维护中</option></select></label>' +
      '</div>' +
      '<div style="border-top:1px solid var(--line);margin:18px 0"></div>' +
      '<div style="display:flex;align-items:center;gap:10px;margin-bottom:10px">' +
      '<h4 style="font-size:13px">请求参数</h4><span class="sp" style="flex:1"></span>' +
      '<button class="btn btn-ghost btn-xs" id="addParam">' + icon('plus', 12) + ' 添加参数</button></div>' +
      '<div id="paramList">' + (d.params || []).map(paramRowHTML).join('') + '</div>' +
      '<div style="border-top:1px solid var(--line);margin:18px 0"></div>' +
      field('请求体示例 (JSON)', ta('bodyExample', d.bodyExample, '{\n  "model": "gpt-4o-mini"\n}', 6)) +
      field('响应示例', ta('responseExample', d.responseExample, '{\n  "id": "chatcmpl-..."\n}', 6));

    modal(isNew ? '新增能力' : '编辑接口', body,
      '<button class="btn btn-ghost" onclick="__closeModal()">取消</button>' +
      '<button class="btn btn-primary" id="mSave">保存</button>');

    $('#addParam').addEventListener('click', function () {
      $('#paramList').insertAdjacentHTML('beforeend', paramRowHTML({}));
    });
    $('#paramList').addEventListener('click', function (e) {
      const b = e.target.closest('[data-delrow]');
      if (b) b.closest('.param-row').remove();
    });

    $('#mSave').addEventListener('click', async function () {
      const root = $('#modalRoot');
      const v = collect(root);
      if (!v.name || !v.slug || !v.path) { toast('名称、标识与路径不能为空', 'err'); return; }

      const params = [];
      root.querySelectorAll('#paramList .param-row').forEach(function (row) {
        const name = row.querySelector('[data-f="name"]').value.trim();
        if (!name) return;
        params.push({
          name: name,
          type: row.querySelector('[data-f="type"]').value,
          required: row.querySelector('[data-f="required"]').checked,
          default: row.querySelector('[data-f="default"]').value,
          desc: row.querySelector('[data-f="desc"]').value
        });
      });

      const payload = {
        name: v.name, slug: v.slug.trim(), category: v.category, method: v.method,
        path: v.path, summary: v.summary, description: v.description,
        params: params, bodyExample: v.bodyExample, responseExample: v.responseExample,
        pricingMode: v.pricingMode, price: v.price, priceUnit: v.priceUnit,
        freeQuota: v.freeQuota, requiresLogin: v.requiresLogin, status: v.status,
        isLocal: !!v.isLocal, latencyMs: v.latencyMs, sort: v.sort,
        tags: (v.tagsRaw || '').split(',').map(function (s) { return s.trim(); }).filter(Boolean)
      };

      const btn = $('#mSave');
      btn.disabled = true;
      btn.innerHTML = '<span class="spinner"></span> 保存中';
      try {
        if (isNew) await api.post('/api/admin/interfaces', payload);
        else await api.put('/api/admin/interfaces/' + it.id, payload);
        closeModal();
        toast('已保存', 'ok');
        viewInterfaces();
      } catch (e) {
        toast(e.message, 'err');
        btn.disabled = false;
        btn.textContent = '保存';
      }
    });
  }

  function catName(slug) {
    const c = CATS.find(function (x) { return x.slug === slug; });
    return c ? c.name : (slug || '未分类');
  }

  // ============ 分类 ============
  async function viewCategories() {
    let res;
    try { res = await api.get('/api/admin/categories'); }
    catch (e) { $('#adminContent').innerHTML = '<div class="empty">' + esc(e.message) + '</div>'; return; }
    const counts = res.counts || {};
    $('#adminContent').innerHTML =
      '<div style="display:grid;grid-template-columns:1fr 320px;gap:14px;align-items:start" class="cat-grid">' +
      '<div class="panel"><div class="panel-head"><h3>分类列表</h3><span class="sp"></span>' +
      '<span class="hint">删除分类不会删除其下接口</span></div>' +
      '<div class="table-wrap" style="border:0"><table class="tbl"><thead><tr>' +
      '<th>名称</th><th style="width:120px">标识</th><th style="width:90px">接口数</th>' +
      '<th style="width:80px">排序</th><th style="width:60px"></th></tr></thead><tbody>' +
      (res.items || []).map(function (c) {
        return '<tr data-slug="' + esc(c.slug) + '"><td style="color:var(--text)">' + esc(c.name) + '</td>' +
          '<td class="mono" style="font-size:11.5px;color:var(--text-3)">' + esc(c.slug) + '</td>' +
          '<td class="mono">' + (counts[c.slug] || 0) + '</td>' +
          '<td class="mono" style="color:var(--text-3)">' + c.sort + '</td>' +
          '<td><button class="iconbtn danger" data-delcat="' + esc(c.slug) + '">' + icon('trash', 11) + '</button></td></tr>';
      }).join('') + '</tbody></table></div></div>' +
      '<div class="panel"><div class="panel-head"><h3>新增 / 更新</h3></div><div class="panel-body">' +
      field('名称', '<input class="input" id="cName" placeholder="例如：对话模型">') +
      field('标识 slug', '<input class="input" id="cSlug" placeholder="chat">', '英文小写，用于接口归类') +
      field('图标', '<select class="select" id="cIcon">' +
      ['chat', 'image', 'video', 'audio', 'eye', 'tool', 'vector', 'grid', 'folder'].map(function (i) {
        return '<option value="' + i + '">' + i + '</option>';
      }).join('') + '</select>') +
      field('排序', '<input class="input" id="cSort" type="number" value="100">') +
      '<button class="btn btn-primary btn-block" id="cSave">保存分类</button>' +
      '</div></div></div>';

    $('#cSave').addEventListener('click', async function () {
      const name = $('#cName').value.trim();
      const slug = $('#cSlug').value.trim();
      if (!name || !slug) { toast('名称与标识不能为空', 'err'); return; }
      try {
        await api.post('/api/admin/categories', {
          slug: slug, name: name, icon: $('#cIcon').value, sort: Number($('#cSort').value) || 100
        });
        toast('已保存', 'ok');
        await loadCats();
        viewCategories();
      } catch (e) { toast(e.message, 'err'); }
    });

    $('#adminContent').addEventListener('click', async function (e) {
      const b = e.target.closest('[data-delcat]');
      if (!b) return;
      const slug = b.getAttribute('data-delcat');
      if (!confirm('确定删除分类「' + slug + '」？')) return;
      try {
        await api.del('/api/admin/categories/' + encodeURIComponent(slug));
        toast('已删除', 'ok');
        await loadCats();
        viewCategories();
      } catch (ex) { toast(ex.message, 'err'); }
    });
  }

  // ============ 设置 ============
  async function viewSettings() {
    let res;
    try { res = await api.get('/api/admin/settings'); }
    catch (e) { $('#adminContent').innerHTML = '<div class="empty">' + esc(e.message) + '</div>'; return; }
    const s = res.settings;
    SETTINGS = s;
    const istQ = res.isteroQuota || {};
    const istLine = istQ.configured
      ? (istQ.dailyQuota > 0
        ? '今日已用 <b>' + esc(istQ.usedToday) + '</b> / ' + esc(istQ.dailyQuota) + ' 次' +
          (istQ.remaining <= 0 ? ' · <span style="color:var(--red)">额度已用完，相关能力今天暂停</span>'
            : istQ.remaining <= Math.max(3, Math.ceil(istQ.dailyQuota * 0.1)) ? ' · <span style="color:var(--amber)">额度即将用尽</span>' : '')
        : '今日已用 <b>' + esc(istQ.usedToday) + '</b> 次（未设上限）')
      : '未配置 Token，起零数据能力处于停用状态';

    $('#adminContent').innerHTML =
      '<div style="display:flex;flex-direction:column;gap:14px;max-width:860px">' +

      '<div class="panel"><div class="panel-head"><h3>站点信息</h3></div><div class="panel-body">' +
      '<div class="form-grid">' +
      field('站点名称', input('siteName', s.siteName)) +
      field('Logo 文字', input('logoText', s.logoText), '1~2 个字符最佳') +
      '<div class="full">' + field('首页标语', input('siteTagline', s.siteTagline)) + '</div>' +
      '<div class="full">' + field('站点简介', ta('siteDesc', s.siteDesc, '', 3)) + '</div>' +
      field('页脚文案', input('footerText', s.footerText)) +
      field('备案号', input('icp', s.icp, '可选')) +
      '<div class="full">' + field('公告栏文案', input('announcement', s.announcement)) + '</div>' +
      '</div>' +
      sw('showAnnouncement', s.showAnnouncement, '显示顶部公告栏') +
      sw('showStats', s.showStats, '在首页展示累计调用量') +
      '</div></div>' +

      '<div class="panel"><div class="panel-head"><h3>前台功能</h3></div><div class="panel-body">' +
      '<div style="display:flex;flex-direction:column;gap:2px">' +
      sw('capabilitiesEnabled', s.capabilitiesEnabled !== false, '开放「能力」目录与接口详情页') +
      sw('authorsEnabled', s.authorsEnabled !== false, '开放「我的作者」抖音关注与作品分析') +
      sw('ttsEnabled', !!(s.tts && s.tts.enabled), '开放「音色工坊」') +
      '</div>' +
      '<div class="panel-note">关闭后前台导航、页脚入口与对应页面会一起隐藏；直接访问页面返回 404。音色工坊的详细参数在「音色工坊」页单独配置。</div>' +
      '</div></div>' +

      '<div class="panel"><div class="panel-head"><h3>访问控制</h3></div><div class="panel-body">' +
      '<div style="display:flex;flex-direction:column;gap:2px">' +
      sw('allowGuest', s.allowGuest, '允许未登录用户浏览接口目录') +
      sw('allowPlayground', s.allowPlayground, '开放接口详情页的在线调试') +
      sw('requireLoginAll', s.requireLoginAll, '全站接口都要求登录（覆盖单个接口设置）') +
      sw('registerOpen', s.registerOpen, '开放自助注册') +
      sw('maintenance', s.maintenance, '维护模式（仅管理员可访问后台）') +
      '</div>' +
      field('维护提示文案', input('maintenanceMsg', s.maintenanceMsg)) +
      '</div></div>' +

      '<div class="panel"><div class="panel-head"><h3>上游接入</h3><span class="sp"></span>' +
      '<button class="btn btn-ghost btn-sm" id="btnProbe">测试连通性</button></div><div class="panel-body">' +
      '<div style="display:flex;flex-direction:column;gap:2px;margin-bottom:14px">' +
      sw('upstreamEnabled', s.upstreamEnabled !== false, '启用外部上游转发能力（全部「上游转发」能力随开关上下线）') +
      sw('istEnabled', s.istEnabled !== false, '启用起零数据能力（全部「起零数据」能力随开关上下线）') +
      '</div>' +
      '<div class="panel-note" style="margin:-6px 0 14px">两套数据源地位对等、独立启停：关闭后对应能力会从前台目录、详情页与 /v1 调用中一并下线，本站自研能力（小红书解析、抖音作者分析）不受影响。' +
      '当前状态：外部上游 <b>' + (s.upstreamEnabled !== false ? '启用' : '停用') + '</b> · 起零数据 <b>' + (s.istEnabled !== false ? '启用' : '停用') + '</b></div>' +
      '<div class="form-grid">' +
      '<div class="full">' + field('上游地址', input('upstreamBase', s.upstreamBase, 'https://upstream.example.com'),
        '只填域名根，例如 https://upstream.example.com；路径由下面的前缀与接口配置决定') + '</div>' +
      '<div class="full">' + field('上游 API Key', input('upstreamKey', s.upstreamKey, 'sk-...'),
        '★ 核心密钥：所有转发请求都会带上它，只保存在服务端，任何前台接口都不会返回') + '</div>' +
      field('鉴权头名称', input('upstreamAuthHeader', s.upstreamAuthHeader, 'x-api-key')) +
      field('鉴权值前缀', input('upstreamAuthPrefix', s.upstreamAuthPrefix, '留空即直接传 Key')) +
      '<div class="full">' + field('上游路径前缀', input('upstreamPrefix', s.upstreamPrefix, '/api'),
        '默认把 /v1/chat/completions 转发到 {上游地址}/api/chat/completions；单个接口可在接口管理里覆盖') + '</div>' +
      '<div class="full">' + field('抖音数据服务地址', input('douyinSidecar', s.douyinSidecar, 'http://douyin-api:80'),
        '「抖音作者作品分析」能力依赖旁挂的开源服务 Douyin_TikTok_Download_API；docker compose 部署默认走 http://douyin-api:80，留空则读环境变量 DOUYIN_SIDECAR') + '</div>' +
      '<div class="full">' + field('抖音数据服务密钥（可选）', input('douyinSidecarKey', s.douyinSidecarKey, '一般留空'),
        '仅当旁挂服务自己开启了 API Key 鉴权时填写；该服务只部署在内网，不对公网暴露') + '</div>' +
      '<div class="full">' + field('小红书 Cookie（可选）', input('xhsCookie', s.xhsCookie, 'a1=...; web_session=...'),
        '可选兜底：默认先以游客身份解析（App 分享链接自带 xsec_token 通常无需登录），被要求登录时才带上 Cookie 重试，建议使用小号。这里只显示脱敏后的值：留空或不改动会保留原值，填 clear 则清空；留空时读取环境变量 XHS_COOKIE') + '</div>' +
      '<div class="full">' + field('起零数据 Token（可多个）', ta('istTokens', s.istTokens || s.istToken || '', '每行一个 Token；可注册多个账号叠加额度', 3),
        'api.istero.com 的应用 Token，每行一个（可注册多个账号，额度叠加；额度耗尽自动换下一行）。免费注册后在开发者中心复制。脱敏显示：留空或不改动保留原值；整框填 clear 全部清空') + '</div>' +
      field('起零数据每日额度', num('istDailyQuota', s.istDailyQuota || 0),
        '按你在 istero 的套餐每日上限填写，0 表示不限；额度用尽当天相关能力自动提示暂停') +
      '</div>' +
      '<div class="panel-note" id="istQuotaLine">额度监控：' + istLine + '（计数按自然日自动清零）</div>' +
      '<div style="margin-top:10px"><button class="btn btn-ghost btn-sm" id="btnIstCheck" type="button">测试 Token 连通性</button>' +
      '<span id="istCheckOut" style="margin-left:10px;font-size:12.5px;color:var(--text-3)"></span></div>' +
      '<div class="full">' + field('本站对外地址', input('publicBase', s.publicBase, 'https://api.你的域名.com'),
        '用于生成文档里的 base_url 与示例代码，留空自动取当前域名') + '</div>' +
      '</div>' +
      sw('gatewayEnabled', s.gatewayEnabled, '启用 /v1 网关转发（关闭后所有调用返回 503）') +
      '<div style="border-top:1px solid var(--line);margin:18px 0 14px"></div>' +
      sw('upstreamSyncEnabled', s.upstreamSyncEnabled !== false, '定时同步上游接口（发现新接口、收费变更、下架自动删除）') +
      '<div class="form-grid">' +
      field('同步间隔（分钟）', num('upstreamSyncIntervalMin', s.upstreamSyncIntervalMin || 360),
        '最短 15 分钟，最长 7 天；服务启动后约 90 秒进行第一次检查') +
      '</div>' +
      '<div class="panel-note" id="syncMeta">' +
      (s.upstreamLastSyncAt
        ? '最近同步：' + esc(new Date(s.upstreamLastSyncAt * 1000).toLocaleString('zh-CN')) + ' · ' + esc(s.upstreamLastSyncMessage || ('同步 ' + (s.upstreamLastSyncCount || 0) + ' 个接口'))
        : '尚未执行过上游同步。') +
      (s.upstreamLastSyncError ? '<br><span style="color:var(--red)">最近错误：' + esc(s.upstreamLastSyncError) + '</span>' : '') +
      '</div>' +
      '<div style="margin-top:12px"><button class="btn btn-ghost btn-sm" id="btnSyncNow" type="button">立即同步一次</button></div>' +
      '<div id="probeOut" style="margin-top:12px;font-size:12.5px;color:var(--text-3)"></div>' +
      '</div></div>' +

      '<div class="panel"><div class="panel-head"><h3>邮件服务</h3><span class="sp"></span>' +
      '<button class="btn btn-ghost btn-sm" id="btnEmailTest">保存并发送测试邮件</button></div><div class="panel-body">' +
      '<div class="form-grid">' +
      '<div class="full">' + field('SMTP 服务器', input('smtpHost', s.smtpHost, 'smtp.qq.com'),
        'QQ 邮箱 smtp.qq.com · 163 邮箱 smtp.163.com · 企业邮按服务商文档填写') + '</div>' +
      field('端口', num('smtpPort', s.smtpPort), 'SSL 465 / STARTTLS 587 / 不加密 25') +
      field('加密方式',
        '<select class="select" data-k="smtpTls">' +
        '<option value="ssl"' + (s.smtpTls === 'ssl' ? ' selected' : '') + '>SSL（端口 465）</option>' +
        '<option value="starttls"' + (s.smtpTls === 'starttls' ? ' selected' : '') + '>STARTTLS（端口 587）</option>' +
        '<option value="none"' + (s.smtpTls === 'none' ? ' selected' : '') + '>不加密（端口 25）</option>' +
        '</select>') +
      field('SMTP 账号', input('smtpUser', s.smtpUser, '一般为邮箱地址')) +
      field('SMTP 密码 / 授权码', input('smtpPass', s.smtpPass, 'QQ/163 邮箱需使用授权码，不是登录密码', 'password')) +
      field('发件人地址', input('smtpFrom', s.smtpFrom, '留空时取 SMTP 账号')) +
      '<div class="full">' + field('测试收件邮箱', input('emailTestTo', '', 'your@mail.com'),
        '点右上角「保存并发送测试邮件」验证配置') + '</div>' +
      '</div>' +
      '<div id="emailTestOut" style="margin-top:12px;font-size:12.5px;color:var(--text-3)"></div>' +
      '</div></div>' +

      '<div class="panel"><div class="panel-head"><h3>安全与限流</h3></div><div class="panel-body">' +
      '<div class="form-grid">' +
      field('登录会话有效期 (小时)', num('sessionTtlHours', s.sessionTtlHours),
        '登录 Cookie 的有效期，默认 720（30 天）；修改后对新登录生效') +
      field('行为日志保留 (天)', num('logKeepDays', s.logKeepDays),
        '0 = 不按时间清理；无论是否开启，都只保留最近 5 万条') +
      field('每 IP 每分钟请求数', num('rateLimitPerMin', s.rateLimitPerMin)) +
      field('突发容量', num('rateLimitBurst', s.rateLimitBurst)) +
      field('请求体上限 (MB)', num('maxBodyMb', s.maxBodyMb)) +
      field('登录失败封禁 (分钟)', num('banMinutes', s.banMinutes)) +
      '<div class="full">' + field('后台 IP 白名单',
        ta('adminIpAllowRaw', (s.adminIpAllow || []).join('\n'), '每行一个 IP 或 CIDR，留空表示不限制', 3),
        '配置后仅这些地址可访问管理端 API') + '</div>' +
      '</div></div></div>' +

      '<div style="display:flex;gap:10px;align-items:center;position:sticky;bottom:0;padding:14px 0;background:linear-gradient(transparent,var(--bg) 40%)">' +
      '<button class="btn btn-primary" id="setSave">保存设置</button>' +
      '<span style="font-size:12.5px;color:var(--text-3)" id="setStatus"></span></div>' +
      '</div>';

    const probeBtn = $('#btnProbe');
    if (probeBtn) {
      probeBtn.addEventListener('click', async function () {
        const out = $('#probeOut');
        probeBtn.disabled = true;
        out.innerHTML = '<span class="spinner"></span> 正在请求上游…';
        try {
          const r = await api.get('/api/admin/upstream/probe');
          const ok = r.ok;
          out.innerHTML = '<span class="tag ' + (ok ? 'tag-free' : 'tag-off') + '">' +
            (r.status || '失败') + '</span> <span style="margin-left:6px">' + (r.ms || 0) + 'ms</span>' +
            ' <span class="mono" style="margin-left:8px;color:var(--text-3)">' + esc(r.path || '') + '</span>' +
            '<pre style="margin-top:8px;max-height:160px;overflow:auto;background:var(--bg-3);padding:10px;border-radius:8px;font-size:11.5px">' +
            esc((r.body || r.error || '').slice(0, 600)) + '</pre>';
        } catch (e) {
          out.innerHTML = '<span class="tag tag-off">失败</span> <span style="margin-left:6px">' + esc(e.message) + '</span>';
        }
        probeBtn.disabled = false;
      });
    }

    // 起零数据 Token 测试：先保存当前表单（token 可能刚改过），再逐个探测
    const istBtn = $('#btnIstCheck');
    if (istBtn) {
      istBtn.addEventListener('click', async function () {
        const out = $('#istCheckOut');
        istBtn.disabled = true;
        out.innerHTML = '<span class="spinner"></span> 探测中…';
        try {
          await putSettings(settingsPayload());
          const r = await api.get('/api/admin/istero/check');
          const q = r.quota || {};
          const quotaTxt = q.configured && q.dailyQuota > 0
            ? ' · 今日 ' + esc(q.usedToday) + '/' + esc(q.dailyQuota) + ' 次'
            : (q.configured ? ' · 今日已用 ' + esc(q.usedToday) + ' 次' : '');
          const lines = (r.results || []).map(function (x) {
            return '<div style="margin-top:4px"><span class="tag ' + (x.ok ? 'tag-free' : 'tag-off') + '">' +
              '#' + esc(String(x.index)) + ' ' + esc(x.token) + '</span> ' + esc(x.verdict) +
              (x.message ? ' <span style="color:var(--text-3)">' + esc(x.message) + '</span>' : '') + '</div>';
          }).join('');
          out.innerHTML = '<div><b>' + esc(String(r.okCount || 0)) + '/' + esc(String(r.total || 0)) + '</b> 个 Token 可用' + quotaTxt + '</div>' + lines;
        } catch (e) {
          out.innerHTML = '<span class="tag tag-off">失败</span> <span style="margin-left:6px">' + esc(e.message) + '</span>';
        }
        istBtn.disabled = false;
      });
    }

    // 邮件测试：先把表单里的 SMTP 配置保存，再用保存后的配置发一封测试邮件
    const emailTestBtn = $('#btnEmailTest');
    if (emailTestBtn) {
      emailTestBtn.addEventListener('click', async function () {
        const out = $('#emailTestOut');
        const to = ($('#emailTestTo') || {}).value || '';
        if (!to.trim()) { out.innerHTML = '<span style="color:var(--red)">请先填写测试收件邮箱</span>'; return; }
        emailTestBtn.disabled = true;
        out.innerHTML = '<span class="spinner"></span> 保存配置并发送测试邮件…';
        try {
          const v = settingsPayload();
          await putSettings(v);
          await api.post('/api/admin/email-test', { to: to.trim() });
          out.innerHTML = '<span class="tag tag-free">已发送</span> <span style="margin-left:6px">' +
            '测试邮件已发往 ' + esc(to.trim()) + '，请查收（垃圾箱也看一眼）</span>';
          toast('测试邮件已发送', 'ok');
        } catch (e) {
          out.innerHTML = '<span class="tag tag-off">失败</span> <span style="margin-left:6px">' + esc(e.message) + '</span>';
        }
        emailTestBtn.disabled = false;
      });
    }

    const syncNow = $('#btnSyncNow');
    if (syncNow) {
      syncNow.addEventListener('click', async function () {
        syncNow.disabled = true;
        syncNow.innerHTML = '<span class="spinner"></span> 同步中';
        try {
          const r = await api.post('/api/admin/sync', {});
          const meta = $('#syncMeta');
          if (meta) {
            meta.innerHTML = '最近同步：' + esc(new Date((r.lastSyncAt || Math.floor(Date.now() / 1000)) * 1000).toLocaleString('zh-CN')) +
              ' · ' + esc(r.lastMessage || ('同步 ' + r.synced + ' 个接口'));
          }
          const bits = [];
          if ((r.newInterfaces || []).length) bits.push('新增 ' + r.newInterfaces.length + ' 个');
          if ((r.offlined || []).length) bits.push('自动下线 ' + r.offlined.length + ' 个');
          toast('同步完成：' + r.synced + ' 个接口' + (bits.length ? ' · ' + bits.join(' · ') : ''), 'ok', 5000);
        } catch (e) {
          toast(e.message, 'err');
        }
        syncNow.disabled = false;
        syncNow.textContent = '立即同步一次';
      });
    }

    // 表单里的 emailTestTo 只用于发测试邮件，不属于 Settings；ttsEnabled
    // 是 tts.enabled 的界面替身。提交前都要剔掉，否则后端开启的
    // DisallowUnknownFields 会拒绝整个保存请求，所有设置都存不进去。
    // tts 只提交 enabled 一个字段：后端会把缺少的嵌套字段与当前配置合并，
    // 避免这个页面拿着旧快照把音色工坊刚保存的供应商/预置音色又覆盖回去。
    function settingsPayload() {
      const v = collect($('#adminContent'));
      v.adminIpAllow = (v.adminIpAllowRaw || '').split('\n').map(function (x) { return x.trim(); }).filter(Boolean);
      delete v.adminIpAllowRaw;
      delete v.emailTestTo;
      v.tts = { enabled: !!v.ttsEnabled };
      delete v.ttsEnabled;
      return v;
    }

    async function putSettings(payload) {
      const r = await api.put('/api/admin/settings', payload);
      if (r && r.settings) Object.assign(s, r.settings);
      if (r && r.isteroQuota) renderIstQuotaLine(r.isteroQuota);
      return r;
    }

    // 保存后按最新快照刷新额度监控行
    function renderIstQuotaLine(q) {
      const el = $('#istQuotaLine');
      if (!el) return;
      const multi = (q.tokens || 0) > 1 ? '（' + esc(String(q.tokens)) + ' 个账号轮换）' : '';
      let text;
      if (!q.configured) text = '未配置 Token，起零数据能力处于停用状态';
      else if (q.dailyQuota > 0) {
        text = '今日已用 <b>' + esc(String(q.usedToday)) + '</b> / ' + esc(String(q.dailyQuota)) + ' 次' + multi;
        if (q.remaining <= 0) text += ' · <span style="color:var(--red)">额度已用完，相关能力今天暂停</span>';
        else if (q.remaining <= Math.max(3, Math.ceil(q.dailyQuota * 0.1))) text += ' · <span style="color:var(--amber)">额度即将用尽（可再加 token 或等明天）</span>';
      } else text = '今日已用 <b>' + esc(String(q.usedToday)) + '</b> 次（未设上限）' + multi;
      el.innerHTML = '额度监控：' + text + '（计数按自然日自动清零）';
    }

    $('#setSave').addEventListener('click', async function () {
      const btn = $('#setSave');
      btn.disabled = true;
      btn.innerHTML = '<span class="spinner"></span> 保存中';
      try {
        await putSettings(settingsPayload());
        $('#setStatus').textContent = '已保存 · ' + new Date().toLocaleTimeString('zh-CN');
        toast('设置已保存', 'ok');
      } catch (e) {
        $('#setStatus').textContent = '保存失败：' + e.message;
        toast(e.message, 'err');
      }
      btn.disabled = false;
      btn.textContent = '保存设置';
    });

    // 「前台功能」开关改完立即保存：这类开关用户预期即时生效，
    // 不能要求再滚到底部点一次保存。只提交变化的字段，由后端合并。
    ['capabilitiesEnabled', 'authorsEnabled', 'ttsEnabled', 'istEnabled', 'upstreamEnabled'].forEach(function (k) {
      const el = $('#adminContent').querySelector('input[data-k="' + k + '"]');
      if (!el) return;
      el.addEventListener('change', async function () {
        const on = el.checked;
        let payload;
        if (k === 'ttsEnabled') {
          payload = { tts: Object.assign({}, s.tts, { enabled: on }) };
        } else {
          payload = {};
          payload[k] = on;
        }
        el.disabled = true;
        try {
          await putSettings(payload);
          const status = $('#setStatus');
          if (status) status.textContent = '功能开关已保存 · ' + new Date().toLocaleTimeString('zh-CN');
          toast('已保存，前台立即生效', 'ok');
        } catch (e) {
          el.checked = !on;
          toast(e.message, 'err');
        }
        el.disabled = false;
      });
    });
  }

  // ============ 广告位 ============
  async function viewAds() {
    let res;
    try { res = await api.get('/api/admin/ads'); }
    catch (e) { $('#adminContent').innerHTML = '<div class="empty">' + esc(e.message) + '</div>'; return; }

    $('#adminContent').innerHTML =
      '<div style="max-width:900px">' +
      '<p style="font-size:13.5px;color:var(--text-2);margin-bottom:16px;line-height:1.7">' +
      '每个广告位支持任意 HTML（含 &lt;script&gt; 与 iframe）。填写后打开开关即会出现在对应位置；' +
      '脚本类广告请自行确认来源可信。</p>' +
      '<div style="display:flex;flex-direction:column;gap:12px">' +
      (res.items || []).map(function (a) {
        return '<div class="panel" data-slot="' + esc(a.slot) + '">' +
          '<div class="panel-head"><h3 style="font-size:13.5px">' + esc(a.name || a.slot) + '</h3>' +
          '<span class="tag mono" style="font-size:10px">' + esc(a.slot) + '</span>' +
          '<span class="sp"></span>' +
          '<label class="switch"><input type="checkbox" data-adon' + (a.enabled ? ' checked' : '') + '><i></i></label>' +
          '</div><div class="panel-body">' +
          '<textarea class="textarea" data-adhtml style="font-family:var(--mono);font-size:12px;min-height:74px" ' +
          'placeholder="<a href=&#39;https://...&#39;><img src=&#39;...&#39;></a>">' + esc(a.html || '') + '</textarea>' +
          '<div style="display:flex;gap:8px;margin-top:10px;align-items:center">' +
          '<button class="btn btn-ghost btn-sm" data-adsave>保存</button>' +
          '<span style="font-size:11.5px;color:var(--text-3)" data-admsg></span></div>' +
          '</div></div>';
      }).join('') + '</div></div>';

    $('#adminContent').addEventListener('click', async function (e) {
      const b = e.target.closest('[data-adsave]');
      if (!b) return;
      const panel = b.closest('[data-slot]');
      const slot = panel.getAttribute('data-slot');
      const html = panel.querySelector('[data-adhtml]').value;
      const enabled = panel.querySelector('[data-adon]').checked;
      const name = panel.querySelector('h3').textContent;
      b.disabled = true;
      try {
        await api.post('/api/admin/ads', { slot: slot, name: name, html: html, enabled: enabled });
        panel.querySelector('[data-admsg]').textContent = '已保存';
        toast('广告位已更新', 'ok');
      } catch (ex) { toast(ex.message, 'err'); }
      b.disabled = false;
    });
  }

  // ============ 音色工坊（后台） ============
  async function viewTTS() {
    let cfgRes, voiceRes;
    try {
      cfgRes = await api.get('/api/admin/settings');
      voiceRes = await api.get('/api/admin/voices');
    } catch (e) {
      $('#adminContent').innerHTML = '<div class="empty">' + esc(e.message) + '</div>';
      return;
    }
    const t = cfgRes.settings.tts || {};
    const f = t.fish || {};
    const en = Object.assign({
      enabled: false, requireLogin: true, fishEnabled: true, mimoEnabled: true,
      activeProvider: '', providers: [],
      fishPrompt: '', mimoPrompt: ''
    }, t.enhance || {});
    let enhProviders = (en.providers || []).map(function (p) { return Object.assign({}, p); });
    let enhActiveId = en.activeProvider || (enhProviders[0] ? enhProviders[0].id : '');
    if (!enhProviders.some(function (p) { return p.id === enhActiveId; })) {
      enhActiveId = enhProviders[0] ? enhProviders[0].id : '';
    }
    let enhEditingId = enhActiveId || (enhProviders[0] ? enhProviders[0].id : '');
    let enhModelCache = {};
    let enhModelRenderKey = '';
    // 试跑音色下拉：MiMo 官方预置来自前台同一份音色目录
    let mimoRefVoices = [];
    try {
      const refRes = await api.get('/api/tts/ref-voices');
      mimoRefVoices = ((refRes && refRes.mimo && refRes.mimo.items) || [])
        .filter(function (v) { return v.kind === 'preset' && v.voice; });
    } catch (e) { /* 下拉是增强功能，加载失败不影响配置 */ }
    const fishModels = (f.models || []).join('\n');
    let presets = (f.presets || []).map(function (p) {
      return {
        name: (p.name || '').trim(), refId: (p.refId || '').trim(),
        desc: (p.desc || '').trim(), hidden: !!p.hidden,
        langs: (p.langs || []).slice()
      };
    }).filter(function (p) { return p.name; });
    let presetDirty = false;
    let presetSearch = '';

    // 语言标签（与后端 voiceLangWhitelist 对应）
    const VOICE_LANGS = [
      ['zh', '中文'], ['zh-TW', '繁體'], ['nan', '闽南语'], ['yue', '粤语'],
      ['en', 'English'], ['ja', '日本語'], ['ko', '한국어'], ['ru', 'Русский'],
      ['es', 'Español'], ['fr', 'Français'], ['de', 'Deutsch'], ['it', 'Italiano'],
      ['pt', 'Português'], ['ar', 'العربية'], ['id', 'Indonesia'], ['th', 'ไทย'],
      ['vi', 'Tiếng Việt'], ['tr', 'Türkçe'], ['nl', 'Nederlands'], ['pl', 'Polski']
    ];
    function langToggleHTML(prefix, langs) {
      langs = langs || [];
      return '<div class="preset-langs" data-langs-for="' + prefix + '">' +
        VOICE_LANGS.map(function (x) {
          return '<label class="switchline" title="' + esc(x[1]) + '">' +
            '<input type="checkbox" data-lang="' + x[0] + '"' + (langs.indexOf(x[0]) >= 0 ? ' checked' : '') + '> ' + esc(x[1]) + '</label>';
        }).join('') + '</div>';
    }

    function keyTag(id, ok) {
      return '<span class="tag ' + (ok ? 'tag-free' : 'tag-off') + '" id="' + id + '">' +
        (ok ? '已配置 Key' : '未配置 Key') + '</span>';
    }

    function enhProviderById(id) {
      return enhProviders.find(function (p) { return p.id === id; }) || null;
    }
    function enhActiveProvider() {
      return enhProviderById(enhActiveId) || enhProviders[0] || null;
    }
    function enhEditingProvider() {
      return enhProviderById(enhEditingId) || enhActiveProvider();
    }
    function enhFormatLabel(format) {
      if (format === 'openai_responses') return 'OpenAI Responses';
      if (format === 'anthropic_messages') return 'Claude Messages';
      return 'OpenAI Chat';
    }
    function enhProviderListHTML() {
      if (!enhProviders.length) {
        return '<div class="enh-provider-empty">还没有供应商。点右上角「新增供应商」开始配置。</div>';
      }
      return enhProviders.map(function (p) {
        const active = p.id === enhActiveId;
        const editing = p.id === enhEditingId;
        return '<div class="enh-provider-item' + (active ? ' is-active' : '') +
          (editing ? ' is-editing' : '') + '">' +
          '<label class="enh-provider-radio" title="启用此供应商">' +
          '<input type="radio" name="enhActive" aria-label="启用此供应商" value="' + esc(p.id) + '"' + (active ? ' checked' : '') + '>' +
          '<span aria-hidden="true"></span></label>' +
          '<button class="enh-provider-main" type="button" data-enh-edit="' + esc(p.id) + '">' +
          '<span class="enh-provider-name">' + esc(p.name || '未命名供应商') + '</span>' +
          '<span class="enh-provider-meta">' + esc(enhFormatLabel(p.format)) +
          (p.model ? ' · ' + esc(p.model) : ' · 未填写模型') + '</span>' +
          '<span class="enh-provider-url">' + esc(p.baseUrl || '尚未填写接口地址') + '</span>' +
          '</button>' +
          '<button class="enh-provider-del" type="button" data-enh-del="' + esc(p.id) +
          '" title="删除供应商" aria-label="删除供应商">×</button>' +
          '</div>';
      }).join('');
    }
    function enhProviderEditorHTML() {
      const p = enhEditingProvider();
      if (!p) {
        return '<div class="enh-provider-editor-empty">还没有供应商，点「新增供应商」开始配置。</div>';
      }
      const active = p.id === enhActiveId;
      const fmt = p.format || 'openai_chat';
      const options = [
        ['openai_chat', 'OpenAI · Chat Completions'],
        ['openai_responses', 'OpenAI · Responses'],
        ['anthropic_messages', 'Claude · Messages']
      ].map(function (x) {
        return '<option value="' + x[0] + '"' + (fmt === x[0] ? ' selected' : '') + '>' + x[1] + '</option>';
      }).join('');
      return '<div class="enh-provider-editor-head">' +
        '<div><h5>' + (active ? '当前启用' : '编辑供应商') + '</h5>' +
        '<p>' + esc(p.name || '未命名供应商') + '</p></div>' +
        '<span class="sp"></span>' +
        (active ? '<span class="tag tag-free">启用中</span>' :
          '<button class="btn btn-ghost btn-xs" type="button" data-enh-make-active="' + esc(p.id) +
          '">启用此供应商</button>') +
        '</div>' +
        '<div class="form-grid">' +
        field('名称',
          '<input class="input" data-enh-field="name" value="' + esc(p.name || '') +
          '" placeholder="例如 OpenAI 官方 / 本地网关">') +
        field('协议格式',
          '<select class="select" data-enh-field="format">' + options + '</select>') +
        '<div class="full">' + field('接口地址',
          '<input class="input" data-enh-field="baseUrl" value="' + esc(p.baseUrl || '') +
          '" placeholder="https://api.openai.com/v1">',
          '填写 Base URL 即可；也可以直接粘贴完整端点') + '</div>' +
        '<div class="full">' + field('API Key',
          '<input class="input" type="password" data-enh-field="apiKey" value="' + esc(p.apiKey || '') +
          '" placeholder="sk-...">',
          '仅保存在服务端；官方服务必填，免鉴权网关可填任意占位值') + '</div>' +
        '<div class="full">' + field('模型',
          '<div class="enh-model-row">' +
          '<input class="input" data-enh-field="model" list="enhanceModelList" value="' + esc(p.model || '') +
          '" placeholder="gpt-4.1-mini / claude-sonnet-4-5">' +
          '<button class="btn btn-ghost btn-xs" type="button" id="btnEnhFetchModels">拉取模型</button>' +
          '</div>' +
          '<datalist id="enhanceModelList"></datalist>' +
          '<select class="select enh-model-select" id="enhanceModelSelect"></select>' +
          '<div class="field-hint" id="enhanceModelsHint">可手动输入模型名，也可以从供应商接口拉取</div>',
          '') + '</div>' +
        field('请求超时 (秒)',
          '<input class="input" type="number" min="1" max="120" data-enh-field="timeoutSec" value="' +
          esc(p.timeoutSec || 30) + '">',
          '建议 20–60 秒') +
        field('最大输出 tokens',
          '<input class="input" type="number" min="64" max="32000" data-enh-field="maxTokens" value="' +
          esc(p.maxTokens || 4096) + '">',
          '长文本建议 4096 以上') +
        field('温度 (0.1–2)',
          '<input class="input" type="number" min="0.1" max="2" step="0.1" data-enh-field="temperature" value="' +
          esc(p.temperature || 0.4) + '">',
          '越低越稳定，建议 0.2–0.6') +
        '</div>' +
        '<div class="enhance-endpoint" id="enhanceEndpoint"></div>' +
        '<div class="enh-provider-editor-foot">' +
        '<span class="field-hint">' + (active ? '当前启用中；在左侧切换启用项' : '保存后可在左侧选中启用') + '</span>' +
        '<span class="sp"></span>' +
        '<button class="btn btn-ghost btn-xs enh-provider-remove" type="button" data-enh-del="' +
        esc(p.id) + '">删除此供应商</button>' +
        '</div>';
    }
    function collectEnhanceProviderFields() {
      const p = enhEditingProvider();
      const editor = $('#enhanceProviderEditor');
      if (!p || !editor) return p;
      editor.querySelectorAll('[data-enh-field]').forEach(function (el) {
        const k = el.getAttribute('data-enh-field');
        let v;
        if (el.type === 'number') v = el.value === '' ? 0 : Number(el.value);
        else v = el.value;
        p[k] = v;
      });
      return p;
    }
    function renderEnhanceProviderListOnly() {
      const list = $('#enhanceProviderList');
      if (list) list.innerHTML = enhProviderListHTML();
    }
    function renderEnhanceProviderUI() {
      const list = $('#enhanceProviderList');
      if (list) list.innerHTML = enhProviderListHTML();
      const editor = $('#enhanceProviderEditor');
      if (editor) editor.innerHTML = enhProviderEditorHTML();
      enhModelRenderKey = '';
      syncEnhanceModelOptions();
      syncEnhanceState();
    }
    function newEnhanceProvider() {
      collectEnhanceProviderFields();
      const id = 'p_' + Date.now().toString(36) + Math.random().toString(36).slice(2, 7);
      const n = enhProviders.length + 1;
      enhProviders.push({
        id: id, name: 'AI 供应商 ' + n, format: 'openai_chat',
        baseUrl: '', apiKey: '', model: '',
        timeoutSec: 30, maxTokens: 4096, temperature: 0.4
      });
      enhEditingId = id;
      if (!enhActiveId) enhActiveId = id;
      renderEnhanceProviderUI();
      const input = $('#enhanceProviderEditor').querySelector('[data-enh-field="name"]');
      if (input) { input.focus(); input.select(); }
    }
    function deleteEnhanceProvider(id) {
      const p = enhProviderById(id);
      if (!p) return;
      if (!confirm('删除供应商「' + (p.name || '未命名供应商') + '」？')) return;
      collectEnhanceProviderFields();
      enhProviders = enhProviders.filter(function (x) { return x.id !== id; });
      delete enhModelCache[id];
      if (enhActiveId === id) enhActiveId = enhProviders[0] ? enhProviders[0].id : '';
      if (enhEditingId === id) enhEditingId = enhProviders[0] ? enhProviders[0].id : '';
      enhModelRenderKey = '';
      renderEnhanceProviderUI();
    }
    function setEnhanceActive(id) {
      if (!enhProviderById(id)) return;
      enhActiveId = id;
      enhEditingId = id;
      renderEnhanceProviderUI();
    }

    $('#adminContent').innerHTML =
      '<div class="tts-adm-grid" style="display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr);gap:14px;align-items:start">' +

      // 基础配置
      '<div class="panel"><div class="panel-head"><h3>基础配置</h3></div><div class="panel-body">' +
      sw('enabled', t.enabled, '启用音色工坊') +
      '<div class="field"><label>默认供应商</label><select class="input" data-k="provider">' +
      '<option value="mimo"' + (t.provider !== 'fish' ? ' selected' : '') + '>MiMo（小米）</option>' +
      '<option value="fish"' + (t.provider === 'fish' ? ' selected' : '') + '>FishAudio</option>' +
      '</select><div class="field-hint">前台默认进入的供应商；用户仍可在页面上切换</div></div>' +
      sw('guestAllowed', t.guestAllowed, '允许游客（未登录）使用') +
      '<div class="form-grid">' +
      field('音频样本上限 (MB)', num('maxUploadMb', t.maxUploadMb)) +
      field('视频文件上限 (MB)', num('maxVideoMb', t.maxVideoMb)) +
      field('文本字数上限', num('maxChars', t.maxChars)) +
      field('记录保留 (天)', num('keepRenderDays', t.keepRenderDays)) +
      field('音色样本保留 (天)', num('voiceKeepDays', t.voiceKeepDays),
        '0 = 不自动删除音色；仅清理未发布且无合成记录引用的样本，试听缓存固定 30 天清理') +
      '</div>' +
      '<div class="panel-note">上传的音频/视频会统一转成 24kHz 单声道 WAV、去首尾静音并截到 30 秒，以提高音色复刻相似度。视频抽取音轨依赖服务端安装 ffmpeg（Docker 镜像已内置）。</div>' +
      '</div></div>' +

      // MiMo
      '<div class="panel"><div class="panel-head"><h3>MiMo（小米）</h3><span class="sp"></span>' +
      keyTag('mimoKeyTag', !!t.apiKey) +
      '</div><div class="panel-body">' +
      sw('mimoEnabled', t.mimoEnabled, '启用 MiMo 供应商') +
      field('接口地址', input('baseUrl', t.baseUrl)) +
      field('API Key（每行一个）', ta('apiKey', t.apiKey, 'sk-...\nsk-...', 3),
        '支持多个 Key，余额不足或限流会自动切换；仅保存在服务端数据库中，任何前台接口都不会返回该值') +
      '<div class="form-grid">' +
      field('克隆模型', input('model', t.model)) +
      field('预置音色模型', input('presetModel', t.presetModel)) +
      '<div class="full">' + field('音色设计模型', input('designModel', t.designModel)) + '</div>' +
      field('默认预置音色', input('defaultVoice', t.defaultVoice)) +
      field('请求超时 (秒)', num('timeoutSec', t.timeoutSec)) +
      '</div>' +
      '<div class="tts-model-sync"><button class="btn btn-ghost btn-sm" id="btnMimoModelSync" type="button">同步在线模型与价格</button>' +
      '<span class="field-hint" id="mimoModelSyncStatus"></span></div>' +
      '<div class="tts-model-catalog hidden" id="mimoModelCatalog"></div>' +
      '</div></div>' +

      // FishAudio：整行展示，左配置右预置，避免列表被挤在窄栏里
      '<div class="panel" style="grid-column:1/-1"><div class="panel-head"><h3>FishAudio</h3><span class="sp"></span>' +
      keyTag('fishKeyTag', !!f.apiKey) +
      '</div><div class="panel-body"><div class="fish-adm-cols">' +

      '<div>' +
      sw('fish.enabled', !!f.enabled, '启用 FishAudio 供应商') +
      field('接口地址', input('fish.baseUrl', f.baseUrl || 'https://api.fish.audio')) +
      field('API Key（每行一个）', ta('fish.apiKey', f.apiKey, 'sk-...\nsk-...', 3),
        '支持多个 Key，额度耗尽会自动切换；与 MiMo 独立配置，关闭供应商后前台不再显示该分组') +
      field('可用模型（每行一个）', ta('fish.modelsRaw', fishModels, 's3-pro\ns3-pro-free\ns2.1-pro\ns2-pro', 4),
        '前台下拉框展示的模型；只有列表内的值会被接受') +
      field('默认模型', input('fish.defaultModel', f.defaultModel),
        '预置音色试听与前台合成都默认使用这个模型') +
      '<div class="tts-model-sync"><button class="btn btn-ghost btn-sm" id="btnFishModelSync" type="button">同步官网模型与价格</button>' +
      '<span class="field-hint" id="fishModelSyncStatus"></span></div>' +
      '<div class="tts-model-catalog hidden" id="fishModelCatalog"></div>' +
      sw('fish.taiwaneseLLM', !!f.taiwaneseLLM, '台语朗读时启用 AI 台语改写') +
      '<div class="field-hint" style="margin:-8px 0 14px">开启后，「台语化朗读」在内置台语词典之上，再调用下方「AI 情感标签」里配置的供应商改写一遍；AI 失败时自动回落到词典结果。</div>' +
      '</div>' +

      '<div class="fish-presets">' +
      '<div class="fish-presets-head"><h4>预置音色</h4><span class="tag" id="fishPresetCount">0</span>' +
      '<span class="fish-preset-dirty hidden" id="fishPresetDirty">有未保存的更改</span></div>' +
      '<div class="fish-preset-tools">' +
      '<input class="input" id="fishPresetSearch" placeholder="搜索名称、介绍或音色 ID" aria-label="搜索预置音色">' +
      '<span class="field-hint" id="fishPresetFilter"></span><span class="sp"></span>' +
      '<button class="btn btn-ghost btn-xs" id="btnFishSyncInfo" type="button">同步官网信息</button>' +
      '<button class="btn btn-ghost btn-xs" id="btnFishBrowse" type="button">浏览公共音色库</button></div>' +
      '<div class="field-hint" style="margin-bottom:9px">这里的音色会出现在前台「FishAudio 预置音色」分组；眼睛按钮可隐藏，隐藏后仅后台可见。▶ 直接试听，不写入合成记录。</div>' +
      '<div class="fish-preset-list" id="fishPresetList"></div>' +
      '<details class="fish-manual"><summary>手动添加音色 ID</summary>' +
      '<div class="fish-manual-grid">' +
      '<input class="input" id="fishManualName" placeholder="显示名称（留空用官网名称）" maxlength="40">' +
      '<input class="input mono" id="fishManualId" placeholder="FishAudio 模型 ID">' +
      '<button class="btn btn-ghost btn-sm" id="btnFishManualAdd" type="button">添加</button>' +
      '</div>' +
      '<div class="preset-langs" id="fishManualLangs" style="margin-top:8px">' +
      VOICE_LANGS.map(function (x) {
        return '<label class="switchline" title="' + esc(x[1]) + '">' +
          '<input type="checkbox" data-lang="' + x[0] + '"> ' + esc(x[1]) + '</label>';
      }).join('') +
      '</div>' +
      '<div class="field-hint" style="margin-top:6px">只填音色 ID 也会自动同步官网的名称、介绍和支持语言。下方语言勾选仅在官网识别失败时作为兜底。ID 留空表示使用 FishAudio 默认音色。</div></details>' +
      '</div>' +

      '</div></div></div>' +

      // AI 情感标签增强：整行展示，先配置供应商，再分别调两套提示词
      '<div class="panel enhance-panel" style="grid-column:1/-1">' +
      '<div class="panel-head enhance-head">' +
      '<div class="enhance-title"><h3>AI 情感标签</h3>' +
      '<p>先让第三方模型把原文改写成带情绪、停顿和语气标签的文本，再交给 TTS。AI 失败时自动回落到原文，不阻断合成。</p></div>' +
      '<span class="sp"></span>' +
      '<span class="enhance-state" id="enhanceState">未启用</span>' +
      '</div>' +
      '<div class="enhance-signal" aria-hidden="true">' +
      '<span class="enh-step"><i></i><span>原文</span></span>' +
      '<span class="enh-arrow">→</span>' +
      '<span class="enh-step is-ai"><i></i><span>AI 标注情绪</span></span>' +
      '<span class="enh-arrow">→</span>' +
      '<span class="enh-step"><i></i><span>FishAudio / MiMo 成声</span></span>' +
      '</div>' +
      '<div class="panel-body">' +
      '<div class="enhance-cols">' +

      '<section class="enhance-config">' +
      '<div class="enhance-section-head"><h4>AI 供应商</h4><span>可配置多个，选一个启用</span><span class="sp"></span>' +
      '<button class="btn btn-ghost btn-xs" type="button" data-enh-add>+ 新增供应商</button></div>' +
      '<div class="enhance-switches">' +
      sw('enhance.enabled', !!en.enabled, '启用 AI 标签增强') +
      sw('enhance.requireLogin', !!en.requireLogin, '需要登录后使用') +
      '</div>' +
      '<div class="enh-provider-list" id="enhanceProviderList">' + enhProviderListHTML() + '</div>' +
      '<div class="enh-provider-editor" id="enhanceProviderEditor">' + enhProviderEditorHTML() + '</div>' +
      '</section>' +

      '<section class="enhance-prompts">' +
      '<div class="enhance-section-head"><h4>提示词</h4><span>两套标签语法分别适配</span><span class="sp"></span></div>' +
      '<div class="tabs enhance-tabs" id="enhanceTabs" role="tablist">' +
      '<button type="button" role="tab" data-enh-tab="fish" aria-selected="true" class="on">FishAudio</button>' +
      '<button type="button" role="tab" data-enh-tab="mimo" aria-selected="false">MiMo</button>' +
      '</div>' +
      '<div class="enh-prompt-pane" data-enh-pane="fish">' +
      sw('enhance.fishEnabled', !!en.fishEnabled, 'FishAudio 使用标签增强') +
      field('FishAudio 提示词',
        '<textarea class="textarea enh-prompt-ta" data-k="enhance.fishPrompt" rows="13" spellcheck="false">' + esc(en.fishPrompt) + '</textarea>',
        'S3 Pro / Drama 3：方括号写声音指导，尖括号包裹局部词句；台词会自动追加到提示词末尾') +
      '<div class="enh-tagset"><span>[声音指导]</span><span>&lt;whisper&gt;</span><span>&lt;soft&gt;</span><span>&lt;slow&gt;</span><span>&lt;emphasis&gt;</span><span>&lt;stress&gt;</span></div>' +
      '<button class="btn btn-ghost btn-xs" data-enh-reset="fish" type="button">恢复默认提示词</button>' +
      '</div>' +
      '<div class="enh-prompt-pane hidden" data-enh-pane="mimo">' +
      sw('enhance.mimoEnabled', !!en.mimoEnabled, 'MiMo 使用标签增强') +
      field('MiMo 提示词',
        '<textarea class="textarea enh-prompt-ta" data-k="enhance.mimoPrompt" rows="13" spellcheck="false">' + esc(en.mimoPrompt) + '</textarea>',
        '开头风格标签加句内音频标签；文字设计音色模型会跳过增强') +
      '<div class="enh-tagset"><span>(温柔 稍慢)</span><span>(轻笑)</span><span>(叹气)</span><span>(压低声音)</span></div>' +
      '<button class="btn btn-ghost btn-xs" data-enh-reset="mimo" type="button">恢复默认提示词</button>' +
      '</div>' +
      '</section>' +

      '</div>' +

      '<div class="enhance-test">' +
      '<div class="enhance-test-head"><div><h4>试跑一次</h4>' +
      '<p>用当前表单里的供应商和提示词，验证返回的标签是否符合预期。</p></div>' +
      '<span class="sp"></span><span class="enhance-test-for" id="enhanceTestFor">FishAudio 提示词</span></div>' +
      '<div class="enhance-test-grid">' +
      '<div class="enhance-test-input">' +
      '<label for="enhanceTestText">测试文本</label>' +
      '<textarea class="textarea" id="enhanceTestText" rows="4" spellcheck="false">其实我早就知道了。只是没想到，你会亲口告诉我。</textarea>' +
      '<div class="enhance-test-voice" id="enhanceTestVoiceRow">' +
      '<label for="enhanceTestVoice">试听音色</label>' +
      '<select class="input" id="enhanceTestVoice"><option value="">FishAudio 默认音色</option></select></div>' +
      '<div class="enhance-test-voice hidden" id="enhanceTestMimoVoiceRow">' +
      '<label for="enhanceTestMimoVoice">试听音色</label>' +
      '<select class="input" id="enhanceTestMimoVoice">' +
      '<option value="">MiMo 默认预置音色</option>' +
      mimoRefVoices.map(function (v) {
        return '<option value="' + esc(v.voice) + '">' + esc(v.name) + '</option>';
      }).join('') +
      '</select></div>' +
      '<label class="switchline" style="margin-top:8px"><input type="checkbox" id="enhanceTestSynth" checked> <span>同时调用 TTS 合成试听</span></label>' +
      '<div class="field-hint">可选择要试听的具体音色；试听不会写入合成记录。</div>' +
      '</div>' +
      '<div class="enhance-test-result">' +
      '<div class="enhance-test-result-head"><span>AI 输出</span><span class="sp"></span><span id="enhanceTestMeta"></span></div>' +
      '<div class="enhance-out" id="enhanceTestOut">点击「测试标签增强」查看效果</div>' +
      '<div class="enhance-test-audio hidden" id="enhanceTestAudioWrap" style="margin-top:10px">' +
      '<div class="enhance-test-result-head"><span>TTS 试听</span><span class="sp"></span><span id="enhanceTestAudioMeta"></span></div>' +
      '<audio id="enhanceTestAudio" controls preload="auto" style="width:100%"></audio>' +
      '</div>' +
      '</div>' +
      '</div>' +
      '<div class="enhance-test-actions">' +
      '<button class="btn btn-primary btn-sm" id="btnEnhanceTest" type="button">测试标签增强</button>' +
      '<button class="btn btn-ghost btn-sm" id="btnDirectSynth" type="button">直接试听</button>' +
      '<span id="enhanceTestStatus" class="field-hint"></span>' +
      '</div>' +
      '</div>' +

      '</div></div>' +

      // 样本
      '<div class="panel" style="grid-column:1/-1"><div class="panel-head"><h3>全部音色样本</h3><span class="sp"></span>' +
      '<span class="hint">' + voiceRes.total + ' 个 · ' + bytes(voiceRes.voiceBytes) + '</span></div>' +
      '<div class="panel-note" style="margin:0 0 10px">在这里点「发布」即可把音色加入全站公共音色目录，点「取消发布」将其移除。克隆音色和文字设计音色需先在前台音色工坊保存；没有音频样本的音色不能发布。</div>' +
      '<div style="max-height:300px;overflow:auto">' +
      (voiceRes.voices.length
        ? '<table class="tbl" id="voiceAdminTable"><thead><tr><th>名称</th><th style="width:80px">时长</th>' +
          '<th style="width:80px">大小</th><th style="width:70px">来源</th><th style="width:92px">官方发布</th><th style="width:90px">Fish 模型</th>' +
          '<th style="width:130px">语言</th><th style="width:50px"></th></tr></thead><tbody>' +
          voiceRes.voices.map(function (v) {
            const src = v.source === 'record' ? '录音' : v.source === 'design' ? '文字设计' : '上传';
            const langTags = (v.langs || []).length
              ? v.langs.map(function (l) {
                  return '<span class="tag ' + (l === 'nan' ? 'tag-lang-nan' : '') + '" style="height:18px;font-size:10px">' + esc(l) + '</span>';
                }).join(' ')
              : '<span style="color:var(--text-3);font-size:11px">—</span>';
            return '<tr data-vid="' + v.id + '"><td style="color:var(--text)">' + esc(v.name) +
              (v.published ? ' <span class="tag tag-official" style="height:18px;font-size:10px">官方发布</span>' : '') + '</td>' +
              '<td class="mono" style="font-size:11.5px">' + (v.durationMs ? window.UI.dur(v.durationMs) : '—') + '</td>' +
              '<td class="mono" style="font-size:11.5px;color:var(--text-3)">' + bytes(v.size) + '</td>' +
              '<td style="font-size:11.5px">' + src + '</td>' +
              '<td><button class="tag ' + (v.published ? 'tag-accent' : 'tag-off') + '" data-vpub="' + v.id +
              '" data-on="' + (v.published ? '1' : '0') + '" style="cursor:pointer">' +
              (v.published ? '取消发布' : '发布') + '</button></td>' +
              '<td style="font-size:11px;color:var(--text-3)">' + (v.fishModelId ? '已创建' : '—') + '</td>' +
              '<td><button class="iconbtn" data-vlang="' + v.id + '" type="button" title="编辑语言标签">' + icon('globe', 11) + '</button> ' + langTags + '</td>' +
              '<td><a class="iconbtn" href="/api/tts/voices/' + v.id + '/audio" target="_blank" rel="noopener">' + icon('play', 11) + '</a></td></tr>';
          }).join('') + '</tbody></table>'
        : '<div class="empty" style="border:0">暂无样本</div>') +
      '</div></div>' +

      '</div>' +

      // 保存条：始终贴在视口底部，编辑预置列表时不用回滚到页面末尾
      '<div class="tts-savebar">' +
      '<button class="btn btn-primary" id="ttsSave" type="button">保存配置</button>' +
      '<button class="btn btn-ghost" id="btnPreGenDemo" type="button">预生成参考音色试听</button>' +
      '<span id="pregenOut" style="font-size:12px;color:var(--text-3);line-height:1.7"></span>' +
      '<span style="flex:1"></span>' +
      '<span class="field-hint">试听只合成短句，不会写入「合成记录」</span>' +
      '</div>';

    function markPresetDirty() {
      presetDirty = true;
      const d = $('#fishPresetDirty');
      if (d) d.classList.remove('hidden');
    }

    function renderPresets() {
      const list = $('#fishPresetList');
      if (!list) return;
      const q = presetSearch.trim().toLowerCase();
      const match = function (p) {
        return !q || (p.name + ' ' + (p.desc || '') + ' ' + (p.refId || '')).toLowerCase().indexOf(q) >= 0;
      };
      let html = '';
      let visible = 0;
      if (!q) {
        html += '<div class="fish-preset-row is-default">' +
          '<button class="ref-play" data-pv="__default" type="button" title="试听默认音色">▶</button>' +
          '<div class="fp-main"><div class="fp-name"><span class="fp-title">默认音色</span>' +
          '<span class="tag tag-accent">内置</span></div>' +
          '<div class="fp-desc">无需音色 ID，由 FishAudio 自动选择</div></div></div>';
      }
      presets.forEach(function (p, i) {
        if (!match(p)) return;
        visible++;
        const langCount = (p.langs || []).length;
        html += '<div class="fish-preset-row' + (p.hidden ? ' is-hidden' : '') + '" data-i="' + i + '">' +
          '<button class="ref-play" data-pv="' + esc(p.refId) + '" type="button" title="试听">▶</button>' +
          '<div class="fp-main">' +
          '<div class="fp-name"><span class="fp-title" title="' + esc(p.name) + '">' + esc(p.name) + '</span>' +
          (p.hidden ? '<span class="tag tag-off">已隐藏</span>' : '') +
          (p.refId ? '' : '<span class="tag">默认音色</span>') +
          (langCount ? '<span class="tag fp-langcount" title="支持 ' + esc((p.langs || []).join(' / ')) + '">' +
            langCount + ' 语言</span>' : '') + '</div>' +
          (p.desc ? '<div class="fp-desc" title="' + esc(p.desc) + '">' + esc(p.desc) + '</div>' : '') +
          '<div class="fp-id" title="' + esc(p.refId || '未填 ID') + '">' +
            (p.refId ? esc(p.refId) : '未填 ID · 使用默认音色') + '</div>' +
          '<div class="preset-langs-wrap hidden">' + langToggleHTML('preset-' + i, p.langs) + '</div></div>' +
          '<span class="fp-ops">' +
          '<button class="iconbtn" data-pup="' + i + '" type="button" title="上移"' +
            (i === 0 ? ' disabled' : '') + '>' + icon('chevronUp', 12) + '</button>' +
          '<button class="iconbtn" data-pdown="' + i + '" type="button" title="下移"' +
            (i === presets.length - 1 ? ' disabled' : '') + '>' + icon('chevronDown', 12) + '</button>' +
          '<button class="iconbtn" data-plangs="' + i + '" type="button" title="编辑语言标签（已选 ' +
            langCount + ' 个）">' + icon('globe', 12) + '</button>' +
          '<button class="iconbtn" data-pedit="' + i + '" type="button" title="重命名">' + icon('edit', 12) + '</button>' +
          '<button class="iconbtn" data-phide="' + i + '" type="button" title="' +
            (p.hidden ? '恢复前台显示' : '隐藏（前台不显示）') + '">' + icon('eye', 12) + '</button>' +
          '<button class="iconbtn danger" data-pdel="' + i + '" type="button" title="移除">' + icon('trash', 12) + '</button>' +
          '</span></div>';
      });
      if (!presets.length) {
        html += '<div class="fish-presets-empty">还没有自定义预置音色。<br>从公共音色库挑选，或手动填写模型 ID。</div>';
      } else if (!visible && q) {
        html += '<div class="fish-presets-empty">没有匹配「' + esc(presetSearch.trim()) + '」的音色。</div>';
      }
      list.innerHTML = html;
      const count = $('#fishPresetCount');
      if (count) count.textContent = (presets.length + 1) + ' 个';
      const filter = $('#fishPresetFilter');
      if (filter) filter.textContent = q ? '匹配 ' + visible + ' / ' + presets.length : '';
      syncTestVoiceOptions();
    }

    // 试跑音色下拉跟随预置列表变化：新增、删除、改名、隐藏、排序后都重建选项
    function syncTestVoiceOptions() {
      const sel = $('#enhanceTestVoice');
      if (!sel) return;
      const cur = sel.value;
      sel.innerHTML = '<option value="">FishAudio 默认音色</option>' +
        presets.filter(function (p) { return p.refId; }).map(function (p) {
          return '<option value="' + esc(p.refId) + '" data-name="' + esc(p.name) + '">' +
            esc(p.name) + (p.hidden ? '（已隐藏）' : '') + '</option>';
        }).join('');
      const still = Array.prototype.some.call(sel.options, function (o) { return o.value === cur; });
      sel.value = still ? cur : '';
    }

    renderPresets();

    // 自动识别：预置音色缺少语言标签时，静默向 FishAudio 查询一次并直接落库
    let presetLangsSynced = false;
    async function autoDetectPresetLangs() {
      if (presetLangsSynced) return;
      presetLangsSynced = true;
      if (!presets.some(function (p) { return p.refId && !(p.langs || []).length; })) return;
      try {
        const r = await api.post('/api/admin/tts/fish-sync-langs', {});
        const items = (r && r.items) || {};
        const descs = (r && r.descs) || {};
        let changed = false;
        presets.forEach(function (p) {
          const got = items[p.refId];
          if (got && got.length && !(p.langs || []).length) {
            p.langs = got.slice();
            changed = true;
          }
          if (!p.desc && descs[p.refId]) {
            p.desc = descs[p.refId];
            changed = true;
          }
        });
        if (changed) renderPresets();
      } catch (e) { /* 上游不可用时静默，不打扰配置流程 */ }
    }
    autoDetectPresetLangs();

    // ===== AI 情感标签增强 =====
    let enhanceTab = 'fish';
    let enhanceDefaults = null;

    function enhanceEndpointPath(format) {
      if (format === 'openai_responses') return '/responses';
      if (format === 'anthropic_messages') return '/messages';
      return '/chat/completions';
    }

    function collectEnhance() {
      collectEnhanceProviderFields();
      const panel = $('#adminContent').querySelector('.enhance-panel');
      const got = panel ? (collect(panel).enhance || {}) : {};
      return Object.assign({}, en, got, {
        providers: enhProviders.map(function (p) { return Object.assign({}, p); }),
        activeProvider: enhActiveId
      });
    }

    function enhanceSpecText(s) {
      return esc(String(s || '')).replace(
        /\[[^\]\n]{1,80}\]|\([^\)\n]{1,80}\)|（[^）\n]{1,80}）|&lt;\/?[a-zA-Z][a-zA-Z0-9]*&gt;/g,
        function (m) {
          return '<mark class="enh-tag">' + m + '</mark>';
        });
    }

    function syncEnhanceModelOptions() {
      const p = enhEditingProvider();
      const list = $('#enhanceModelList');
      const sel = $('#enhanceModelSelect');
      const hint = $('#enhanceModelsHint');
      if (!list || !sel) return;
      const models = p ? (enhModelCache[p.id] || []) : [];
      const key = (p ? p.id : '') + '|' + models.join('\n');
      if (enhModelRenderKey === key) return;
      enhModelRenderKey = key;
      list.innerHTML = models.map(function (m) {
        return '<option value="' + esc(m) + '"></option>';
      }).join('');
      sel.innerHTML = '<option value="">' +
        (models.length ? '从接口获取的模型…' : '尚未拉取模型') + '</option>' +
        models.map(function (m) {
          return '<option value="' + esc(m) + '">' + esc(m) + '</option>';
        }).join('');
      sel.disabled = !models.length;
      if (hint) {
        hint.textContent = models.length
          ? '已获取 ' + models.length + ' 个模型，可直接选择或手动输入'
          : '可手动输入模型名，也可以从供应商接口拉取';
      }
    }

    function syncEnhanceState() {
      const c = collectEnhance();
      const active = enhActiveProvider();
      const state = $('#enhanceState');
      if (state) {
        const ready = !!(c.enabled && active && active.baseUrl && active.model && active.apiKey &&
          (c.fishEnabled || c.mimoEnabled));
        state.className = 'enhance-state' + (ready ? ' is-on' : (c.enabled ? ' is-warn' : ''));
        state.textContent = ready ? '已就绪' : (c.enabled ? '配置未完成' : '未启用');
      }
      syncEnhanceModelOptions();
      const edit = enhEditingProvider();
      const ep = $('#enhanceEndpoint');
      if (ep) {
        const base = String((edit && edit.baseUrl) || '').trim().replace(/\/+$/, '');
        const suffix = enhanceEndpointPath(edit && edit.format);
        ep.innerHTML = base
          ? '<span>请求地址</span><code class="mono">' +
            esc(base.slice(-suffix.length) === suffix ? base : base + suffix) + '</code>'
          : '<span>请求地址</span><code class="mono">填写接口地址后自动拼接 ' + esc(suffix) + '</code>';
      }
      const forEl = $('#enhanceTestFor');
      if (forEl) {
        forEl.textContent = (enhanceTab === 'fish' ? 'FishAudio' : 'MiMo') + ' 提示词' +
          (edit ? ' · ' + (edit.name || '未命名供应商') : '');
      }
      const testBtn = $('#btnEnhanceTest');
      if (testBtn) testBtn.disabled = !edit || !edit.baseUrl || !edit.model;
    }

    async function fetchEnhanceModels() {
      const p = collectEnhanceProviderFields();
      const btn = $('#btnEnhFetchModels');
      const hint = $('#enhanceModelsHint');
      if (!p || !btn) return;
      if (!String(p.baseUrl || '').trim()) { toast('先填写接口地址', 'err'); return; }
      if (!String(p.apiKey || '').trim()) { toast('先填写 API Key；免鉴权网关可填任意占位值', 'err'); return; }
      btn.disabled = true;
      btn.innerHTML = '<span class="spinner"></span> 拉取中';
      if (hint) hint.textContent = '正在请求模型列表…';
      try {
        const r = await api.post('/api/admin/tts/enhance/models', {
          provider: Object.assign({}, p)
        });
        const models = Array.isArray(r.models) ? r.models : [];
        enhModelCache[p.id] = models;
        enhModelRenderKey = '';
        syncEnhanceModelOptions();
        if (!models.length && hint) hint.textContent = '接口返回了 0 个模型，可手动输入模型名';
        toast(models.length ? '已获取 ' + models.length + ' 个模型' : '接口没有返回模型，可手动输入', models.length ? 'ok' : 'err');
      } catch (e) {
        if (hint) hint.textContent = '拉取失败：' + e.message + '（仍可手动输入模型名）';
        toast(e.message, 'err');
      }
      btn.disabled = false;
      btn.textContent = '拉取模型';
    }

    function setEnhanceTab(tab) {
      if (tab !== 'fish' && tab !== 'mimo') tab = 'fish';
      enhanceTab = tab;
      const tabs = $('#enhanceTabs');
      if (tabs) {
        tabs.querySelectorAll('[data-enh-tab]').forEach(function (b) {
          const on = b.getAttribute('data-enh-tab') === tab;
          b.classList.toggle('on', on);
          b.setAttribute('aria-selected', on ? 'true' : 'false');
        });
      }
      $('#adminContent').querySelectorAll('[data-enh-pane]').forEach(function (p) {
        p.classList.toggle('hidden', p.getAttribute('data-enh-pane') !== tab);
      });
      const voiceRow = $('#enhanceTestVoiceRow');
      if (voiceRow) voiceRow.classList.toggle('hidden', tab !== 'fish');
      const mimoRow = $('#enhanceTestMimoVoiceRow');
      if (mimoRow) mimoRow.classList.toggle('hidden', tab !== 'mimo');
      syncEnhanceState();
    }

    const enhTabs = $('#enhanceTabs');
    if (enhTabs) {
      enhTabs.addEventListener('click', function (e) {
        const b = e.target.closest('[data-enh-tab]');
        if (b) setEnhanceTab(b.getAttribute('data-enh-tab'));
      });
    }
    const enhPanel = $('#adminContent').querySelector('.enhance-panel');
    if (enhPanel) {
      enhPanel.addEventListener('input', function (e) {
        const el = e.target.closest ? e.target.closest('[data-enh-field]') : null;
        if (el) {
          const p = enhEditingProvider();
          const k = el.getAttribute('data-enh-field');
          if (p) {
            const v = el.type === 'number'
              ? (el.value === '' ? 0 : Number(el.value))
              : el.value;
            if ((k === 'baseUrl' || k === 'format') && p[k] !== v) {
              delete enhModelCache[p.id];
              enhModelRenderKey = '';
            }
            p[k] = v;
            if (k === 'name') {
              const head = $('#enhanceProviderEditor');
              const nameEl = head ? head.querySelector('.enh-provider-editor-head p') : null;
              if (nameEl) nameEl.textContent = v || '未命名供应商';
            }
            if (k === 'name' || k === 'model' || k === 'baseUrl' || k === 'format') {
              renderEnhanceProviderListOnly();
            }
          }
        }
        syncEnhanceState();
      });
      enhPanel.addEventListener('change', function (e) {
        const el = e.target;
        if (el.matches && el.matches('input[name="enhActive"]')) {
          collectEnhanceProviderFields();
          setEnhanceActive(el.value);
          return;
        }
        if (el.id === 'enhanceModelSelect') {
          const p = collectEnhanceProviderFields();
          const mi = $('#enhanceProviderEditor').querySelector('[data-enh-field="model"]');
          if (p && el.value) {
            p.model = el.value;
            if (mi) mi.value = el.value;
          }
          syncEnhanceState();
          return;
        }
        if (el.matches && el.matches('[data-enh-field]')) syncEnhanceState();
      });
      enhPanel.addEventListener('click', async function (e) {
        const add = e.target.closest('[data-enh-add]');
        if (add) { newEnhanceProvider(); return; }
        const edit = e.target.closest('[data-enh-edit]');
        if (edit) {
          collectEnhanceProviderFields();
          enhEditingId = edit.getAttribute('data-enh-edit');
          renderEnhanceProviderUI();
          return;
        }
        const del = e.target.closest('[data-enh-del]');
        if (del) { deleteEnhanceProvider(del.getAttribute('data-enh-del')); return; }
        const act = e.target.closest('[data-enh-make-active]');
        if (act) {
          collectEnhanceProviderFields();
          setEnhanceActive(act.getAttribute('data-enh-make-active'));
          return;
        }
        const fetchBtn = e.target.closest('#btnEnhFetchModels');
        if (fetchBtn) await fetchEnhanceModels();
      });
    }
    $('#adminContent').querySelectorAll('[data-enh-reset]').forEach(function (btn) {
      btn.addEventListener('click', async function () {
        try {
          if (!enhanceDefaults) enhanceDefaults = await api.get('/api/admin/tts/enhance/defaults');
          const which = btn.getAttribute('data-enh-reset');
          const el = $('#adminContent').querySelector('[data-k="enhance.' + which + 'Prompt"]');
          if (!el) return;
          el.value = which === 'fish' ? enhanceDefaults.fishPrompt : enhanceDefaults.mimoPrompt;
          syncEnhanceState();
          toast('已恢复默认提示词，记得保存配置', 'ok');
        } catch (e) { toast(e.message, 'err'); }
      });
    });

    async function runEnhanceSynth(text) {
      const voiceSel = $('#enhanceTestVoice');
      const picked = voiceSel && enhanceTab === 'fish' ? voiceSel.selectedOptions[0] : null;
      const mimoSel = $('#enhanceTestMimoVoice');
      const s = await api.post('/api/admin/tts/enhance/synth', {
        text: text, target: enhanceTab,
        refId: picked ? voiceSel.value : '',
        voiceName: picked ? (picked.getAttribute('data-name') || '') : '',
        voice: enhanceTab === 'mimo' && mimoSel ? mimoSel.value : ''
      });
      const aWrap = $('#enhanceTestAudioWrap');
      const aEl = $('#enhanceTestAudio');
      const aMeta = $('#enhanceTestAudioMeta');
      aEl.src = s.audio;
      aMeta.textContent = (s.ms || 0) + 'ms · ' + (s.voice || '') + ' · ' + (s.model || '') +
        (s.duration ? ' · ' + (s.duration / 1000).toFixed(1) + 's' : '');
      aWrap.classList.remove('hidden');
      aEl.play().catch(function () {});
      return s;
    }

    const directBtn = $('#btnDirectSynth');
    if (directBtn) {
      directBtn.addEventListener('click', async function () {
        const text = ($('#enhanceTestText').value || '').trim();
        const status = $('#enhanceTestStatus');
        if (!text) { toast('请填写测试文本', 'err'); return; }
        directBtn.disabled = true;
        directBtn.innerHTML = '<span class="spinner"></span> 合成中';
        status.textContent = '';
        try {
          await runEnhanceSynth(text);
          status.innerHTML = '<span class="tag tag-free">试听完成（未调用 AI）</span>';
        } catch (e) {
          status.innerHTML = '<span class="tag tag-off">试听失败：' + esc(e.message) + '</span>';
        }
        directBtn.disabled = false;
        directBtn.textContent = '直接试听';
      });
    }

    const enhTestBtn = $('#btnEnhanceTest');
    if (enhTestBtn) {
      enhTestBtn.addEventListener('click', async function () {
        const text = ($('#enhanceTestText').value || '').trim();
        const out = $('#enhanceTestOut');
        const meta = $('#enhanceTestMeta');
        const status = $('#enhanceTestStatus');
        if (!text) { toast('请填写测试文本', 'err'); return; }
        const editP = collectEnhanceProviderFields();
        if (!editP) { toast('请先添加 AI 供应商', 'err'); return; }
        if (!String(editP.baseUrl || '').trim() || !String(editP.model || '').trim() ||
          !String(editP.apiKey || '').trim()) {
          toast('先补全供应商的接口地址、模型和 API Key', 'err');
          return;
        }
        enhTestBtn.disabled = true;
        enhTestBtn.innerHTML = '<span class="spinner"></span> 测试中';
        status.textContent = '';
        out.classList.remove('is-error');
        out.textContent = 'AI 正在生成标签…';
        meta.textContent = '';
        try {
          const promptEl = $('#adminContent').querySelector('[data-k="enhance.' + enhanceTab + 'Prompt"]');
          const r = await api.post('/api/admin/tts/enhance/test', {
            text: text,
            target: enhanceTab,
            provider: Object.assign({}, editP),
            prompt: promptEl ? promptEl.value : ''
          });
          out.innerHTML = enhanceSpecText(r.output);
          meta.textContent = (r.ms || 0) + 'ms · ' + (r.model || '') + ' · ' + enhFormatLabel(r.format);
          status.innerHTML = '<span class="tag tag-free">AI 标签通过</span>';
          const synthOn = $('#enhanceTestSynth');
          const aWrap = $('#enhanceTestAudioWrap');
          const aEl = $('#enhanceTestAudio');
          aEl.pause(); aEl.removeAttribute('src'); aWrap.classList.add('hidden');
          if (synthOn && synthOn.checked) {
            enhTestBtn.innerHTML = '<span class="spinner"></span> 合成中';
            try {
              await runEnhanceSynth(r.output);
              status.innerHTML = '<span class="tag tag-free">测试通过</span>';
            } catch (se) {
              status.innerHTML = '<span class="tag tag-free">AI 标签通过</span> <span class="tag tag-off">TTS 失败：' + esc(se.message) + '</span>';
            }
          }
        } catch (e) {
          out.textContent = e.message;
          out.classList.add('is-error');
          status.innerHTML = '<span class="tag tag-off">测试失败</span>';
        }
        enhTestBtn.disabled = false;
        enhTestBtn.textContent = '测试标签增强';
      });
    }
    // 在线同步供应商模型与价格：MiMo 走 /models，FishAudio 解析官方价格文档
    function renderTtsCatalog(box, data, provider) {
      const models = data.models || [];
      const rows = models.map(function (m) {
        let actions = '';
        if (provider === 'mimo') {
          const l = String(m.id || '').toLowerCase();
          const roles = [];
          if (l.indexOf('voiceclone') >= 0) roles.push(['model', '克隆']);
          if (l.indexOf('voicedesign') >= 0) roles.push(['designModel', '设计']);
          if (l.slice(-4) === '-tts' || (l.indexOf('tts') >= 0 && l.indexOf('voice') < 0)) roles.push(['presetModel', '预置']);
          actions = roles.map(function (r) {
            return '<button class="btn btn-quiet btn-xs" type="button" data-model-field="' + r[0] +
              '" data-model-id="' + esc(m.id) + '">' + r[1] + '</button>';
          }).join(' ');
        } else if (!m.deprecated) {
          actions = '<button class="btn btn-quiet btn-xs" type="button" data-fish-default="' +
            esc(m.id) + '">设为默认</button>';
        }
        return '<tr><td class="mono" style="font-size:11.5px">' + esc(m.id) +
          (m.deprecated ? ' <span class="tag tag-off" style="height:17px;font-size:10px">已弃用</span>' : '') +
          '</td><td style="font-size:11.5px">' + esc(m.price || '以官网公告为准') + '</td>' +
          '<td style="font-size:11px;color:var(--text-3)">' + esc(m.note || '—') + '</td>' +
          '<td style="text-align:right">' + actions + '</td></tr>';
      }).join('');
      box.innerHTML = '<table class="tbl"><thead><tr><th>模型</th><th>价格</th><th>说明</th><th></th></tr></thead><tbody>' +
        (rows || '<tr><td colspan="4" style="color:var(--text-3)">没有返回可用的语音模型</td></tr>') + '</tbody></table>' +
        (data.warning ? '<div class="field-hint" style="padding:8px 10px 0">' + esc(data.warning) + '</div>' : '') +
        '<div class="field-hint" style="padding:4px 10px 10px">来源：<a href="' + esc(data.source || '#') +
        '" target="_blank" rel="noopener">' + esc(data.source || '') + '</a></div>';
      box.classList.remove('hidden');
      box.onclick = function (e) {
        const field = e.target.closest('[data-model-field]');
        if (field) {
          const el = $('#adminContent').querySelector('[data-k="' + field.getAttribute('data-model-field') + '"]');
          if (el) {
            el.value = field.getAttribute('data-model-id');
            toast('已填入模型字段，记得保存配置', 'ok');
          }
          return;
        }
        const def = e.target.closest('[data-fish-default]');
        if (def) {
          const el = $('#adminContent').querySelector('[data-k="fish.defaultModel"]');
          if (el) {
            el.value = def.getAttribute('data-fish-default');
            toast('已设为默认模型，记得保存配置', 'ok');
          }
        }
      };
    }

    function mergeFishModelList(models) {
      const ta = $('#adminContent').querySelector('[data-k="fish.modelsRaw"]');
      if (!ta) return;
      const current = String(ta.value || '').split(/\n+/).map(function (s) { return s.trim(); }).filter(Boolean);
      const merged = [];
      current.concat(models.filter(function (m) { return !m.deprecated; }).map(function (m) { return m.id; }))
        .forEach(function (id) { if (id && merged.indexOf(id) < 0) merged.push(id); });
      ta.value = merged.join('\n');
    }

    async function syncTtsModels(provider) {
      const fish = provider === 'fish';
      const btn = $(fish ? '#btnFishModelSync' : '#btnMimoModelSync');
      const status = $(fish ? '#fishModelSyncStatus' : '#mimoModelSyncStatus');
      const box = $(fish ? '#fishModelCatalog' : '#mimoModelCatalog');
      if (!btn || !status || !box) return;
      btn.disabled = true;
      btn.innerHTML = '<span class="spinner"></span> 同步中';
      status.textContent = '';
      try {
        const data = await api.get('/api/admin/tts/models?provider=' + provider);
        if (fish) mergeFishModelList(data.models || []);
        renderTtsCatalog(box, data, provider);
        status.innerHTML = '<span class="tag tag-free">已同步 ' + (data.models || []).length + ' 个模型' +
          (fish ? '，已合并到模型列表' : '') + '</span>' +
          (fish ? ' <span class="field-hint">保存配置后生效</span>' : '') +
          (data.warning ? ' <span class="field-hint">' + esc(data.warning) + '</span>' : '');
      } catch (e) {
        status.innerHTML = '<span class="tag tag-off">' + esc(e.message) + '</span>';
      }
      btn.disabled = false;
      btn.textContent = fish ? '同步官网模型与价格' : '同步在线模型与价格';
    }

    const mimoSyncBtn = $('#btnMimoModelSync');
    if (mimoSyncBtn) mimoSyncBtn.addEventListener('click', function () { syncTtsModels('mimo'); });
    const fishSyncBtn = $('#btnFishModelSync');
    if (fishSyncBtn) fishSyncBtn.addEventListener('click', function () { syncTtsModels('fish'); });

    setEnhanceTab('fish');

    // 预置列表：试听、语言、排序、重命名、隐藏、移除
    const presetList = $('#fishPresetList');
    presetList.addEventListener('click', function (e) {
      const play = e.target.closest('[data-pv]');
      if (play) {
        const ref = play.getAttribute('data-pv');
        playFishPreview(play, ref === '__default' ? '' : ref);
        return;
      }
      const langsBtn = e.target.closest('[data-plangs]');
      if (langsBtn) {
        const i = Number(langsBtn.getAttribute('data-plangs'));
        const row = presetList.querySelector('.fish-preset-row[data-i="' + i + '"]');
        const wrap = row && row.querySelector('.preset-langs-wrap');
        if (wrap) wrap.classList.toggle('hidden');
        return;
      }
      const move = function (i, j) {
        if (j < 0 || j >= presets.length) return;
        const tmp = presets[i];
        presets[i] = presets[j];
        presets[j] = tmp;
        stopFishPreview();
        renderPresets();
        markPresetDirty();
      };
      const up = e.target.closest('[data-pup]');
      if (up) {
        move(Number(up.getAttribute('data-pup')), Number(up.getAttribute('data-pup')) - 1);
        return;
      }
      const down = e.target.closest('[data-pdown]');
      if (down) {
        const i = Number(down.getAttribute('data-pdown'));
        move(i, i + 1);
        return;
      }
      const edit = e.target.closest('[data-pedit]');
      if (edit) {
        const i = Number(edit.getAttribute('data-pedit'));
        const p = presets[i];
        if (!p) return;
        const name = prompt('修改显示名称', p.name);
        if (!name || !name.trim()) return;
        p.name = name.trim().slice(0, 40);
        stopFishPreview();
        renderPresets();
        markPresetDirty();
        return;
      }
      const hide = e.target.closest('[data-phide]');
      if (hide) {
        const i = Number(hide.getAttribute('data-phide'));
        const p = presets[i];
        if (!p) return;
        p.hidden = !p.hidden;
        stopFishPreview();
        renderPresets();
        markPresetDirty();
        return;
      }
      const del = e.target.closest('[data-pdel]');
      if (del) {
        const i = Number(del.getAttribute('data-pdel'));
        if (!presets[i]) return;
        presets.splice(i, 1);
        stopFishPreview();
        renderPresets();
        markPresetDirty();
      }
    });
    // 搜索：只过滤显示，不改动预置列表本身
    const presetSearchEl = $('#fishPresetSearch');
    if (presetSearchEl) {
      presetSearchEl.addEventListener('input', function () {
        presetSearch = presetSearchEl.value;
        renderPresets();
      });
    }
    // 同步官网信息：按已保存配置重新拉取语言、方言和音色介绍
    const fishSyncInfoBtn = $('#btnFishSyncInfo');
    if (fishSyncInfoBtn) {
      fishSyncInfoBtn.addEventListener('click', async function () {
        fishSyncInfoBtn.disabled = true;
        const oldLabel = fishSyncInfoBtn.textContent;
        fishSyncInfoBtn.innerHTML = '<span class="spinner"></span> 同步中';
        try {
          const r = await api.post('/api/admin/tts/fish-sync-langs', { force: true });
          const items = (r && r.items) || {};
          const descs = (r && r.descs) || {};
          let changed = false;
          presets.forEach(function (p) {
            if (!p.refId) return;
            if (items[p.refId] && items[p.refId].length) {
              p.langs = items[p.refId].slice();
              changed = true;
            }
            if (!p.desc && descs[p.refId]) {
              p.desc = descs[p.refId];
              changed = true;
            }
          });
          if (changed) renderPresets();
          toast('已同步 ' + (r.synced || 0) + ' 个音色' +
            (r.failed ? '，' + r.failed + ' 个未取到官网信息' : ''), 'ok');
        } catch (e) {
          toast(e.message, 'err');
        }
        fishSyncInfoBtn.disabled = false;
        fishSyncInfoBtn.textContent = oldLabel;
      });
    }
    // 语言勾选：勾完立即写回内存并在名称旁显示标签
    presetList.addEventListener('change', function (e) {
      const box = e.target.closest('input[data-lang]');
      if (!box) return;
      const wrap = box.closest('[data-langs-for]');
      if (!wrap) return;
      const prefix = wrap.getAttribute('data-langs-for');
      if (prefix.indexOf('preset-') !== 0) return;
      const i = Number(prefix.slice(7));
      const p = presets[i];
      if (!p) return;
      const lang = box.getAttribute('data-lang');
      const checked = box.checked;
      p.langs = p.langs || [];
      const idx = p.langs.indexOf(lang);
      if (checked && idx < 0) p.langs.push(lang);
      if (!checked && idx >= 0) p.langs.splice(idx, 1);
      const fpName = wrap.parentElement && wrap.parentElement.querySelector('.fp-name');
      if (fpName) {
        const tags = (p.langs || []).map(function (l) {
          return ' <span class="tag ' + (l === 'nan' ? 'tag-lang-nan' : '') + '">' + esc(l) + '</span>';
        }).join('');
        fpName.innerHTML = esc(p.name) + (p.refId ? '' : ' <span class="tag">默认音色</span>') + tags;
      }
      markPresetDirty();
    });

    // 手动添加：输入模型 ID 后自动从官网同步名称、介绍和语言；名称留空则用官网标题
    const manualBtn = $('#btnFishManualAdd');
    if (manualBtn) {
      manualBtn.addEventListener('click', async function () {
        const nameEl = $('#fishManualName');
        const idEl = $('#fishManualId');
        let name = nameEl.value.trim();
        const refId = idEl.value.trim();
        if (refId && presets.some(function (p) { return p.refId === refId; })) {
          toast('这个音色 ID 已经在列表里了');
          return;
        }
        if (!refId && !name) { toast('请填写显示名称或音色 ID', 'err'); return; }
        const manualWrap = $('#fishManualLangs');
        const manualLangs = [];
        if (manualWrap) {
          manualWrap.querySelectorAll('input[data-lang]:checked').forEach(function (b) {
            manualLangs.push(b.getAttribute('data-lang'));
          });
        }
        const resetManual = function () {
          nameEl.value = '';
          idEl.value = '';
          if (manualWrap) {
            manualWrap.querySelectorAll('input[data-lang]').forEach(function (b) { b.checked = false; });
          }
        };
        if (!refId) {
          presets.push({ name: name.slice(0, 40), refId: '', desc: '', hidden: false, langs: manualLangs });
          resetManual();
          renderPresets();
          markPresetDirty();
          toast('已加入预置音色，记得保存配置', 'ok');
          return;
        }
        manualBtn.disabled = true;
        const oldLabel = manualBtn.textContent;
        manualBtn.innerHTML = '<span class="spinner"></span> 识别中';
        let info = null;
        try {
          info = await api.get('/api/admin/tts/fish-model?id=' + encodeURIComponent(refId));
        } catch (e) {
          toast('官网信息获取失败：' + e.message + '，将按手动填写添加', 'err');
        }
        manualBtn.disabled = false;
        manualBtn.textContent = oldLabel;
        const officialTitle = info && (info.title || '').replace(/\|/g, ' ').replace(/\s+/g, ' ').trim();
        const displayName = (name || officialTitle || '').slice(0, 40);
        if (!displayName) {
          toast('没拿到官网名称，请手动填写显示名称后再添加', 'err');
          return;
        }
        const langs = info && (info.langs || []).length ? info.langs.slice() : manualLangs;
        presets.push({
          name: displayName, refId: refId,
          desc: (info && info.description) || '',
          hidden: false, langs: langs
        });
        resetManual();
        renderPresets();
        markPresetDirty();
        toast(info && officialTitle
          ? '已自动同步官网名称、介绍和语言，记得保存配置'
          : '已加入预置音色，记得保存配置', 'ok');
      });
    }

    // 全部音色样本：管理员发布/取消发布公共音色、编辑语言标签
    const voiceAdminTable = $('#voiceAdminTable');
    if (voiceAdminTable) {
      voiceAdminTable.addEventListener('click', async function (e) {
        const langBtn = e.target.closest('[data-vlang]');
        if (langBtn) {
          const id = Number(langBtn.getAttribute('data-vlang'));
          const v = voiceRes.voices.find(function (x) { return x.id === id; });
          if (!v) return;
          const cur = (v.langs || []).join(',');
          const raw = prompt('设置语言标签（逗号分隔，留空清除）\n可选：zh, zh-TW, nan, yue, en, ja', cur);
          if (raw === null) return;
          const langs = raw.split(/[,，\s]+/).map(function (x) { return x.trim(); })
            .filter(function (x) { return x; });
          try {
            await api.patch('/api/admin/voices/' + id, { langs: langs });
            v.langs = langs;
            const cell = langBtn.parentElement;
            if (cell) {
              cell.innerHTML = '<button class="iconbtn" data-vlang="' + id + '" type="button" title="编辑语言标签">' + icon('globe', 11) + '</button> ' +
                (langs.length
                  ? langs.map(function (l) {
                      return '<span class="tag ' + (l === 'nan' ? 'tag-lang-nan' : '') + '" style="height:18px;font-size:10px">' + esc(l) + '</span>';
                    }).join(' ')
                  : '<span style="color:var(--text-3);font-size:11px">—</span>');
            }
            toast('语言标签已更新', 'ok');
          } catch (ex) {
            toast(ex.message, 'err');
          }
          return;
        }
        const btn = e.target.closest('[data-vpub]');
        if (!btn) return;
        const id = Number(btn.getAttribute('data-vpub'));
        const next = btn.getAttribute('data-on') !== '1';
        btn.disabled = true;
        try {
          const r = await api.patch('/api/admin/voices/' + id, { published: next });
          const v = voiceRes.voices.find(function (x) { return x.id === id; });
          if (v) v.published = next;
          btn.setAttribute('data-on', next ? '1' : '0');
          btn.className = 'tag ' + (next ? 'tag-accent' : 'tag-off');
          btn.textContent = next ? '取消发布' : '发布';
          btn.style.cursor = 'pointer';
          toast(next ? '已发布到全站音色目录' : '已取消发布', 'ok');
        } catch (ex) {
          toast(ex.message, 'err');
        }
        btn.disabled = false;
      });
    }

    // 从表单构建完整 tts 配置（预置音色来自结构化列表）
    function collectTTS() {
      collectEnhanceProviderFields();
      const v = collect($('#adminContent'));
      const fishRaw = v.fish || {};
      const enhRaw = v.enhance || {};
      const models = String(fishRaw.modelsRaw || '').split('\n')
        .map(function (x) { return x.trim(); })
        .filter(function (x, i, arr) { return x && arr.indexOf(x) === i; });
      return Object.assign({}, t, {
        enabled: !!v.enabled,
        provider: v.provider || 'mimo',
        mimoEnabled: !!v.mimoEnabled,
        guestAllowed: !!v.guestAllowed,
        maxUploadMb: v.maxUploadMb,
        maxVideoMb: v.maxVideoMb,
        maxChars: v.maxChars,
        keepRenderDays: v.keepRenderDays,
        baseUrl: v.baseUrl,
        apiKey: v.apiKey,
        model: v.model,
        presetModel: v.presetModel,
        designModel: v.designModel,
        defaultVoice: v.defaultVoice,
        timeoutSec: v.timeoutSec,
        fish: Object.assign({}, f, {
          enabled: !!fishRaw.enabled,
          baseUrl: fishRaw.baseUrl || '',
          apiKey: fishRaw.apiKey || '',
          models: models,
          defaultModel: fishRaw.defaultModel || '',
          taiwaneseLLM: !!fishRaw.taiwaneseLLM,
          presets: presets.map(function (p) {
            return {
              name: p.name, refId: p.refId, desc: p.desc || '',
              hidden: !!p.hidden, langs: (p.langs || []).slice()
            };
          })
        }),
        enhance: Object.assign({}, en, enhRaw, {
          providers: enhProviders.map(function (p) { return Object.assign({}, p); }),
          activeProvider: enhActiveId
        })
      });
    }

    async function saveTTS() {
      // 只提交 tts 段：其余设置由后端与当前配置合并。
      // 不再整对象回写，避免本页加载时的旧快照覆盖别的页面刚保存的设置。
      const r = await api.put('/api/admin/settings', { tts: collectTTS() });
      SETTINGS = r.settings;
      cfgRes.settings = r.settings;
      const ne = ((r.settings.tts || {}).enhance) || {};
      Object.assign(en, ne);
      enhProviders = (ne.providers || []).map(function (p) { return Object.assign({}, p); });
      enhActiveId = ne.activeProvider || (enhProviders[0] ? enhProviders[0].id : '');
      if (!enhProviders.some(function (p) { return p.id === enhActiveId; })) {
        enhActiveId = enhProviders[0] ? enhProviders[0].id : '';
      }
      if (!enhProviders.some(function (p) { return p.id === enhEditingId; })) {
        enhEditingId = enhActiveId;
      }
      enhModelCache = {};
      enhModelRenderKey = '';
      renderEnhanceProviderUI();
      presetDirty = false;
      const dirty = $('#fishPresetDirty');
      if (dirty) dirty.classList.add('hidden');
      syncEnhanceState();

      const nt = r.settings.tts || {};
      const nf = nt.fish || {};
      const mt = $('#mimoKeyTag');
      if (mt) {
        mt.className = 'tag ' + (nt.apiKey ? 'tag-free' : 'tag-off');
        mt.textContent = nt.apiKey ? '已配置 Key' : '未配置 Key';
      }
      const ft = $('#fishKeyTag');
      if (ft) {
        ft.className = 'tag ' + (nf.apiKey ? 'tag-free' : 'tag-off');
        ft.textContent = nf.apiKey ? '已配置 Key' : '未配置 Key';
      }
      return r.settings;
    }

    $('#ttsSave').addEventListener('click', async function () {
      const btn = $('#ttsSave');
      btn.disabled = true;
      btn.innerHTML = '<span class="spinner"></span> 保存中';
      try {
        await saveTTS();
        toast('音色工坊配置已保存', 'ok');
      } catch (e) { toast(e.message, 'err'); }
      btn.disabled = false;
      btn.textContent = '保存配置';
    });

    // 预生成参考音色试听：先保存配置，再逐个现场合成并入库
    const pregBtn = $('#btnPreGenDemo');
    if (pregBtn) {
      pregBtn.addEventListener('click', async function () {
        const out = $('#pregenOut');
        try { await saveTTS(); } catch (e) {
          out.innerHTML = '<span style="color:var(--red)">保存配置失败：' + esc(e.message) + '</span>';
          return;
        }
        let data;
        try { data = await api.get('/api/tts/ref-voices'); }
        catch (e) {
          out.innerHTML = '<span style="color:var(--red)">读取目录失败：' + esc(e.message) + '</span>';
          return;
        }
        const tasks = [];
        if (data.mimo && data.mimo.enabled) {
          (data.mimo.items || []).forEach(function (x) { tasks.push(x); });
        }
        if (data.fish && data.fish.enabled) {
          (data.fish.items || []).forEach(function (x) { tasks.push(x); });
        }
        pregBtn.disabled = true;
        const todo = tasks.filter(function (x) { return !x.demo; });
        const already = tasks.length - todo.length;
        const modelEl = $('#adminContent').querySelector('[data-k="fish.defaultModel"]');
        const fishModel = modelEl ? String(modelEl.value || '').trim() : '';
        let ok = 0, fail = 0;
        for (let i = 0; i < todo.length; i++) {
          out.innerHTML = '生成中 ' + (i + 1) + ' / ' + todo.length + '：' + esc(todo[i].name) +
            ' <span class="spinner"></span><br>已完成 ' + (already + ok) + ' · 失败 ' + fail + ' · 共 ' + tasks.length;
          try {
            const demoQuery = (todo[i].kind === 'fish' && fishModel)
              ? '?model=' + encodeURIComponent(fishModel) : '';
            const resp = await fetch('/api/tts/ref-voices/' + encodeURIComponent(todo[i].key) + '/demo' + demoQuery,
              { credentials: 'same-origin' });
            if (!resp.ok) throw new Error('HTTP ' + resp.status);
            ok++;
          } catch (e) { fail++; }
        }
        out.innerHTML = fail
          ? '<span style="color:var(--amber)">完成：新生成 ' + ok + ' 个，失败 ' + fail +
            ' 个（未生成的可能是 Key 未配置或上游限流，可稍后重试）</span>'
          : '<span style="color:var(--green)">全部就绪：' + tasks.length +
            ' 个试听音频已生成完毕，前台可直接播放。</span>';
        pregBtn.disabled = false;
      });
    }

    // 浏览 FishAudio 公共音色库：试听 + 已添加状态 + 一键加入预置
    const browseBtn = $('#btnFishBrowse');
    if (browseBtn) {
      browseBtn.addEventListener('click', async function () {
        const btn = browseBtn;
        btn.disabled = true;
        try { await saveTTS(); } catch (e) {
          toast(e.message, 'err');
          btn.disabled = false;
          return;
        }
        btn.disabled = false;
        openFishBrowser('');
      });
    }

    async function openFishBrowser(query) {
      const root = modal('FishAudio 公共音色库',
        '<div class="fish-browse-hint">点击 ▶ 试听；「加入」只改当前预置列表，关闭弹层后记得点「保存配置」。打开本窗口时会先保存一次当前配置。</div>' +
        '<div class="selbar" style="margin-bottom:12px">' +
        '<input class="input" id="fishQ" style="flex:1" placeholder="按名称搜索，留空看热门音色" value="' + esc(query || '') + '">' +
        '<button class="btn btn-ghost btn-sm" id="fishSearchBtn" type="button">搜索</button></div>' +
        '<div id="fishList" style="max-height:52vh;overflow:auto"><span class="spinner"></span></div>',
        '<button class="btn btn-ghost" onclick="__closeModal()">关闭</button>');

      let browseItems = [];

      async function load(q) {
        const list = root.querySelector('#fishList');
        list.innerHTML = '<span class="spinner"></span> 正在拉取公共音色…';
        let res;
        try {
          res = await api.get('/api/admin/tts/fish-voices?q=' + encodeURIComponent(q || ''));
        } catch (e) {
          list.innerHTML = '<div class="empty">' + esc(e.message) + '</div>';
          return;
        }
        browseItems = res.items || [];
        if (!browseItems.length) {
          list.innerHTML = '<div class="empty">没有找到音色，换个关键词试试</div>';
          return;
        }
        const addedCount = browseItems.filter(function (v) {
          return presets.some(function (p) { return p.refId && p.refId === v.id; });
        }).length;
        list.innerHTML = '<div class="field-hint" id="fishBrowseCount" style="margin-bottom:8px">共 ' + browseItems.length +
          ' 条 · 本页已添加 ' + addedCount + ' 条</div>' +
          browseItems.map(function (v, i) {
            const added = presets.some(function (p) { return p.refId && p.refId === v.id; });
            const langs = v.languages && v.languages.length ? v.languages.join('/') : '未标注';
            const desc = v.description || v.author || '';
            return '<div class="fish-voice-row' + (added ? ' added' : '') + '">' +
              '<button class="ref-play" data-browse-play="' + i + '" type="button" title="试听">▶</button>' +
              '<div class="fv-main"><div class="fv-title">' + esc(v.title) +
              ' <span class="tag" style="font-size:10px">' + esc(langs) + '</span></div>' +
              '<div class="fv-desc">' + esc(desc) + '</div></div>' +
              (added
                ? '<button class="btn btn-ghost btn-xs" type="button" disabled>已添加</button>'
                : '<button class="btn btn-ghost btn-xs" data-fish-add="' + i + '" type="button">加入</button>') +
              '</div>';
          }).join('');
      }

      root.querySelector('#fishSearchBtn').addEventListener('click', function () {
        load(root.querySelector('#fishQ').value.trim());
      });
      root.querySelector('#fishQ').addEventListener('keydown', function (e) {
        if (e.key === 'Enter') load(root.querySelector('#fishQ').value.trim());
      });
      root.querySelector('#fishList').addEventListener('click', function (e) {
        const play = e.target.closest('[data-browse-play]');
        if (play) {
          const item = browseItems[Number(play.getAttribute('data-browse-play'))];
          if (item) playFishPreview(play, item.id);
          return;
        }
        const add = e.target.closest('[data-fish-add]');
        if (!add) return;
        const item = browseItems[Number(add.getAttribute('data-fish-add'))];
        if (!item) return;
        if (presets.some(function (p) { return p.refId === item.id; })) {
          toast('这个音色已经在预置列表里了');
          return;
        }
        presets.push({
          name: item.title.replace(/\|/g, ' ').trim().slice(0, 40),
          refId: item.id,
          desc: (item.description || '').trim(),
          hidden: false,
          langs: (item.languages || []).filter(function (l) {
            return VOICE_LANGS.some(function (x) { return x[0] === l; });
          })
        });
        renderPresets();
        markPresetDirty();
        add.disabled = true;
        add.textContent = '已添加';
        const row = add.closest('.fish-voice-row');
        if (row) row.classList.add('added');
        const countEl = root.querySelector('#fishBrowseCount');
        if (countEl) {
          const n = browseItems.filter(function (v) {
            return presets.some(function (p) { return p.refId && p.refId === v.id; });
          }).length;
          countEl.textContent = '共 ' + browseItems.length + ' 条 · 本页已添加 ' + n + ' 条';
        }
        toast('已加入预置音色，关闭弹层后记得保存配置', 'ok');
      });
      load(query || '');
    }
  }

  // ============ 账号 ============
  async function viewUsers() {
    let res;
    try { res = await api.get('/api/admin/users'); }
    catch (e) { $('#adminContent').innerHTML = '<div class="empty">' + esc(e.message) + '</div>'; return; }

    $('#adminContent').innerHTML =
      '<div class="toolbar"><span style="font-size:13px;color:var(--text-2)">共 ' +
      (res.items || []).length + ' 个账号</span><span style="flex:1"></span>' +
      '<button class="btn btn-primary btn-sm" id="uAdd">' + icon('plus', 14) + ' 新增账号</button></div>' +
      '<div class="table-wrap"><table class="tbl"><thead><tr>' +
      '<th>用户名</th><th style="width:90px">角色</th><th style="width:90px">状态</th>' +
      '<th style="width:150px">最近登录</th><th style="width:140px">创建时间</th>' +
      '<th style="width:60px"></th></tr></thead><tbody>' +
      (res.items || []).map(function (u) {
        return '<tr data-uid="' + u.id + '"><td style="color:var(--text)">' + esc(u.username) +
          (u.note ? '<span style="color:var(--text-3);font-size:11.5px;margin-left:8px">' + esc(u.note) + '</span>' : '') +
          '</td><td><span class="tag ' + (u.role === 'admin' ? 'tag-accent' : '') + '">' +
          (u.role === 'admin' ? '管理员' : '普通用户') + '</span></td>' +
          '<td><span class="tag ' + (u.status === 'active' ? 'tag-free' : 'tag-off') + '">' +
          (u.status === 'active' ? '正常' : '停用') + '</span></td>' +
          '<td style="font-size:12px;color:var(--text-3)">' + (u.lastLogin ? timeAgo(u.lastLogin) : '从未') + '</td>' +
          '<td style="font-size:12px;color:var(--text-3)">' + new Date(u.createdAt).toLocaleDateString('zh-CN') + '</td>' +
          '<td><div class="tbl-actions">' +
          '<button class="iconbtn" data-uact="edit" data-id="' + u.id + '">' + icon('edit', 11) + '</button>' +
          '<button class="iconbtn danger" data-uact="del" data-id="' + u.id + '">' + icon('trash', 11) + '</button>' +
          '</div></td></tr>';
      }).join('') + '</tbody></table></div>';

    $('#uAdd').addEventListener('click', function () {
      modal('新增账号',
        field('用户名', '<input class="input" id="nuName" placeholder="至少 3 位">') +
        field('密码', '<input class="input" id="nuPass" type="password" placeholder="至少 8 位">') +
        field('角色', '<select class="select" id="nuRole"><option value="user">普通用户</option>' +
          '<option value="admin">管理员</option></select>') +
        field('备注', '<input class="input" id="nuNote" placeholder="可选">'),
        '<button class="btn btn-ghost" onclick="__closeModal()">取消</button>' +
        '<button class="btn btn-primary" id="nuSave">创建</button>');
      $('#nuSave').addEventListener('click', async function () {
        try {
          await api.post('/api/admin/users', {
            username: $('#nuName').value.trim(),
            password: $('#nuPass').value,
            role: $('#nuRole').value,
            note: $('#nuNote').value
          });
          closeModal();
          toast('账号已创建', 'ok');
          viewUsers();
        } catch (e) { toast(e.message, 'err'); }
      });
    });

    $('#adminContent').addEventListener('click', async function (e) {
      const b = e.target.closest('[data-uact]');
      if (!b) return;
      const id = Number(b.getAttribute('data-id'));
      const u = (res.items || []).find(function (x) { return x.id === id; });
      if (b.getAttribute('data-uact') === 'del') {
        if (!confirm('确定删除账号「' + u.username + '」？')) return;
        try {
          await api.del('/api/admin/users/' + id);
          toast('已删除', 'ok');
          viewUsers();
        } catch (ex) { toast(ex.message, 'err'); }
        return;
      }
      modal('编辑账号 · ' + u.username,
        field('新密码', '<input class="input" id="euPass" type="password" placeholder="留空则不修改">') +
        field('角色', '<select class="select" id="euRole">' +
          '<option value="user"' + (u.role === 'user' ? ' selected' : '') + '>普通用户</option>' +
          '<option value="admin"' + (u.role === 'admin' ? ' selected' : '') + '>管理员</option></select>') +
        field('状态', '<select class="select" id="euStatus">' +
          '<option value="active"' + (u.status === 'active' ? ' selected' : '') + '>正常</option>' +
          '<option value="disabled"' + (u.status !== 'active' ? ' selected' : '') + '>停用</option></select>') +
        field('备注', '<input class="input" id="euNote" value="' + esc(u.note || '') + '">'),
        '<button class="btn btn-ghost" onclick="__closeModal()">取消</button>' +
        '<button class="btn btn-primary" id="euSave">保存</button>');
      $('#euSave').addEventListener('click', async function () {
        try {
          await api.put('/api/admin/users/' + id, {
            password: $('#euPass').value,
            role: $('#euRole').value,
            status: $('#euStatus').value,
            note: $('#euNote').value
          });
          closeModal();
          toast('已保存', 'ok');
          viewUsers();
        } catch (ex) { toast(ex.message, 'err'); }
      });
    });
  }

  // ============ 日志 ============
  let LOG_OFFSET = 0;
  async function viewLogs() {
    let res;
    try { res = await api.get('/api/admin/logs?limit=100&offset=' + LOG_OFFSET); }
    catch (e) { $('#adminContent').innerHTML = '<div class="empty">' + esc(e.message) + '</div>'; return; }

    $('#adminContent').innerHTML =
      '<div class="toolbar"><span style="font-size:13px;color:var(--text-2)">共 ' + res.total + ' 条</span>' +
      '<span style="flex:1"></span>' +
      '<button class="btn btn-ghost btn-sm" id="lgPrev"' + (LOG_OFFSET <= 0 ? ' disabled' : '') + '>上一页</button>' +
      '<button class="btn btn-ghost btn-sm" id="lgNext"' +
      (LOG_OFFSET + 100 >= res.total ? ' disabled' : '') + '>下一页</button>' +
      '<button class="btn btn-quiet btn-sm" id="lgRefresh">刷新</button></div>' +
      '<div class="table-wrap"><table class="tbl"><thead><tr>' +
      '<th style="width:150px">时间</th><th style="width:110px">IP</th><th style="width:70px">方法</th>' +
      '<th>路径</th><th style="width:70px">状态</th><th style="width:80px">耗时</th>' +
      '<th style="width:80px">类型</th></tr></thead><tbody>' +
      (res.items.length ? res.items.map(function (l) {
        return '<tr><td class="mono" style="font-size:11px;color:var(--text-3)">' +
          new Date(l.ts).toLocaleString('zh-CN') + '</td>' +
          '<td class="mono" style="font-size:11.5px">' + esc(l.ip) + '</td>' +
          '<td class="mono" style="font-size:11px;color:var(--text-2)">' + esc(l.method) + '</td>' +
          '<td class="mono" style="font-size:11.5px;color:var(--text-2);word-break:break-all">' + esc(l.path) + '</td>' +
          '<td><span class="mono" style="font-size:11.5px;color:' +
          (l.status < 400 ? 'var(--green)' : 'var(--red)') + '">' + l.status + '</span></td>' +
          '<td class="mono" style="font-size:11px;color:var(--text-3)">' + l.ms + 'ms</td>' +
          '<td><span class="tag" style="font-size:10px">' + esc(l.kind || 'page') + '</span></td></tr>';
      }).join('') : '<tr><td colspan="7"><div class="empty" style="border:0">暂无日志</div></td></tr>') +
      '</tbody></table></div>';

    $('#lgPrev').addEventListener('click', function () { LOG_OFFSET = Math.max(0, LOG_OFFSET - 100); viewLogs(); });
    $('#lgNext').addEventListener('click', function () { LOG_OFFSET += 100; viewLogs(); });
    $('#lgRefresh').addEventListener('click', viewLogs);
  }

  // ============ 行为监控 ============
  // 监控台不是通用报表：顶部用一条请求信号轨表示节奏，下面按「行为流 / 本地文件 /
  // 黑名单」三件事工作。筛选状态保留在本页，切换页签不会丢。
  const ACT = {
    tab: 'stream',
    days: 1,
    action: '',
    slug: '',
    user: '',
    ip: '',
    q: '',
    limit: 30,
    offset: 0,
    total: 0,
    lastItems: [],
    summary: null,
    assets: { type: 'all', q: '', limit: 30, offset: 0, total: 0, lastItems: [] },
    blockKind: 'ip',
    blockList: null
  };

  function actRangeText(days) {
    return days === 1 ? '最近 24 小时' : days === 7 ? '最近 7 天' : '最近 30 天';
  }
  function actTime(v) {
    if (!v) return '—';
    const d = new Date(v);
    if (isNaN(d.getTime())) return '—';
    const now = new Date();
    const sameDay = d.toDateString() === now.toDateString();
    return sameDay
      ? d.toLocaleTimeString('zh-CN', { hour12: false })
      : d.toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' });
  }
  function actFullTime(v) {
    if (!v) return '—';
    const d = new Date(v);
    return isNaN(d.getTime()) ? '—' : d.toLocaleString('zh-CN', { hour12: false });
  }
  function actNum(n) { return (n || 0).toLocaleString('en-US'); }
  function actPct(n, total) {
    if (!total) return '0';
    return ((n || 0) / total * 100).toFixed((n / total) < 0.01 ? 1 : 0).replace(/\.0$/, '');
  }
  function actInitial(name) {
    const s = String(name || '游').trim();
    return s ? s.slice(0, 1).toUpperCase() : '游';
  }
  function actActionClass(action) {
    const a = String(action || '');
    if (a === 'parse' || a === 'gateway_call') return 'parse';
    if (a.indexOf('tts') === 0) return 'tts';
    if (a.indexOf('music') === 0) return 'music';
    if (a.indexOf('blocked') === 0 || a === 'login' || a === 'register' || a === 'password_change' ||
      a === 'password_reset' || a === 'password_reset_request' || a === 'logout') return 'secure';
    if (a.indexOf('block_') === 0 || a.indexOf('asset') === 0 || a === 'monitor_view' || a === 'admin') return 'admin';
    return 'access';
  }
  function actActor(e) {
    if (e.username) return e.username;
    if (e.userId > 0) return '用户 #' + e.userId;
    return '游客';
  }
  function actActorKind(e) {
    if (e.userId > 0) return '用户';
    if (e.username) return '尝试账号';
    return '未登录';
  }
  function actCap(e) {
    if (e.capability || e.slug) return e.capability || e.slug;
    if (/^tts_/.test(e.action)) return '音色工坊';
    if (e.action === 'music_play' || e.action === 'music_download') return '音乐工作台';
    return '—';
  }
  function actTargetText(e) {
    return e.target || e.path || '—';
  }
  function actStatusClass(status) {
    return status >= 400 ? 'bad' : status >= 300 ? 'warn' : 'ok';
  }
  function actDuration(ms) {
    if (!ms) return '0ms';
    return ms >= 1000 ? (ms / 1000).toFixed(1) + 's' : ms + 'ms';
  }
  function actNowText() {
    return new Date().toLocaleTimeString('zh-CN', { hour12: false });
  }
  function actEmpty(title, sub, actionHTML) {
    return '<div class="act-empty"><span class="act-empty-mark">' + icon('gauge', 24) + '</span>' +
      '<b>' + esc(title) + '</b><p>' + esc(sub || '') + '</p>' +
      (actionHTML || '') + '</div>';
  }
  function actError(msg) {
    return '<div class="act-empty act-empty-error"><span class="act-empty-mark">' + icon('alert', 24) + '</span>' +
      '<b>读取失败</b><p>' + esc(msg || '请稍后刷新') + '</p>' +
      '<button class="btn btn-ghost btn-sm" id="actRetry">重新加载</button></div>';
  }

  function actShell() {
    const tab = function (k, ico, label) {
      return '<button type="button" class="act-tab' + (ACT.tab === k ? ' on' : '') +
        '" data-atab="' + k + '" role="tab" aria-selected="' + (ACT.tab === k) + '">' +
        icon(ico, 15) + '<span>' + label + '</span></button>';
    };
    return '<div class="act-shell">' +
      '<div class="act-tabbar" role="tablist" aria-label="行为监控分类">' +
      tab('stream', 'gauge', '行为流') +
      tab('files', 'folder', '本地文件') +
      tab('block', 'shield', '黑名单') +
      '<span class="act-tabbar-note" id="actLastRefresh">就绪</span>' +
      '</div><div id="actBody" class="act-body"></div></div>';
  }

  async function viewActivity() {
    $('#adminContent').innerHTML = actShell();
    $$('#adminContent [data-atab]').forEach(function (b) {
      b.addEventListener('click', function () {
        const next = b.getAttribute('data-atab');
        if (next === ACT.tab) return;
        ACT.tab = next;
        viewActivity();
      });
    });
    checkActHealth();
    await loadActTab();
  }

  // 心跳不再写进行为流；这里单独探测一次，用状态灯表示服务是否正常。
  async function checkActHealth() {
    const el = $('#actHealth');
    if (!el) return;
    let ok = false;
    try {
      const res = await fetch('/api/public/health', { credentials: 'same-origin', cache: 'no-store' });
      ok = res.ok;
    } catch (_) {
      ok = false;
    }
    el.classList.toggle('is-bad', !ok);
    el.innerHTML = '<i></i>' + (ok ? '服务正常' : '服务异常');
  }

  async function loadActTab() {
    const body = $('#actBody');
    body.innerHTML = '<div class="skeleton" style="height:160px"></div>';
    try {
      if (ACT.tab === 'files') await loadActFiles();
      else if (ACT.tab === 'block') await loadActBlocklist();
      else await loadActStream();
      const stamp = $('#actLastRefresh');
      if (stamp) stamp.textContent = '更新于 ' + actNowText();
    } catch (e) {
      body.innerHTML = actError(e.message);
      const retry = $('#actRetry');
      if (retry) retry.addEventListener('click', loadActTab);
    }
  }

  function actQuery() {
    const p = new URLSearchParams();
    p.set('days', String(ACT.days));
    p.set('limit', String(ACT.limit));
    p.set('offset', String(ACT.offset));
    if (ACT.action) p.set('action', ACT.action);
    if (ACT.slug) p.set('slug', ACT.slug);
    if (ACT.user) p.set('user', ACT.user);
    if (ACT.ip) p.set('ip', ACT.ip);
    if (ACT.q) p.set('q', ACT.q);
    return p.toString();
  }

  async function loadActStream() {
    const d = await api.get('/api/admin/activity?' + actQuery());
    ACT.total = d.total || 0;
    ACT.summary = d.summary || {};
    ACT.lastItems = d.items || [];
    $('#actBody').innerHTML = actStreamHTML(d);
    bindActStream();
  }

  function actSignalHTML(summary) {
    const buckets = summary.buckets || [];
    const max = Math.max(1, buckets.reduce(function (m, b) { return Math.max(m, b.total || 0); }, 0));
    const bars = buckets.map(function (b) {
      const h = Math.max(2, Math.round((b.total || 0) / max * 100));
      return '<span class="act-bar' + (b.failed ? ' has-fail' : '') + '" style="height:' + h + '%" ' +
        'title="' + esc(b.label + ' · ' + actNum(b.total) + ' 次' + (b.failed ? '，失败 ' + b.failed : '')) + '"></span>';
    }).join('');
    const first = buckets.length ? buckets[0].label : '—';
    const last = buckets.length ? buckets[buckets.length - 1].label : '—';
    return '<div class="act-signal-wrap">' +
      '<div class="act-signal-head"><span>请求信号</span><span>' + esc(first) + ' → ' + esc(last) + '</span></div>' +
      '<div class="act-signal">' + bars + '</div>' +
      '<div class="act-signal-foot"><span>红色标记为失败请求</span><span>平均 ' + actDuration(summary.avgMs) + '</span></div>' +
      '</div>';
  }

  function actReadout(label, value, sub) {
    return '<div class="act-readout"><span>' + esc(label) + '</span><b>' + esc(value) + '</b>' +
      '<small>' + esc(sub || '') + '</small></div>';
  }

  function actActionText(code) {
    const opts = (ACT.summary && ACT.summary.actionOptions) || [];
    const hit = opts.find(function (x) { return x.key === code; });
    return hit ? hit.label : code;
  }
  function actCapText(slug) {
    const opts = (ACT.summary && ACT.summary.capabilityOptions) || [];
    const hit = opts.find(function (x) { return x.slug === slug; });
    return hit ? (hit.name || slug) : slug;
  }
  function actFilterChips() {
    const chips = [];
    const add = function (k, label) {
      chips.push('<button type="button" class="act-chip" data-clearf="' + k + '">' +
        esc(label) + ' <span>×</span></button>');
    };
    if (ACT.action) add('action', '行为：' + actActionText(ACT.action));
    if (ACT.slug) add('slug', '能力：' + actCapText(ACT.slug));
    if (ACT.user) add('user', '账号：' + ACT.user);
    if (ACT.ip) add('ip', 'IP：' + ACT.ip);
    if (ACT.q) add('q', '搜索：' + ACT.q);
    return chips.length ? '<div class="act-chips">' + chips.join('') + '</div>' : '';
  }

  function actStreamHTML(d) {
    const s = d.summary || {};
    const failureRate = actPct(s.failed, s.total);
    const actionOpts = (s.actionOptions || []).map(function (o) {
      return '<option value="' + esc(o.key) + '"' + (ACT.action === o.key ? ' selected' : '') + '>' +
        esc(o.label) + ' · ' + actNum(o.count) + '</option>';
    }).join('');
    const capOpts = (s.capabilityOptions || []).map(function (o) {
      return '<option value="' + esc(o.slug) + '"' + (ACT.slug === o.slug ? ' selected' : '') + '>' +
        esc(o.name || o.slug) + '</option>';
    }).join('');
    const items = d.items || [];
    const total = d.total || 0;
    const page = Math.floor(ACT.offset / ACT.limit) + 1;
    const pages = Math.max(1, Math.ceil(total / ACT.limit));

    const rows = items.length ? items.map(function (e) {
      const cls = actActionClass(e.action);
      return '<button type="button" class="act-event" data-aid="' + e.id + '">' +
        '<span class="act-when mono">' + esc(actTime(e.ts)) + '</span>' +
        '<span class="act-actor"><i class="act-avatar ' + (e.userId > 0 ? 'is-user' : '') + '">' +
        esc(actInitial(actActor(e))) + '</i><span><b>' + esc(actActor(e)) + '</b><small>' +
        esc(actActorKind(e)) + '</small></span></span>' +
        '<span class="act-what"><span class="act-action ' + cls + '">' + esc(e.actionLabel || e.action || '请求') +
        '</span><b>' + esc(actCap(e)) + '</b><small class="mono">' + esc(actTargetText(e)) + '</small></span>' +
        '<span class="act-ip mono">' + esc(e.ip || '—') + '</span>' +
        '<span class="act-result"><em class="' + actStatusClass(e.status) + '">' + (e.status || '—') +
        '</em><small>' + actDuration(e.ms) + '</small></span></button>';
    }).join('') : '<div class="act-empty">' + icon('gauge', 22) +
      '<b>还没有行为记录</b><p>用户登录、解析、调用能力或使用音色工坊后，会出现在这里。</p></div>';

    return '<section class="act-hero">' +
      '<div class="act-hero-copy">' +
      '<div class="act-kicker"><span class="act-live"></span>行为信号 · ' + actRangeText(ACT.days) +
      '<span class="act-health" id="actHealth"><i></i>服务正常</span></div>' +
      '<div class="act-total"><b>' + actNum(s.total) + '</b><span>次行为</span></div>' +
      '<div class="act-readouts">' +
      actReadout('独立账号', actNum(s.users), '含登录名') +
      actReadout('活跃 IP', actNum(s.ips), '按来源去重') +
      actReadout('能力调用', actNum(s.capabilityCalls), '经过网关') +
      actReadout('失败率', failureRate + '%', actNum(s.failed) + ' 次失败') +
      '</div></div>' + actSignalHTML(s) + '</section>' +
      '<div class="act-toolbar">' +
      '<div class="act-range" role="group" aria-label="时间范围">' +
      [1, 7, 30].map(function (n) {
        return '<button type="button" data-days="' + n + '" class="' + (ACT.days === n ? 'on' : '') + '">' +
          (n === 1 ? '24 小时' : n + ' 天') + '</button>';
      }).join('') + '</div>' +
      '<select class="select act-select" id="actAction" aria-label="行为类型"><option value="">全部行为</option>' +
      actionOpts + '</select>' +
      '<select class="select act-select" id="actSlug" aria-label="能力"><option value="">全部能力</option>' +
      capOpts + '</select>' +
      '<div class="act-search"><input class="input" id="actQ" value="' + esc(ACT.q) +
      '" placeholder="搜索用户 / IP / 能力 / 解析链接" aria-label="搜索行为">' +
      '<button type="button" class="btn btn-ghost btn-sm" id="actGo">' + icon('search', 14) + '</button></div>' +
      '<button type="button" class="btn btn-quiet btn-sm" id="actRefresh">' + icon('gauge', 14) + ' 刷新</button>' +
      '</div>' + actFilterChips() +
      '<div class="act-workbench">' +
      '<section class="act-stream-panel"><div class="act-panel-head"><div><h3>行为流</h3>' +
      '<p>按时间倒序，点击一条查看完整上下文</p></div><span class="sp"></span>' +
      '<span class="act-count">' + actNum(total) + ' 条</span></div>' +
      '<div class="act-event-list">' + rows + '</div>' +
      '<div class="act-pager"><span>第 ' + page + ' / ' + pages + ' 页</span><span class="sp"></span>' +
      '<button type="button" class="btn btn-ghost btn-sm" id="actPrev"' + (ACT.offset <= 0 ? ' disabled' : '') + '>上一页</button>' +
      '<button type="button" class="btn btn-ghost btn-sm" id="actNext"' +
      (ACT.offset + ACT.limit >= total ? ' disabled' : '') + '>下一页</button></div></section>' +
      actRailHTML(s) + '</div>';
  }

  function actRailHTML(s) {
    const rank = function (list, render, empty) {
      if (!list || !list.length) return '<p class="act-quiet">' + esc(empty) + '</p>';
      const max = Math.max.apply(null, list.map(function (x) { return x.count || 0; })) || 1;
      return '<div class="act-rank-list">' + list.map(function (x) {
        const w = Math.max(4, Math.round((x.count || 0) / max * 100));
        return render(x, w);
      }).join('') + '</div>';
    };
    return '<aside class="act-rail">' +
      '<section><div class="act-rail-head"><h3>高频行为</h3><span>' + actRangeText(ACT.days) + '</span></div>' +
      rank(s.actions, function (x, w) {
        return '<div class="act-rank"><div class="act-rank-top"><span>' + esc(x.label) + '</span><b>' +
          actNum(x.count) + '</b></div><i><em style="width:' + w + '%"></em></i></div>';
      }, '这个时间段还没有行为') + '</section>' +
      '<section><div class="act-rail-head"><h3>热门能力</h3><span>按调用次数</span></div>' +
      rank(s.capabilities, function (x, w) {
        return '<div class="act-rank"><div class="act-rank-top"><span>' + esc(x.name || x.slug) + '</span><b>' +
          actNum(x.count) + '</b></div><i><em style="width:' + w + '%"></em></i><small class="mono">' +
          esc(x.slug) + '</small></div>';
      }, '还没有能力调用') + '</section>' +
      '<section><div class="act-rail-head"><h3>活跃账号</h3><span>点击筛选</span></div>' +
      rank(s.topUsers, function (x, w) {
        return '<button type="button" class="act-rank act-rank-btn" data-rank-user="' + esc(x.username || '') +
          '"><div class="act-rank-top"><span>' + esc(x.username || ('用户 #' + x.userId)) + '</span><b>' +
          actNum(x.count) + '</b></div><i><em style="width:' + w + '%"></em></i></button>';
      }, '还没有登录用户行为') + '</section>' +
      '<section><div class="act-rail-head"><h3>活跃 IP</h3><span>点击筛选</span></div>' +
      rank(s.topIps, function (x, w) {
        return '<button type="button" class="act-rank act-rank-btn mono" data-rank-ip="' + esc(x.ip) +
          '"><div class="act-rank-top"><span>' + esc(x.ip) + '</span><b>' + actNum(x.count) +
          '</b></div><i><em style="width:' + w + '%"></em></i></button>';
      }, '还没有 IP 数据') + '</section></aside>';
  }

  function bindActStream() {
    $$('#adminContent [data-days]').forEach(function (b) {
      b.addEventListener('click', function () {
        ACT.days = Number(b.getAttribute('data-days'));
        ACT.offset = 0;
        loadActStream().catch(function () {});
      });
    });
    const action = $('#actAction');
    if (action) action.addEventListener('change', function () {
      ACT.action = action.value; ACT.offset = 0; loadActStream().catch(function () {});
    });
    const slug = $('#actSlug');
    if (slug) slug.addEventListener('change', function () {
      ACT.slug = slug.value; ACT.offset = 0; loadActStream().catch(function () {});
    });
    const q = $('#actQ');
    const runSearch = function () {
      ACT.q = q.value.trim(); ACT.offset = 0; loadActStream().catch(function () {});
    };
    if (q) q.addEventListener('keydown', function (e) { if (e.key === 'Enter') runSearch(); });
    if ($('#actGo')) $('#actGo').addEventListener('click', runSearch);
    if ($('#actRefresh')) $('#actRefresh').addEventListener('click', function () { loadActTab(); });
    if ($('#actPrev')) $('#actPrev').addEventListener('click', function () {
      ACT.offset = Math.max(0, ACT.offset - ACT.limit); loadActStream().catch(function () {});
    });
    if ($('#actNext')) $('#actNext').addEventListener('click', function () {
      ACT.offset += ACT.limit; loadActStream().catch(function () {});
    });
    $$('#adminContent [data-clearf]').forEach(function (b) {
      b.addEventListener('click', function () {
        const k = b.getAttribute('data-clearf');
        ACT[k] = '';
        ACT.offset = 0;
        loadActStream().catch(function () {});
      });
    });
    $$('#adminContent [data-rank-user]').forEach(function (b) {
      b.addEventListener('click', function () {
        ACT.user = b.getAttribute('data-rank-user'); ACT.offset = 0;
        loadActStream().catch(function () {});
      });
    });
    $$('#adminContent [data-rank-ip]').forEach(function (b) {
      b.addEventListener('click', function () {
        ACT.ip = b.getAttribute('data-rank-ip'); ACT.offset = 0;
        loadActStream().catch(function () {});
      });
    });
    $$('#adminContent [data-aid]').forEach(function (b) {
      b.addEventListener('click', function () {
        const id = Number(b.getAttribute('data-aid'));
        const item = ACT.lastItems.find(function (x) { return x.id === id; });
        if (item) openActDetail(item);
      });
    });
  }

  // prettyPayload 把行为日志里的单行 JSON 摘要转成缩进文本。
  // 摘要可能带截断省略号（…）或请求尾部追加的 " ?query"，解析失败时原样返回。
  function prettyPayload(raw) {
    const s = String(raw == null ? '' : raw).trim();
    if (!s) return '';
    const pretty = function (text) {
      try {
        return JSON.stringify(JSON.parse(text), null, 2);
      } catch (err) {
        return null;
      }
    };
    const whole = pretty(s);
    if (whole !== null) return whole;
    const q = s.indexOf(' ?');
    if (q > 0) {
      const head = pretty(s.slice(0, q));
      if (head !== null) return head + '\n\n?' + s.slice(q + 2);
    }
    return s;
  }

  function openActDetail(e) {
    const row = function (k, v) {
      return '<div class="act-detail-row"><span>' + esc(k) + '</span><b>' + v + '</b></div>';
    };
    const targetLabel = e.action === 'parse' ? '解析链接'
      : (e.action === 'block_add' || e.action === 'blocked_ip' ? '拦截对象' : '目标');
    const target = e.target
      ? '<div class="act-detail-target"><span>' + targetLabel + '</span><div class="mono">' +
        esc(e.target) + '</div><button type="button" class="btn btn-quiet btn-sm" id="actCopyTarget">复制</button></div>'
      : '';
    const reqText = prettyPayload(e.req);
    const respText = prettyPayload(e.resp);
    const body = '<div class="act-detail">' +
      row('时间', esc(actFullTime(e.ts))) +
      row('账号', esc(actActor(e)) + ' <span class="act-who-kind">' + esc(actActorKind(e)) + '</span>') +
      row('来源 IP', '<span class="mono">' + esc(e.ip || '—') + '</span>') +
      row('行为', '<span class="act-action ' + actActionClass(e.action) + '">' + esc(e.actionLabel || e.action) + '</span>') +
      row('能力', esc(actCap(e)) + (e.slug ? ' <span class="mono act-slug">' + esc(e.slug) + '</span>' : '')) +
      row('请求', '<span class="mono">' + esc(e.method || '—') + ' ' + esc(e.path || '—') + '</span>') +
      row('结果', '<span class="mono ' + (e.status >= 400 ? 'act-red' : 'act-green') + '">' +
        esc(String(e.status || '—')) + '</span> · ' + actDuration(e.ms)) +
      target +
      (reqText ? '<div class="act-detail-payload"><span>请求内容</span><pre class="mono">' +
        esc(reqText) + '</pre></div>' : '') +
      (respText ? '<div class="act-detail-payload"><span>返回内容</span><pre class="mono">' +
        esc(respText) + '</pre></div>' : '') +
      (e.ua ? '<div class="act-detail-ua"><span>User-Agent</span><div class="mono">' + esc(e.ua) + '</div></div>' : '') +
      '</div>';
    const foot = '<button type="button" class="btn btn-ghost" data-act-close>关闭</button>' +
      (e.username ? '<button type="button" class="btn btn-ghost" data-act-filter-user>只看此账号</button>' : '') +
      (e.ip ? '<button type="button" class="btn btn-ghost" data-act-filter-ip>只看此 IP</button>' : '') +
      (e.ip ? '<button type="button" class="btn btn-danger" data-act-block-ip>拉黑此 IP</button>' : '') +
      (e.username && e.userId > 0 ? '<button type="button" class="btn btn-danger" data-act-block-user>拉黑此账号</button>' : '');
    modal('行为详情 #' + e.id, body, foot);
    const close = function () { closeModal(); };
    $$('#modalRoot [data-act-close]').forEach(function (b) { b.addEventListener('click', close); });
    if ($('#actCopyTarget')) $('#actCopyTarget').addEventListener('click', function () { copy(e.target); });
    const filter = function (k, v) {
      ACT[k] = v; ACT.offset = 0; close(); loadActStream().catch(function () {});
    };
    if ($('#modalRoot [data-act-filter-user]')) {
      $('#modalRoot [data-act-filter-user]').addEventListener('click', function () { filter('user', e.username); });
    }
    if ($('#modalRoot [data-act-filter-ip]')) {
      $('#modalRoot [data-act-filter-ip]').addEventListener('click', function () { filter('ip', e.ip); });
    }
    if ($('#modalRoot [data-act-block-ip]')) {
      $('#modalRoot [data-act-block-ip]').addEventListener('click', function () {
        close(); openActBlock('ip', e.ip);
      });
    }
    if ($('#modalRoot [data-act-block-user]')) {
      $('#modalRoot [data-act-block-user]').addEventListener('click', function () {
        close(); openActBlock('user', e.username);
      });
    }
  }

  function actBlockDurationOptions() {
    return '<option value="1">1 小时</option><option value="24" selected>24 小时</option>' +
      '<option value="168">7 天</option><option value="720">30 天</option><option value="0">永久</option>';
  }

  function openActBlock(kind, value) {
    const body = '<div class="act-block-dialog">' +
      '<div class="act-block-target"><span>' + (kind === 'ip' ? 'IP / CIDR' : '用户名') + '</span><b class="mono">' +
      esc(value || '') + '</b></div>' +
      '<div class="field"><label>原因</label><input class="input" id="actBlockReason" maxlength="200" ' +
      'placeholder="例如：高频刷接口 / 异常下载"></div>' +
      '<div class="field"><label>有效期</label><select class="select" id="actBlockDuration">' +
      actBlockDurationOptions() + '</select></div>' +
      '<p class="act-form-hint">加入后立即生效。用户会无法登录；IP 会无法访问前台与公开接口，后台入口保留以便解除误封。</p></div>';
    modal('加入黑名单', body,
      '<button type="button" class="btn btn-ghost" id="actBlockCancel">取消</button>' +
      '<button type="button" class="btn btn-danger" id="actBlockSave">确认加入</button>');
    $('#actBlockCancel').addEventListener('click', closeModal);
    $('#actBlockSave').addEventListener('click', async function () {
      const btn = $('#actBlockSave');
      const hours = Number($('#actBlockDuration').value || 0);
      btn.disabled = true; btn.innerHTML = '<span class="spinner"></span> 提交中';
      try {
        await api.post('/api/admin/blocklist', {
          kind: kind,
          value: value,
          reason: $('#actBlockReason').value.trim(),
          expiresAt: hours > 0 ? Math.floor(Date.now() / 1000) + hours * 3600 : 0
        });
        closeModal();
        toast('已加入黑名单', 'ok');
        if (ACT.tab === 'block') loadActBlocklist().catch(function () {});
        else loadActStream().catch(function () {});
      } catch (e) {
        toast(e.message, 'err');
        btn.disabled = false; btn.textContent = '确认加入';
      }
    });
  }

  // ---------- 本地文件 ----------
  async function loadActFiles() {
    const p = new URLSearchParams({
      type: ACT.assets.type, limit: String(ACT.assets.limit), offset: String(ACT.assets.offset)
    });
    if (ACT.assets.q) p.set('q', ACT.assets.q);
    const [d, parseD] = await Promise.all([
      api.get('/api/admin/assets?' + p.toString()),
      api.get('/api/admin/activity?days=30&action=parse&limit=8').catch(function () { return { items: [], total: 0 }; })
    ]);
    ACT.assets.total = d.total || 0;
    ACT.assets.lastItems = d.items || [];
    $('#actBody').innerHTML = actFilesHTML(d, parseD);
    bindActFiles();
  }

  function actRetentionText() {
    const t = (SETTINGS && SETTINGS.tts) || {};
    const renderDays = Number(t.keepRenderDays) || 0;
    const voiceDays = Number(t.voiceKeepDays) || 0;
    return (renderDays ? '合成记录保留 ' + renderDays + ' 天' : '合成记录不按时间清理') +
      '；' + (voiceDays ? '音色样本保留 ' + voiceDays + ' 天（仅未发布且无引用）' : '音色样本不自动删除') +
      '；试听缓存保留 30 天。';
  }

  function actFilesHTML(d, parseD) {
    const s = d.summary || {};
    const items = d.items || [];
    const total = d.total || 0;
    const page = Math.floor(ACT.assets.offset / ACT.assets.limit) + 1;
    const pages = Math.max(1, Math.ceil(total / ACT.assets.limit));
    const voicePct = s.totalBytes ? Math.round(s.voiceBytes / s.totalBytes * 100) : 0;
    const rows = items.length ? items.map(function (a) {
      const audio = '/api/admin/assets/audio?type=' + a.type + '&id=' + a.id;
      return '<div class="asset-row" data-asset-type="' + a.type + '" data-asset-id="' + a.id + '">' +
        '<span class="asset-kind ' + a.type + '">' + (a.type === 'voice' ? '音色' : '合成') + '</span>' +
        '<div class="asset-main"><b>' + esc(a.name) + '</b><small>' + esc(a.ownerLabel) + ' · ' +
        esc(actFullTime(a.createdAt)) + ' · ' + bytes(a.size) +
        (a.durationMs ? ' · ' + (a.durationMs / 1000).toFixed(1) + 's' : '') +
        (a.published ? ' · <span class="tag tag-free">已发布</span>' : '') + '</small>' +
        (a.text ? '<p>' + esc(a.text.length > 90 ? a.text.slice(0, 90) + '…' : a.text) + '</p>' : '') +
        '</div>' +
        '<audio controls preload="none" src="' + audio + '"></audio>' +
        '<div class="asset-actions">' +
        '<a class="iconbtn" href="' + audio + '&download=1" title="下载">' + icon('download', 13) + '</a>' +
        '<button type="button" class="iconbtn danger" data-asset-del title="删除">' + icon('trash', 13) + '</button>' +
        '</div></div>';
    }).join('') : '<div class="act-empty">' + icon('folder', 22) + '<b>没有匹配的音频文件</b>' +
      '<p>音色样本和合成音频都保存在本地数据库中，删除后会立即从列表消失。</p></div>';

    const parseRows = (parseD.items || []).length ? parseD.items.map(function (e) {
      return '<div class="parse-row"><span class="mono act-when">' + esc(actTime(e.ts)) + '</span>' +
        '<span class="parse-who">' + esc(actActor(e)) + ' <small class="mono">' + esc(e.ip || '—') + '</small></span>' +
        '<span class="parse-target mono">' + esc(e.target || '—') + '</span>' +
        '<span class="parse-actions"><button type="button" class="iconbtn" data-copy-target="' +
        esc(e.target || '') + '" title="复制链接">' + icon('copy', 12) + '</button></span></div>';
    }).join('') : '<div class="act-empty act-empty-small">' + icon('link', 20) +
      '<b>还没有解析链接</b><p>用户通过解析能力提交分享链接后，这里会保留最近记录。</p></div>';

    return '<section class="act-hero act-hero-files">' +
      '<div class="act-hero-copy"><div class="act-kicker"><span class="act-live"></span>本地存储 · 未删除</div>' +
      '<div class="act-total"><b>' + actNum(s.totalRecords) + '</b><span>个音频文件</span></div>' +
      '<div class="act-readouts">' + actReadout('音色样本', actNum(s.voices), bytes(s.voiceBytes)) +
      actReadout('合成音频', actNum(s.renders), bytes(s.renderBytes)) +
      actReadout('合计占用', bytes(s.totalBytes), '数据库内的音频 BLOB') + '</div></div>' +
      '<div class="act-storage"><div class="act-signal-head"><span>存储构成</span><span>' +
      voicePct + '% 为音色样本</span></div><div class="act-storage-bar"><i style="width:' + voicePct +
      '%"></i><b style="width:' + (100 - voicePct) + '%"></b></div>' +
      '<div class="act-storage-legend"><span><i class="voice"></i>音色样本</span><span><i class="render"></i>合成音频</span></div>' +
      '<p>这里的文件仍保存在本地数据库中。删除是不可撤销的，请确认用户已不再需要。</p>' +
      '<p>自动清理：' + actRetentionText() + '</p></div></section>' +
      '<div class="act-toolbar"><div class="act-range" role="group" aria-label="文件类型">' +
      [['all', '全部'], ['voice', '音色样本'], ['render', '合成音频']].map(function (x) {
        return '<button type="button" data-atype="' + x[0] + '" class="' +
          (ACT.assets.type === x[0] ? 'on' : '') + '">' + x[1] + '</button>';
      }).join('') + '</div>' +
      '<div class="act-search"><input class="input" id="assetQ" value="' + esc(ACT.assets.q) +
      '" placeholder="搜索音色 / 所有者 / 文本" aria-label="搜索本地文件"><button type="button" class="btn btn-ghost btn-sm" id="assetGo">' +
      icon('search', 14) + '</button></div><span class="sp"></span>' +
      '<button type="button" class="btn btn-quiet btn-sm" id="assetRefresh">' + icon('gauge', 14) + ' 刷新</button></div>' +
      '<section class="act-stream-panel asset-panel"><div class="act-panel-head"><div><h3>音频文件</h3>' +
      '<p>可试听、下载或删除；分页显示 ' + actNum(total) + ' 条</p></div><span class="sp"></span>' +
      '<span class="act-count">' + actNum(total) + ' 条</span></div>' + rows +
      '<div class="act-pager"><span>第 ' + page + ' / ' + pages + ' 页</span><span class="sp"></span>' +
      '<button type="button" class="btn btn-ghost btn-sm" id="assetPrev"' +
      (ACT.assets.offset <= 0 ? ' disabled' : '') + '>上一页</button>' +
      '<button type="button" class="btn btn-ghost btn-sm" id="assetNext"' +
      (ACT.assets.offset + ACT.assets.limit >= total ? ' disabled' : '') + '>下一页</button></div></section>' +
      '<section class="act-parse-panel"><div class="act-panel-head"><div><h3>解析链接</h3>' +
      '<p>最近 30 天，用户提交给解析能力的分享链接</p></div><span class="sp"></span>' +
      '<button type="button" class="btn btn-quiet btn-sm" id="actParseAll">查看全部</button></div>' +
      parseRows + '</section>';
  }

  function bindActFiles() {
    $$('#adminContent [data-atype]').forEach(function (b) {
      b.addEventListener('click', function () {
        ACT.assets.type = b.getAttribute('data-atype');
        ACT.assets.offset = 0;
        loadActFiles().catch(function () {});
      });
    });
    const q = $('#assetQ');
    const search = function () {
      ACT.assets.q = q.value.trim(); ACT.assets.offset = 0; loadActFiles().catch(function () {});
    };
    if (q) q.addEventListener('keydown', function (e) { if (e.key === 'Enter') search(); });
    if ($('#assetGo')) $('#assetGo').addEventListener('click', search);
    if ($('#assetRefresh')) $('#assetRefresh').addEventListener('click', function () { loadActFiles(); });
    if ($('#assetPrev')) $('#assetPrev').addEventListener('click', function () {
      ACT.assets.offset = Math.max(0, ACT.assets.offset - ACT.assets.limit); loadActFiles().catch(function () {});
    });
    if ($('#assetNext')) $('#assetNext').addEventListener('click', function () {
      ACT.assets.offset += ACT.assets.limit; loadActFiles().catch(function () {});
    });
    if ($('#actParseAll')) $('#actParseAll').addEventListener('click', function () {
      ACT.tab = 'stream'; ACT.days = 30; ACT.action = 'parse'; ACT.slug = ''; ACT.offset = 0;
      viewActivity();
    });
    $$('#adminContent [data-copy-target]').forEach(function (b) {
      b.addEventListener('click', function () { copy(b.getAttribute('data-copy-target')); });
    });
    $$('#adminContent [data-asset-del]').forEach(function (b) {
      b.addEventListener('click', async function () {
        const row = b.closest('[data-asset-id]');
        const kind = row.getAttribute('data-asset-type');
        const id = Number(row.getAttribute('data-asset-id'));
        const name = row.querySelector('.asset-main b').textContent;
        if (!confirm('确定永久删除「' + name + '」？删除后无法恢复。')) return;
        b.disabled = true;
        try {
          await api.post('/api/admin/assets/delete', { type: kind, ids: [id] });
          toast('文件已删除', 'ok');
          loadActFiles().catch(function () {});
        } catch (e) {
          toast(e.message, 'err');
          b.disabled = false;
        }
      });
    });
  }

  // ---------- 黑名单 ----------
  async function loadActBlocklist() {
    const d = await api.get('/api/admin/blocklist');
    ACT.blockList = d;
    $('#actBody').innerHTML = actBlocklistHTML(d);
    bindActBlocklist();
  }

  function actBlocklistHTML(d) {
    const items = d.items || [];
    const rows = items.length ? items.map(function (e) {
      const expiry = e.expiresAt ? actFullTime(e.expiresAt) : '永久';
      return '<div class="blk-row"><span class="blk-kind ' + e.kind + '">' + (e.kind === 'ip' ? 'IP' : '用户') +
        '</span><div class="blk-main"><b class="mono">' + esc(e.value) + '</b><small>' +
        (e.reason ? esc(e.reason) : '未填写原因') + '</small></div>' +
        '<div class="blk-meta"><span>到期：' + esc(expiry) + '</span><span>操作人：' + esc(e.createdBy || '—') + '</span></div>' +
        '<span class="tag blk-state ' + (e.active ? 'on' : 'off') + '">' + (e.active ? '生效中' : '已过期') + '</span>' +
        '<button type="button" class="btn btn-ghost btn-sm" data-unblock="' + e.id + '">解除</button></div>';
    }).join('') : '<div class="act-empty">' + icon('shield', 22) + '<b>拦截名单为空</b>' +
      '<p>从行为详情里可以直接拉黑可疑 IP 或账号，也可以在上方手动添加。</p></div>';

    return '<div class="blk-head"><div><div class="act-kicker"><span class="act-live"></span>访问控制</div>' +
      '<h2>拦截名单</h2><p>按 IP 或账号限制访问。误封时可在这里解除，管理员账号不会被加入名单。</p></div>' +
      '<div class="blk-counts"><div><b>' + actNum(d.activeIp) + '</b><span>生效 IP</span></div>' +
      '<div><b>' + actNum(d.activeUser) + '</b><span>生效账号</span></div></div></div>' +
      '<div class="blk-grid"><section class="blk-form panel"><div class="panel-head"><h3>新增拦截</h3></div>' +
      '<div class="panel-body"><div class="field"><label>类型</label><div class="act-range blk-kind-switch">' +
      '<button type="button" data-block-kind="ip" class="' + (ACT.blockKind === 'ip' ? 'on' : '') + '">IP / CIDR</button>' +
      '<button type="button" data-block-kind="user" class="' + (ACT.blockKind === 'user' ? 'on' : '') + '">用户账号</button>' +
      '</div></div><div class="field"><label>' + (ACT.blockKind === 'ip' ? 'IP 或 CIDR' : '用户名') + '</label>' +
      '<input class="input mono" id="blkValue" placeholder="' + (ACT.blockKind === 'ip' ? '203.0.113.8 或 203.0.113.0/24' : '要限制的用户名') + '"></div>' +
      '<div class="field"><label>原因</label><input class="input" id="blkReason" maxlength="200" placeholder="例如：异常高频调用 / 盗刷额度"></div>' +
      '<div class="field"><label>有效期</label><select class="select" id="blkDuration">' +
      '<option value="1">1 小时</option><option value="24" selected>24 小时</option>' +
      '<option value="168">7 天</option><option value="720">30 天</option><option value="0">永久</option></select></div>' +
      '<button type="button" class="btn btn-danger btn-block" id="blkAdd">加入黑名单</button>' +
      '<p class="act-form-hint">用户拦截会阻止登录与账号相关接口；IP 拦截会阻止前台和公开 API，但保留后台入口。</p>' +
      '</div></section><section class="blk-list panel"><div class="panel-head"><div><h3>当前名单</h3>' +
      '<p class="panel-sub">' + actNum(items.length) + ' 条记录，含已过期条目</p></div><span class="sp"></span>' +
      '<button type="button" class="btn btn-quiet btn-sm" id="blkRefresh">' + icon('gauge', 14) + ' 刷新</button></div>' +
      rows + '</section></div>';
  }

  function bindActBlocklist() {
    $$('#adminContent [data-block-kind]').forEach(function (b) {
      b.addEventListener('click', function () {
        ACT.blockKind = b.getAttribute('data-block-kind');
        loadActBlocklist().catch(function () {});
      });
    });
    if ($('#blkRefresh')) $('#blkRefresh').addEventListener('click', function () { loadActBlocklist().catch(function () {}); });
    if ($('#blkAdd')) $('#blkAdd').addEventListener('click', async function () {
      const value = $('#blkValue').value.trim();
      if (!value) { toast(ACT.blockKind === 'ip' ? '请填写 IP 或 CIDR' : '请填写用户名', 'err'); return; }
      const hours = Number($('#blkDuration').value || 0);
      const btn = $('#blkAdd');
      btn.disabled = true; btn.innerHTML = '<span class="spinner"></span> 提交中';
      try {
        await api.post('/api/admin/blocklist', {
          kind: ACT.blockKind,
          value: value,
          reason: $('#blkReason').value.trim(),
          expiresAt: hours > 0 ? Math.floor(Date.now() / 1000) + hours * 3600 : 0
        });
        toast('已加入黑名单', 'ok');
        loadActBlocklist().catch(function () {});
      } catch (e) {
        toast(e.message, 'err');
        btn.disabled = false; btn.textContent = '加入黑名单';
      }
    });
    $$('#adminContent [data-unblock]').forEach(function (b) {
      b.addEventListener('click', async function () {
        if (!confirm('确定解除这条黑名单？')) return;
        b.disabled = true;
        try {
          await api.del('/api/admin/blocklist/' + b.getAttribute('data-unblock'));
          toast('已解除', 'ok');
          loadActBlocklist().catch(function () {});
        } catch (e) {
          toast(e.message, 'err');
          b.disabled = false;
        }
      });
    });
  }

  // ============ 导入导出 ============
  function viewData() {
    $('#adminContent').innerHTML =
      '<div style="display:grid;grid-template-columns:1fr 1fr;gap:14px;align-items:start;max-width:1000px" class="data-grid">' +
      '<div class="panel"><div class="panel-head"><h3>导出</h3></div><div class="panel-body">' +
      '<p style="font-size:13px;color:var(--text-2);line-height:1.7;margin-bottom:14px">' +
      '导出全部接口与分类为 JSON，可用于备份或迁移到其他环境。</p>' +
      '<a class="btn btn-ghost btn-block" href="/api/admin/export" download>' + icon('download', 15) + ' 下载 JSON 备份</a>' +
      '</div></div>' +
      '<div class="panel"><div class="panel-head"><h3>导入</h3></div><div class="panel-body">' +
      '<p style="font-size:13px;color:var(--text-2);line-height:1.7;margin-bottom:12px">' +
      '粘贴导出格式的 JSON。同 slug 的接口会被覆盖。</p>' +
      '<textarea class="textarea" id="impJSON" style="font-family:var(--mono);font-size:11.5px;min-height:180px" ' +
      'placeholder="{ &quot;interfaces&quot;: [ ... ], &quot;categories&quot;: [ ... ] }"></textarea>' +
      '<label class="switchline" style="margin:12px 0"><input type="checkbox" id="impWipe"> ' +
      '导入前清空现有接口（危险）</label>' +
      '<button class="btn btn-primary btn-block" id="impBtn">开始导入</button>' +
      '<div id="impMsg" style="font-size:12.5px;color:var(--text-3);margin-top:10px"></div>' +
      '</div></div></div>';

    $('#impBtn').addEventListener('click', async function () {
      const raw = $('#impJSON').value.trim();
      if (!raw) { toast('请先粘贴 JSON', 'err'); return; }
      let data;
      try { data = JSON.parse(raw); }
      catch (e) { toast('JSON 解析失败：' + e.message, 'err'); return; }
      const wipe = $('#impWipe').checked;
      if (wipe && !confirm('将清空现有全部接口后导入，确定继续？')) return;
      const btn = $('#impBtn');
      btn.disabled = true;
      btn.innerHTML = '<span class="spinner"></span> 导入中';
      try {
        const r = await api.post('/api/admin/import', {
          wipe: wipe,
          interfaces: data.interfaces || data,
          categories: data.categories || []
        });
        $('#impMsg').textContent = '成功导入 ' + r.imported + ' 个接口、' + r.categories + ' 个分类';
        toast('导入完成', 'ok');
        await loadCats();
      } catch (e) { toast(e.message, 'err'); }
      btn.disabled = false;
      btn.textContent = '开始导入';
    });
  }

  const VIEWS = {
    overview: viewOverview,
    interfaces: viewInterfaces,
    categories: viewCategories,
    settings: viewSettings,
    ads: viewAds,
    tts: viewTTS,
    users: viewUsers,
    activity: viewActivity,
    logs: viewActivity,
    data: viewData
  };

  async function loadCats() {
    try {
      const r = await api.get('/api/admin/categories');
      CATS = r.items || [];
    } catch (e) { /* ignore */ }
  }

  // ============ 启动 ============
  async function boot() {
    $$('#adminNav a').forEach(function (a) {
      const label = a.textContent.trim();
      if (label) { a.setAttribute('aria-label', label); a.title = label; }
    });
    $('#loginForm').addEventListener('submit', doLogin);
    $('#btnLogout').addEventListener('click', async function (e) {
      e.preventDefault();
      await api.post('/api/auth/logout', {}).catch(function () {});
      ME = null;
      location.href = '/';          // 退出后回前台，登录统一走 /console
    });
    $('#btnQuickAdd').addEventListener('click', function () { openIfaceEditor(null); });
    window.addEventListener('hashchange', function () { if (ME) route(); });

    // 登录统一走前台 /console，这里只做身份校验
    let user = null;
    try {
      const r = await api.get('/api/auth/me');
      user = r.user || null;
    } catch (e) { user = null; }

    if (!user) { location.replace('/console'); return; }
    if (user.role !== 'admin') {
      $('#loginView').classList.add('hidden');
      $('#adminView').classList.add('hidden');
      document.body.innerHTML =
        '<div style="min-height:100vh;display:grid;place-items:center;text-align:center">' +
        '<div><div style="font-size:15px;margin-bottom:10px">该账号没有后台权限</div>' +
        '<div style="font-size:13px;color:var(--text-3)">请使用管理员账号登录后再访问。</div>' +
        '<div style="margin-top:16px"><a class="btn btn-ghost btn-sm" href="/">返回首页</a>' +
        '<a class="btn btn-ghost btn-sm" href="/console" style="margin-left:8px">切换账号</a></div></div></div>';
      return;
    }
    ME = user;
    if (user.mustChangePass) showForcePass();
    await loadCats();
    try { SETTINGS = (await api.get('/api/admin/settings')).settings; } catch (e) { /* ignore */ }
    showAdmin();
  }

  document.addEventListener('DOMContentLoaded', boot);
})();
