// Small helpers of the task page. It works without this file: the address can be
// selected and copied by hand, and the result of an answer is on the page anyway.
(function () {
  'use strict';

  // After an answer the page loads from the top: bring the result into view.
  var result = document.getElementById('result');
  if (result) {
    result.scrollIntoView({ block: 'center' });
    result.focus({ preventScroll: true });
  }

  // navigator.clipboard exists only on https and localhost; a site on a plain http address
  // (a school network) needs the older way.
  function copyText(text) {
    if (navigator.clipboard && window.isSecureContext) {
      return navigator.clipboard.writeText(text);
    }
    return new Promise(function (resolve, reject) {
      var t = document.createElement('textarea');
      t.value = text;
      t.setAttribute('readonly', '');
      t.style.position = 'fixed';
      t.style.opacity = '0';
      document.body.appendChild(t);
      t.select();
      var ok = false;
      try { ok = document.execCommand('copy'); } catch (err) { ok = false; }
      document.body.removeChild(t);
      if (ok) { resolve(); } else { reject(); }
    });
  }

  document.addEventListener('click', function (e) {
    var b = e.target.closest ? e.target.closest('button[data-copy]') : null;
    if (!b) {
      return;
    }
    copyText(b.dataset.copy).then(function () {
      var status = b.parentElement.parentElement.querySelector('[data-copy-status]');
      if (status) {
        status.textContent = b.dataset.done || '';
        setTimeout(function () { status.textContent = ''; }, 3000);
      }
    });
  });
})();
