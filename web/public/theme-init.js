// Puts the theme this device last showed on the page before the first paint,
// so the page doesn't flash the default colors (the Content-Security-Policy
// allows no inline script, hence this file). src/theme.ts takes over from
// here and follows the theme saved on the server. The colors are each
// theme's --bg, for the phone's status bar (scripts/theme-check.mjs keeps
// them in line with the CSS).
;(function () {
  var bg = {
    dark: '#111214',
    light: '#f7f7f5',
    hearth: '#150f0b',
    harbor: '#091320',
    moss: '#0a140c',
    contrast: '#000000',
    linen: '#f9f3ec',
    petal: '#fbf1f8',
    glacier: '#edf6fb',
  }
  var id = 'system'
  try {
    id = localStorage.getItem('collie.theme') || id
  } catch (e) {
    /* storage blocked */
  }
  if (!Object.prototype.hasOwnProperty.call(bg, id)) id = matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
  document.documentElement.setAttribute('data-theme', id)
  var metas = document.querySelectorAll('meta[name="theme-color"]')
  for (var i = 0; i < metas.length; i++) metas[i].setAttribute('content', bg[id])
})()
