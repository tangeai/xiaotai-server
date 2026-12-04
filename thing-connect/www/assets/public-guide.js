// Progressive enhancement: all content and navigation work without JavaScript.
(() => {
  const i18n = window.WebI18n;
  if (i18n) {
    // This template contains system documentation. Explicitly exclude published
    // catalog values, branding and commands from text bindings.
    const scope = document.querySelector('[data-guide-copy]');
    const walker = document.createTreeWalker(scope, NodeFilter.SHOW_TEXT);
    const nodes = [];
    while (walker.nextNode()) nodes.push(walker.currentNode);
    for (const node of nodes) {
      if (node.parentElement.closest('script, style, pre, code, [data-user-content]')) continue;
      const original = node.textContent;
      const key = original.trim();
      if (!key) continue;
      // Link arrows are decoration, not part of article source labels.
      const suffix = key.endsWith(' →') ? ' →' : '';
      const source = suffix ? key.slice(0, -suffix.length) : key;
      i18n.bindText(node, () => original.replace(key, i18n.t(source) + suffix));
    }
    const attributes = [...scope.querySelectorAll('[aria-label], img[alt]')].map(element => ({
      element, values: ['aria-label', 'alt'].filter(name => element.hasAttribute(name)).map(name => [name, element.getAttribute(name)])
    }));
    const title = document.title;
    function updateGuideLanguage() {
      attributes.forEach(({element, values}) => values.forEach(([name, value]) => {
        if (!element.closest('[data-user-content]')) element.setAttribute(name, i18n.t(value));
      }));
      const heading = scope.querySelector('h1')?.textContent;
      const brand = document.querySelector('.site-header [data-i18n="site.brand"]')?.textContent;
      document.title = i18n.getLanguage() === 'en' && heading && brand ? heading + ' | ' + brand : title;
    }
    updateGuideLanguage();
    i18n.onChange(updateGuideLanguage);
  }
  const gallery = document.querySelector('.product-gallery[data-video]');
  if (gallery) {
    const name = document.querySelector('.product-intro h1').textContent;
    const updateVideo = () => window.BoardResources.enableVideo(gallery, gallery.dataset.video, name);
    updateVideo();
    i18n?.onChange(updateVideo);
  }
  document.addEventListener('click', (event) => {
    const questionLink = event.target.closest('.faq-sidebar a[href^="#"]');
    if (questionLink) openAnswer(questionLink.getAttribute('href'));
  });
  function openAnswer(hash = location.hash) {
    let id;
    try { id = decodeURIComponent(hash.slice(1)); } catch { return; }
    const answer = document.getElementById(id);
    if (answer?.matches('details.faq-item')) answer.open = true;
  }
  window.addEventListener('hashchange', () => openAnswer());
  openAnswer();
})();
