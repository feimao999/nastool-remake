try {
  var saved = localStorage.getItem('color-scheme');
  var meta = document.querySelector('meta[name="color-scheme"]');
  if (meta) meta.content = saved || 'light dark';
} catch (e) {}
