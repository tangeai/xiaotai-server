export default definePageConfig({
  navigationBarTitleText: '找回密码',
  ...(process.env.TARO_ENV === 'weapp' ? { usingComponents: { 'auth-captcha': '../../native/captcha/index' } } : {}),
});
