import type { ConfirmModalOptions } from './confirm-modal';
import { tr } from './translate';

let cancelActive: (() => void) | undefined;

export function confirmModal(options: ConfirmModalOptions): Promise<{ confirm: boolean; cancel: boolean }> {
  cancelActive?.();
  const previous = document.activeElement;
  const dialog = document.createElement('dialog');
  dialog.className = 'confirm-modal';
  const title = document.createElement('h2');
  title.id = title.className = 'confirm-modal-title';
  title.tabIndex = -1;
  title.textContent = options.title;
  const content = document.createElement('p');
  content.id = content.className = 'confirm-modal-content';
  content.textContent = options.content;
  dialog.setAttribute('aria-labelledby', title.id);
  dialog.setAttribute('aria-describedby', content.id);
  const actions = document.createElement('div');
  actions.className = 'confirm-modal-actions';
  dialog.append(title, content, actions);

  return new Promise(resolve => {
    function finish(confirm: boolean) {
      if (cancelActive !== cancel) return;
      cancelActive = undefined;
      window.removeEventListener('pagehide', cancel);
      window.removeEventListener('popstate', cancel);
      dialog.close();
      dialog.remove();
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus({ preventScroll: true });
      resolve({ confirm, cancel: !confirm });
    }
    function cancel() { finish(false); }
    function button(label: string, kind: string, click: () => void) {
      const el = document.createElement('button');
      el.type = 'button';
      el.className = 'confirm-modal-button confirm-modal-' + kind;
      el.textContent = label;
      el.onclick = click;
      actions.append(el);
      return el;
    }
    if (options.showCancel === false) actions.classList.add('is-single');
    else button(options.cancelText ?? tr('取消'), 'cancel', cancel);
    const confirm = button(options.confirmText ?? tr('确定'), 'confirm', () => finish(true));
    if (options.danger) confirm.classList.add('is-danger');
    cancelActive = cancel;
    window.addEventListener('pagehide', cancel);
    window.addEventListener('popstate', cancel);
    dialog.addEventListener('close', cancel);
    dialog.addEventListener('cancel', event => {
      event.preventDefault();
      cancel();
    });
    document.body.append(dialog);
    dialog.showModal();
    title.focus({ preventScroll: true });
  });
}
