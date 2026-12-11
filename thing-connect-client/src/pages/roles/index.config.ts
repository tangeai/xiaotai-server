export default definePageConfig({
  navigationBarTitleText: 'AI 角色',
  ...(process.env.TARO_ENV === 'weapp' ? { usingComponents: { 'corner-close': '../../native/corner-close/index' } } : {}),
});
