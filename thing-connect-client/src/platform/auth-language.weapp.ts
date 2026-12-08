import Taro, { useDidShow } from '@tarojs/taro';
import { useState } from 'react';
import { isEnglish } from '../domain/language';
import userMessages from '../../../thing-connect/user-server/user-i18n.json';
import messages from './console-en.json';

const englishMessages: Record<string, string> = { ...userMessages, ...messages };
export const pageLanguage = () => Taro.getAppBaseInfo?.().language?.replace(/_/g, '-') || 'zh-CN';
export const translateAuth = (copy: string, language?: string): string =>
  language && isEnglish(language) ? englishMessages[copy] ?? copy : copy;

export function useAuthLanguage(onChange: (language: string) => void) {
  const [language, setLanguage] = useState(pageLanguage);
  useDidShow(() => {
    const current = pageLanguage();
    onChange(current);
    setLanguage(current);
  });
  return language;
}
