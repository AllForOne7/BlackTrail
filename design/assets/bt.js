/* Prototype behaviour only. In the product these are server-rendered htmx fragments. */
(() => {
  const root = document.documentElement;
  const $ = (s, el = document) => el.querySelector(s);
  const $$ = (s, el = document) => [...el.querySelectorAll(s)];
  try { const t = localStorage.getItem('bt-theme'); if (t) root.dataset.theme = t; } catch (e) {}

  const show = state => {
    $$('[data-show]').forEach(el => { el.hidden = !el.dataset.show.split(' ').includes(state); });
    $$('[data-state]').forEach(b => b.setAttribute('aria-pressed', String(b.dataset.state === state)));
  };

  const toast = text => {
    $$('.toast').forEach(t => t.remove());
    const t = document.createElement('div');
    t.className = 'toast'; t.setAttribute('role', 'status'); t.textContent = text;
    document.body.append(t); setTimeout(() => t.remove(), 4000);
  };

  const filterCatalog = () => {
    const form = $('#filters'); if (!form) return;
    const q = $('#q').value.trim().toLowerCase();
    const picked = name => $$(`input[name=${name}]:checked`, form).map(i => i.value);
    const tracks = picked('track'), diffs = picked('diff'), states = picked('status');
    const topic = $('#topic').value;
    let shown = 0;
    $$('#tasks > li').forEach(li => {
      const d = li.dataset;
      const ok = (!q || li.textContent.toLowerCase().includes(q)) && (!tracks.length || tracks.includes(d.track)) &&
        (!diffs.length || diffs.includes(d.diff)) && (!states.length || states.includes(d.status)) && (!topic || d.topic === topic);
      li.hidden = !ok; if (ok) shown++;
    });
    $('#count').textContent = shown;
    $('#none').hidden = shown > 0;
    const sort = $('#sort').value, list = $('#tasks');
    $$('#tasks > li').sort((a, b) => sort === 'points' ? b.dataset.points - a.dataset.points
      : sort === 'easy' ? a.dataset.diff - b.dataset.diff : a.dataset.order - b.dataset.order).forEach(li => list.append(li));
  };

  document.addEventListener('input', e => { if (e.target.closest('#filters') || ['q', 'sort', 'topic'].includes(e.target.id)) filterCatalog(); });

  document.addEventListener('click', e => {
    const b = e.target.closest('button'); if (!b) return;
    if (b.dataset.theme !== undefined) {
      const dark = root.dataset.theme ? root.dataset.theme === 'dark' : matchMedia('(prefers-color-scheme: dark)').matches;
      root.dataset.theme = dark ? 'light' : 'dark';
      try { localStorage.setItem('bt-theme', root.dataset.theme); } catch (err) {}
    }
    if (b.dataset.state) show(b.dataset.state);
    if (b.dataset.open) $('#' + b.dataset.open).showModal();
    if (b.dataset.close !== undefined) b.closest('dialog').close();
    if (b.dataset.toast) toast(b.dataset.toast);
    if (b.dataset.copy) { navigator.clipboard?.writeText(b.dataset.copy); toast('Адресу скопійовано'); }
    if (b.id === 'hint') {
      const next = $('.hint-item[hidden]'); if (next) { next.hidden = false; next.focus(); }
      const left = $$('.hint-item[hidden]').length;
      b.textContent = left ? `Відкрити наступну підказку (залишилось ${left})` : 'Усі підказки відкрито';
      b.disabled = !left;
    }
    if (b.id === 'filters-toggle') { const f = b.closest('.filters'); b.setAttribute('aria-expanded', String(f.classList.toggle('open'))); }
    if (b.id === 'reset') { $('#filters').reset(); $('#q').value = ''; $('#topic').value = ''; filterCatalog(); }
    if (b.dataset.track) {
      $$('[data-track]').forEach(x => x.setAttribute('aria-pressed', String(x.dataset.track === b.dataset.track)));
      $$('[data-for]').forEach(x => { x.hidden = x.dataset.for !== b.dataset.track; });
      $('#content').classList.toggle('track-defence', b.dataset.track === 'defence');
    }
  });

  document.addEventListener('submit', e => {
    const f = e.target;
    if (f.method === 'dialog') return;
    e.preventDefault();
    if (f.id === 'flag-form') {
      const v = $('input', f).value.trim(), btn = $('button', f);
      if (!v) { show('empty'); return; }
      btn.setAttribute('aria-busy', 'true');
      setTimeout(() => { btn.removeAttribute('aria-busy'); show(v === 'BT{demo}' ? 'correct' : 'wrong'); }, 600);
    }
    if (f.id === 'login-form' || f.id === 'register-form') {
      const bad = $$('input[required]', f).filter(i => i.value.length < Number(i.minLength > 0 ? i.minLength : 1));
      $$('input', f).forEach(i => i.removeAttribute('aria-invalid'));
      if (bad.length) { bad.forEach(i => i.setAttribute('aria-invalid', 'true')); bad[0].focus(); show('invalid'); return; }
      show('loading'); setTimeout(() => show('success'), 900);
    }
  });

  addEventListener('DOMContentLoaded', () => {
    const wanted = new URLSearchParams(location.search).get('state');
    const first = $('[data-state]');
    if (first) show(wanted || first.dataset.state);
  });
})();
