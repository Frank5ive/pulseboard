// Runs before first paint: picks light/dark without a flash and marks that scripts work.
(function () {
  var saved = null;
  try { saved = localStorage.getItem('pb-theme'); } catch (e) { /* storage blocked */ }
  var dark = saved ? saved === 'dark' : window.matchMedia('(prefers-color-scheme: dark)').matches;
  var root = document.documentElement;
  root.setAttribute('data-theme', dark ? 'dark' : 'light');
  root.classList.add('js');
})();
