// Stops a form from being sent twice and shows that it is being sent.
// Forms work without this file: it only improves them.
(function () {
  'use strict';

  function button(form) {
    return form.querySelector('button[type="submit"]');
  }

  function reset(form) {
    delete form.dataset.sent;
    var b = button(form);
    if (b) {
      b.removeAttribute('aria-busy');
      b.removeAttribute('aria-disabled');
      if (b.dataset.label) {
        b.textContent = b.dataset.label;
      }
    }
  }

  document.addEventListener('submit', function (e) {
    var form = e.target;
    if (!form.hasAttribute || !form.hasAttribute('data-once')) {
      return;
    }
    if (form.dataset.sent === '1') {
      e.preventDefault();
      return;
    }
    form.dataset.sent = '1';
    var b = button(form);
    if (b) {
      b.dataset.label = b.textContent;
      b.setAttribute('aria-busy', 'true');
      b.setAttribute('aria-disabled', 'true');
      if (b.dataset.busy) {
        b.textContent = b.dataset.busy;
      }
    }
  });

  // Filters apply as soon as a box or a list changes; the button is there without a script.
  document.addEventListener('change', function (e) {
    var form = e.target.form;
    if (form && form.hasAttribute('data-autosubmit') && e.target.type !== 'search') {
      form.requestSubmit();
    }
  });

  // On a narrow screen the filters start folded, unless some are set.
  document.querySelectorAll('details.filters').forEach(function (d) {
    if (window.matchMedia('(max-width: 1079px)').matches && d.dataset.count === '0') {
      d.open = false;
    }
  });

  // A rendered preview comes back with the page: bring it into view.
  var preview = document.getElementById('preview');
  if (preview) {
    preview.focus();
  }

  // Coming back with the Back button must not leave the form stuck.
  window.addEventListener('pageshow', function () {
    document.querySelectorAll('form[data-once]').forEach(reset);
  });
})();
