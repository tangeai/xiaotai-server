// Called once when the H5 close button mounts. Native <dialog> manages its own focus.
export function bindSheetKeyboard(button: HTMLButtonElement) {
  const panel = button.closest<HTMLElement>('[role="dialog"], .sheet, .device-more-sheet');
  if (!panel || button.closest('dialog')) return;
  panel.setAttribute('aria-modal', 'true');
  const active = document.activeElement;
  const opener = active instanceof HTMLElement && !panel.contains(active) ? active : null;
  let initialFocus: MutationObserver | undefined;
  if (!panel.contains(active)) {
    if (button.disabled) {
      initialFocus = new MutationObserver(() => {
        if (button.disabled) return;
        initialFocus?.disconnect();
        if (document.activeElement === active) button.focus({ preventScroll: true });
      });
      initialFocus.observe(button, { attributes: true, attributeFilter: ['disabled'] });
    } else {
      button.focus({ preventScroll: true });
    }
  }
  const focusable = 'button, input, textarea, select, a[href], [tabindex]';
  const onKey = (event: KeyboardEvent) => {
    if ((event.key !== 'Escape' && event.key !== 'Tab') || event.isComposing || event.defaultPrevented) return;
    const overlays = document.querySelectorAll('dialog[open], .taro__modal, .taro__actionSheet, .weui-picker');
    if (Array.from(overlays).some(el => el.getClientRects().length)) return;
    const panels = Array.from(document.querySelectorAll<HTMLElement>('.mask [role="dialog"]')).filter(el => el.getClientRects().length);
    if (panels.at(-1) !== panel) return;
    if (event.key === 'Escape') {
      event.preventDefault();
      if (!event.repeat) button.click();
    } else {
      const items = Array.from(panel.querySelectorAll<HTMLElement>(focusable))
        .filter(el => el.tabIndex >= 0 && !el.matches(':disabled,[disabled]:not([disabled=false]),[aria-disabled=true]') && el.getClientRects().length);
      const index = items.indexOf(document.activeElement as HTMLElement);
      if (index < 0 || (event.shiftKey ? index === 0 : index === items.length - 1)) {
        event.preventDefault();
        (event.shiftKey ? items.at(-1) : items[0])?.focus();
      }
    }
  };
  // Taro inputs intercept bubbling key events. Handle native keys during capture.
  document.addEventListener('keydown', onKey, true);
  return () => {
    initialFocus?.disconnect();
    document.removeEventListener('keydown', onKey, true);
    if (opener?.isConnected) opener.focus({ preventScroll: true });
  };
}
