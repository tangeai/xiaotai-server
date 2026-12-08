export function isEnglish(language: string): boolean {
  return /^en(?:-[a-z0-9]{1,8})*$/i.test(language);
}
