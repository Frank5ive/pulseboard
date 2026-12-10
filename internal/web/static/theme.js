// Runs before first paint so there is no light/dark flash.
(function () {
  var saved = null;
  try { saved = localStorage.getItem('pb-theme'); } catch (e) { /* storage blocked */ }
  var dark = saved ? saved === 'dark' : window.matchMedia('(prefers-color-scheme: dark)').matches;
  document.documentElement.setAttribute('data-theme', dark ? 'dark' : 'light');
})();
