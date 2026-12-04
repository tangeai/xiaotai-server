(() => {
  const fallbackImage = `data:image/svg+xml,${encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 220"><rect width="320" height="220" rx="20" fill="#e5f5f6"/><rect x="76" y="40" width="168" height="140" rx="14" fill="#2b929c"/><rect x="102" y="66" width="116" height="72" rx="6" fill="#142329"/><text x="160" y="112" text-anchor="middle" fill="#78d2dc" font-size="24" font-family="Arial">BOARD</text></svg>')}`;
  const i18n = window.SiteI18n;
  const statusNames = { ready: 'boards.ready', adapting: 'boards.adapting', planned: 'boards.planned' };
  const statusClass = { ready: 'ready', adapting: 'doing', planned: 'planned' };
  const featured = document.querySelector('#featured-list');
  const list = document.querySelector('#board-list');
  let boards = [];

  const text = (tag, className, value) => {
    const element = document.createElement(tag);
    if (className) element.className = className;
    element.textContent = value || '';
    return element;
  };
  const image = (board) => {
    const element = document.createElement('img');
    element.src = board.image_url || fallbackImage;
    element.alt = i18n.t('boards.productImage', { name: board.name });
    element.loading = 'lazy';
    element.addEventListener('error', () => { element.src = fallbackImage; }, { once: true });
    return element;
  };
  const status = (board) => text('span', `status ${statusClass[board.adaptation_status] || 'planned'}`, i18n.t(statusNames[board.adaptation_status] || 'boards.planned'));
  const detailURL = (board) => board.detail_slug ? `/boards/${encodeURIComponent(board.detail_slug)}` : '';
  const detailHeading = (board) => {
    const heading = text('h2', '', board.name);
    if (board.detail_slug) {
      const link = text('a', '', board.name);
      link.href = detailURL(board);
      heading.replaceChildren(link);
    }
    return heading;
  };
  const featuredCard = (board) => {
    const card = document.createElement('article');
    card.className = 'featured-card';
    const url = detailURL(board);
    const photo = text(url ? 'a' : 'div', 'board-photo');
    if (url) photo.href = url;
    photo.append(image(board));
    card.append(photo);
    const identity = document.createElement('div');
    identity.append(text('small', '', board.vendor), detailHeading(board), text('code', '', board.model));
    if (board.capabilities?.length) identity.append(text('p', 'board-capabilities', board.capabilities.join(' · ')));
    card.append(identity, status(board));
    const resources = window.BoardResources.actions(board, i18n.t);
    if (resources.childElementCount) card.append(resources);
    return card;
  };
  const boardRow = (board) => {
    const row = document.createElement('article');
    row.className = 'board-row';
    const identity = document.createElement('div');
    identity.className = 'identity';
    identity.append(text('small', '', board.vendor), detailHeading(board));
    row.append(identity, text('code', 'model', board.model), text('b', 'chip', board.chip), text('span', 'capabilities', (board.capabilities || []).join(' · ')), status(board));
    const resources = window.BoardResources.actions(board, i18n.t);
    if (resources.childElementCount) row.append(resources);
    return row;
  };
  function render(data) {
    boards = data.boards || [];
    document.querySelector('#board-count').textContent = i18n.t(boards.length === 1 ? 'boards.countOne' : 'boards.count', { count: boards.length });
    document.querySelector('#empty').hidden = boards.length !== 0;
    featured.replaceChildren(...boards.slice(0, 20).map(featuredCard));
    const more = boards.slice(20);
    document.querySelector('#more-section').hidden = more.length === 0;
    list.replaceChildren(...more.map(boardRow));
    openRequestedDetail();
  }
  function openRequestedDetail() {
    let requested = '';
    try { requested = decodeURIComponent(location.hash.slice(1)); } catch (_) { /* Ignore malformed links. */ }
    if (!requested) return;
    const selected = boards.find((board) => board.detail_slug === requested);
    if (selected) location.replace(detailURL(selected));
  }
  async function load() {
    document.querySelector('#catalog-error').hidden = true;
    try {
      const response = await fetch('/v1/boards', { headers: { Accept: 'application/json' } });
      const body = await response.json();
      if (!response.ok || body.code !== 200) throw new Error(body.msg || '加载失败');
      render(body.data);
    } catch (_) {
      document.querySelector('#catalog-error').hidden = false;
    }
  }
  document.querySelector('#retry').addEventListener('click', load);
  window.addEventListener('hashchange', openRequestedDetail);
  i18n.onChange(() => {
    document.querySelector('#board-count').textContent = i18n.t(boards.length === 1 ? 'boards.countOne' : 'boards.count', { count: boards.length });
    featured.replaceChildren(...boards.slice(0, 20).map(featuredCard));
    list.replaceChildren(...boards.slice(20).map(boardRow));
  });
  const initial = document.getElementById('public-catalog-data');
  if (initial) {
    try {
      const value = JSON.parse(initial.textContent);
      if (value.status === 'error') document.querySelector('#catalog-error').hidden = false;
      else render(value);
      return;
    } catch (_) { /* Fetch fallback. */ }
  }
  load();
})();
