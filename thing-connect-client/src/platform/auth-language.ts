import { useEffect, useRef } from 'react';
import { pageLanguage, tr, usePageLanguage } from './translate';

export { pageLanguage };
export const translateAuth = (copy: string, _language?: string) => tr(copy);

export function useAuthLanguage(onChange: (language: string) => void) {
  const callback = useRef(onChange);
  callback.current = onChange;
  useEffect(() => window.WebI18n?.onChange(() => callback.current(pageLanguage())), []);
  return usePageLanguage();
}
