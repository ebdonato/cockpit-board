// Lightbox da Galeria de Telas (vanilla JS, sem build).
// Sem JavaScript, cada captura continua sendo um link direto para o PNG em tamanho real.
(() => {
  'use strict';

  const dialog = document.getElementById('lightbox');
  if (!dialog || typeof dialog.showModal !== 'function') {
    return;
  }

  const image = dialog.querySelector('.lightbox__image');
  const caption = dialog.querySelector('.lightbox__caption');
  const closeButton = dialog.querySelector('[data-lightbox-close]');

  function open(link) {
    const thumbnail = link.querySelector('img');
    const figcaption = link.closest('figure')?.querySelector('figcaption');

    image.src = link.href;
    image.alt = thumbnail?.alt ?? '';
    caption.replaceChildren(...(figcaption ? figcaption.cloneNode(true).childNodes : []));
    dialog.showModal();
  }

  for (const link of document.querySelectorAll('a[data-lightbox]')) {
    link.setAttribute('aria-haspopup', 'dialog');
    link.addEventListener('click', (event) => {
      if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
        return;
      }
      event.preventDefault();
      open(link);
    });
  }

  closeButton.addEventListener('click', () => dialog.close());

  // Clique no fundo escuro (fora da imagem e da legenda) fecha; Escape é nativo do <dialog>.
  dialog.addEventListener('click', (event) => {
    if (event.target === dialog) {
      dialog.close();
    }
  });
})();
