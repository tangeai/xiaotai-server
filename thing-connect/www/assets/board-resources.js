// Shared by the board catalog and product detail pages.
(() => {
  function videoLinks(raw) {
    let url;
    try { url = new URL(raw); } catch { return; }
    if (url.protocol !== 'https:' || !['www.bilibili.com', 'm.bilibili.com', 'bilibili.com'].includes(url.host)) return;
    const video = /^\/video\/(BV[0-9A-Za-z]{10}|av\d+)\/?$/.exec(url.pathname)?.[1];
    if (!video) return;
    const player = new URL('https://player.bilibili.com/player.html');
    const watch = new URL(`https://www.bilibili.com/video/${video}/`);
    if (video.startsWith('BV')) player.searchParams.set('bvid', video);
    else player.searchParams.set('aid', video.slice(2));
    const page = url.searchParams.get('p');
    if (/^[1-9]\d*$/.test(page)) {
      player.searchParams.set('page', page);
      watch.searchParams.set('p', page);
    }
    player.searchParams.set('autoplay', '1');
    return { player: player.href, watch: watch.href };
  }

  function enableVideo(container, raw, name) {
    container.querySelector('.board-video-play')?.remove();
    const links = videoLinks(raw);
    if (!links) return;
    container.classList.add('board-video-art');
    const play = document.createElement('button');
    play.type = 'button';
    play.className = 'board-video-play';
    const label = () => (document.documentElement.lang === 'en' ? 'Play demo video' : '播放演示视频') + ' · ' + name;
    play.setAttribute('aria-label', label());
    play.addEventListener('click', () => {
      const dialog = document.createElement('dialog');
      dialog.className = 'board-video-dialog';
      dialog.setAttribute('aria-label', label());
      const controls = document.createElement('div');
      controls.className = 'board-video-controls';
      const watch = document.createElement('a');
      watch.href = links.watch;
      watch.target = '_blank';
      watch.rel = 'noopener noreferrer';
      watch.textContent = window.SiteI18n.t('landing.openBilibili');
      const close = document.createElement('button');
      close.type = 'button';
      close.className = 'corner-close';
      close.autofocus = true;
      close.setAttribute('data-i18n-aria-label', 'landing.close');
      close.setAttribute('aria-label', window.SiteI18n.t('landing.close'));
      close.addEventListener('click', () => dialog.close());
      const frame = document.createElement('iframe');
      frame.title = label();
      frame.allow = 'autoplay; fullscreen; picture-in-picture';
      frame.allowFullscreen = true;
      frame.src = links.player;
      controls.append(watch, close);
      dialog.append(controls, frame);
      dialog.addEventListener('click', event => { if (event.target === dialog) dialog.close(); });
      dialog.addEventListener('close', () => dialog.remove(), { once: true });
      document.body.append(dialog);
      dialog.showModal();
    });
    container.append(play);
  }

  function actions(board, t) {
    const group = document.createElement('div');
    group.className = 'catalog-actions';
    for (const [field, label, style] of [
      ['web_flasher_url', 'landing.flashNow', 'primary'],
      ['repository_url', 'landing.repository', 'repo-link'],
    ]) {
      if (!board[field]) continue;
      let url;
      try { url = new URL(board[field]); } catch { continue; }
      if (url.protocol !== 'https:' || url.username || url.password) continue;
      const link = document.createElement('a');
      link.className = style;
      link.href = url.href;
      link.target = '_blank';
      link.rel = 'noopener noreferrer';
      link.textContent = t(label);
      group.append(link);
    }
    return group;
  }

  window.BoardResources = { enableVideo, actions };
})();
