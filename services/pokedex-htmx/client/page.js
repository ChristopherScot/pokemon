(function () {
  'use strict'

  // The browser test waits for data-busy to clear. Count requests because
  // several htmx requests can overlap.
  var pending = 0
  var mark = function (n) {
    pending = Math.max(0, pending + n)
    if (pending === 0) document.body.removeAttribute('data-busy')
    else document.body.setAttribute('data-busy', String(pending))
  }
  document.body.addEventListener('htmx:beforeRequest', function () { mark(1) })
  // A queued pick can replace #team before its afterSettle event reaches
  // body. Count completions at afterRequest so the page can become idle.
  document.body.addEventListener('htmx:afterRequest', function () { mark(-1) })

  // Search the cards already on the page, within the current type filter.
  var search = document.getElementById('search')
  var count = document.getElementById('count')

  function filter() {
    var q = search.value.trim().toLowerCase()
    var cards = document.querySelectorAll('#grid .card')
    var shown = 0
    for (var i = 0; i < cards.length; i++) {
      var name = cards[i].id.slice('card-'.length)
      var hit = !q || name.indexOf(q) !== -1
      cards[i].classList.toggle('hidden', !hit)
      if (hit) shown++
    }
    var empty = document.getElementById('no-match')
    if (empty) {
      empty.hidden = !(q && shown === 0)
      document.getElementById('no-match-q').textContent = search.value
    }
    // Announce the result count to screen readers.
    count.textContent = q ? shown + ' pokemon match ' + search.value : ''
  }

  if (search) {
    search.addEventListener('input', filter)
    // A team change also updates the grid out of band. Reapply the name
    // filter once the swaps have settled.
    document.body.addEventListener('htmx:afterSettle', filter)
  }

  // Keep the filters below the sticky header when team changes alter
  // its height without resizing the window.
  var bar = document.getElementById('topbar')
  if (bar && typeof ResizeObserver !== 'undefined') {
    var publish = function () {
      document.documentElement.style.setProperty(
        '--topbar-h', bar.getBoundingClientRect().height + 'px')
    }
    publish()
    new ResizeObserver(publish).observe(bar)
  }

  // The browser estimates the platform from client hints, WebGL or the
  // user agent. The server uses that estimate to pick GitHub downloads.
  window.platform = function () { return window.__plat || {} }

  function detect() {
    var ua = navigator.userAgent
    var data = navigator.userAgentData
    var hint = (data && data.platform) || ''
    var os = /Mac|Darwin/i.test(hint + ua) ? 'darwin'
      : (/Linux|X11/i.test(hint + ua) && !/Android/i.test(ua)) ? 'linux' : ''
    if (!os) return Promise.resolve(null)

    var viaHints = data && data.getHighEntropyValues
      ? data.getHighEntropyValues(['architecture']).catch(function () { return null })
      : Promise.resolve(null)

    return viaHints.then(function (high) {
      var arch = high && high.architecture
        ? (high.architecture === 'arm' ? 'arm64' : 'amd64') : ''
      if (!arch) {
        try {
          var gl = document.createElement('canvas').getContext('webgl')
          var dbg = gl && gl.getExtension('WEBGL_debug_renderer_info')
          var r = dbg && gl ? String(gl.getParameter(dbg.UNMASKED_RENDERER_WEBGL)) : ''
          if (/Apple [GM]/.test(r)) arch = 'arm64'
        } catch (e) { /* canvas blocked */ }
      }
      if (!arch) arch = /aarch64|arm64/i.test(ua) ? 'arm64' : 'amd64'
      return { os: os, arch: arch }
    })
  }

  // Trigger the footer request only for a recognised platform.
  var footer = document.getElementById('downloads')
  if (footer) {
    detect().then(function (plat) {
      if (!plat) return
      window.__plat = plat
      window.htmx.trigger(footer, 'probed')
    })
  }
})()
