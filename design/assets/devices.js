/* Device preview: puts the chosen screen into the three frames. */
(() => {
  const select = document.getElementById('page');
  const load = page => {
    document.querySelectorAll('.screen iframe').forEach(f => { f.src = page; });
    select.value = page;
  };
  select.addEventListener('change', () => load(select.value));
  const wanted = new URLSearchParams(location.search).get('p');
  load([...select.options].some(o => o.value === wanted) ? wanted : select.options[0].value);
})();
