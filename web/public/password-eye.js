// SPDX-License-Identifier: AGPL-3.0-only

// Adds a show/hide button to each password field of the pages Go renders
// (SCR-AUTH-*, SCR-PAIR-CONNECT). The CSP allows only scripts from this origin,
// so it is a file, not an inline script; without it the fields work as before.
(function () {
  var VI = document.documentElement.lang === 'vi';
  var ICON = '<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">';
  var EYE = ICON + '<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/></svg>';
  var EYE_OFF = ICON + '<path d="M9.9 4.24A9.1 9.1 0 0 1 12 4c6.5 0 10 8 10 8a18.5 18.5 0 0 1-2.16 3.19"/><path d="M6.61 6.61A13.5 13.5 0 0 0 2 12s3.5 8 10 8a9.7 9.7 0 0 0 5.39-1.61"/><path d="M14.12 14.12a3 3 0 1 1-4.24-4.24"/><path d="M2 2l20 20"/></svg>';

  document.querySelectorAll('input[type="password"]').forEach(function (input) {
    var focused = document.activeElement === input;
    var wrap = document.createElement('span');
    wrap.className = 'pw-field';
    input.parentNode.insertBefore(wrap, input);
    wrap.appendChild(input);
    // An older base.css without the .pw-field rules would put the button under
    // the field as a plain grey button: leave the field as it was instead.
    if (getComputedStyle(wrap).position !== 'relative') {
      wrap.parentNode.insertBefore(input, wrap);
      wrap.remove();
      if (focused) input.focus();
      return;
    }

    var btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'pw-eye';
    var show = function (on) {
      input.type = on ? 'text' : 'password';
      var label = VI ? (on ? 'Ẩn mật khẩu' : 'Hiện mật khẩu') : (on ? 'Hide password' : 'Show password');
      btn.setAttribute('aria-label', label);
      btn.setAttribute('aria-pressed', on ? 'true' : 'false');
      btn.title = label;
      btn.innerHTML = on ? EYE_OFF : EYE;
    };
    btn.addEventListener('click', function () {
      show(input.type === 'password');
      input.focus();
    });
    show(false);
    wrap.appendChild(btn);
    if (focused) input.focus();
  });

  // Hide the passwords again before a form posts, so the browser still offers
  // to save them.
  document.addEventListener('submit', function (e) {
    e.target.querySelectorAll('.pw-field input').forEach(function (i) { i.type = 'password'; });
  }, true);
})();
