export default definePageConfig({
  navigationBarTitleText: '分享设备',
  ...(process.env.TARO_ENV === 'weapp' ? { usingComponents: { 'corner-close': '../../native/corner-close/index' } } : {}),
});
