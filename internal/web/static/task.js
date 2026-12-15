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

  document.addEventListener('click', function (e) {
    var b = e.target.closest ? e.target.closest('button[data-copy]') : null;
    if (!b || !navigator.clipboard) {
      return;
    }
    navigator.clipboard.writeText(b.dataset.copy).then(function () {
      var status = b.parentElement.parentElement.querySelector('[data-copy-status]');
      if (status) {
        status.textContent = b.dataset.done || '';
        setTimeout(function () { status.textContent = ''; }, 3000);
      }
    });
  });
})();
