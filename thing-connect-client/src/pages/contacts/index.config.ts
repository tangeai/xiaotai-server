export default definePageConfig({ navigationBarTitleText: '联系人', enablePullDownRefresh: true, backgroundTextStyle: 'dark',
  ...(process.env.TARO_ENV === 'weapp' ? { usingComponents: { 'corner-close': '../../native/corner-close/index' } } : {}),
});
