import { Button as TaroButton } from '@tarojs/components';
import type { ComponentProps, KeyboardEvent } from 'react';

// Keep pointer events in Taro's event system, including inside modal sheets.
export function Button({ children, ...props }: ComponentProps<typeof TaroButton>) {
  const keyboard = {
    role: 'button',
    tabIndex: props.disabled ? -1 : 0,
    'aria-disabled': Boolean(props.disabled),
    onKeyDown(event: KeyboardEvent<HTMLElement>) {
      if (props.disabled || event.repeat || (event.key !== 'Enter' && event.key !== ' ')) return;
      event.preventDefault();
      event.currentTarget.click();
    },
  };
  // React's direct text children use textContent, which removes Stencil's slot markers.
  // A Fragment lets React update the text node without adding a DOM wrapper.
  return <TaroButton {...props} {...keyboard}><>{children}</></TaroButton>;
}
