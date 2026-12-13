// SPDX-License-Identifier: AGPL-3.0-only

// On a sign-up waiting for an admin (SCR-AUTH-SIGNUP), asks
// API-AUTH-SIGNUP-STATUS whether the account is approved yet and, once it is,
// shows the banner with the sign-in link (email filled in). The CSP allows
// only scripts from this origin, so it is a file; without it the page still
// says to sign in once approved.
(function () {
  var wait = document.getElementById('signup-wait');
  var done = document.getElementById('approved');
  var url = wait && wait.getAttribute('data-status');
  if (!url || !done || !window.fetch) return;
  var started = Date.now();

  // Every 5 seconds for the first 2 minutes, then every 30.
  function later() {
    setTimeout(check, Date.now() - started < 120000 ? 5000 : 30000);
  }

  function approved() {
    wait.hidden = true;
    done.hidden = false;
    var link = document.getElementById('approved-signin');
    if (link) link.focus();
  }

  function check() {
    fetch(url, { credentials: 'same-origin', cache: 'no-store' })
      .then(function (res) {
        // 410: the token expired or the server restarted; stop asking.
        if (res.status === 410) return;
        if (!res.ok) return later();
        return res.json().then(function (body) {
          if (body && body.approved) approved();
          else later();
        });
      })
      .catch(later);
  }

  later();
})();
