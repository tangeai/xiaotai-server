export default definePageConfig({
  navigationBarTitleText: '登录',
  ...(process.env.TARO_ENV === 'weapp' ? { usingComponents: { 'auth-captcha': '../../native/captcha/index' } } : {}),
});
