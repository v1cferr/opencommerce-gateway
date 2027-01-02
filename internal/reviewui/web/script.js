// The page works without this. It saves while the person answers, and adds
// single-key shortcuts.
'use strict';

(() => {
  const form = document.querySelector('#answers');
  if (!form) return;
  const status = document.querySelector('#status');
  const say = (what) => { status.textContent = form.dataset[what]; };

  // A page kept by the browser shows what was there before the last save.
  addEventListener('pageshow', (e) => { if (e.persisted) location.reload(); });

  // How much is left, as the server counts it. Only for what was saved.
  const left = () => {
    const open = [...form.querySelectorAll('fieldset[data-counts]')].filter((f) => f.querySelector('input:checked').value === '').length;
    const n = Number(form.dataset.others) + open;
    const of = Number(form.dataset.of);
    const text = n > 1 ? form.dataset.left.replace('%d', n) : form.dataset[n ? 'one' : 'none'];
    document.querySelector('#left').textContent = text.replace('%d', of);
    document.querySelector('#bar').value = of - n;
  };

  let dirty = false;
  let leaving = false;
  let running = null;
  let timer = 0;

  const body = () => {
    const b = new URLSearchParams(new FormData(form));
    b.set('go', 'stay');
    return b;
  };

  // One request at a time. After each, what was sent is what the page shows.
  const send = async () => {
    while (dirty) {
      dirty = false;
      say('saving');
      const sent = body();
      try {
        const res = await fetch(form.action, { method: 'POST', body: sent, signal: AbortSignal.timeout(10000) });
        if (res.status !== 204) throw new Error(String(res.status));
      } catch {
        dirty = true;
        say('failed');
        return;
      }
      for (const field of form.elements) {
        if (field.name.startsWith('was.')) field.value = sent.get(field.name.slice(4)) ?? '';
      }
    }
    say('saved');
    left();
  };

  const save = () => {
    clearTimeout(timer);
    if (running || !dirty) return;
    running = send().finally(() => { running = null; });
  };

  form.addEventListener('change', () => { dirty = true; save(); });
  form.addEventListener('input', (e) => {
    if (e.target.type !== 'textarea') return;
    dirty = true;
    clearTimeout(timer);
    timer = setTimeout(save, 800);
  });
  form.addEventListener('submit', (e) => {
    leaving = true;
    clearTimeout(timer);
    if (!running) return;
    e.preventDefault();
    running.then(() => form.requestSubmit(e.submitter));
  });
  addEventListener('pagehide', () => {
    if (dirty && !leaving) navigator.sendBeacon(form.action, body());
  });

  const keys = document.querySelector('#keys');
  const on = keys.querySelector('input');
  keys.hidden = false;
  try { on.checked = localStorage.getItem('keys') !== 'off'; } catch { /* stays on */ }
  on.addEventListener('change', () => {
    try { localStorage.setItem('keys', on.checked ? 'on' : 'off'); } catch { /* only this page */ }
  });

  const answers = { 1: 'yes', 2: 'no', 3: 'unsure', 0: '' };
  const cards = [...form.querySelectorAll('.card')];

  addEventListener('keydown', (e) => {
    if (!on.checked || e.ctrlKey || e.altKey || e.metaKey || e.isComposing) return;
    if (e.target.closest('textarea, select, input:not([type=radio])')) return;
    const at = cards.findIndex((c) => c.contains(document.activeElement));
    const key = e.key.toLowerCase();
    if (key === 'j' || key === 'k') {
      const card = cards[key === 'j' ? at + 1 : at - 1];
      if (!card) return;
      e.preventDefault();
      card.querySelector('input:checked').focus({ preventScroll: true });
      card.scrollIntoView({ block: 'start' });
    } else if (key in answers && at >= 0) {
      e.preventDefault();
      const question = document.activeElement.closest('fieldset') ?? cards[at].querySelector('fieldset');
      const radio = question.querySelector(`input[type=radio][value="${answers[key]}"]`);
      radio.focus();
      radio.click();
    }
  });
})();
