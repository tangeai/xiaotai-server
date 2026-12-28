import { bindPage } from '../../domain/device-bind';
import { activeScannedShare, peekPendingBind } from '../../platform/share-scan';
import { sharePage } from '../../domain/device-sharing';
import { afterBrowserLogin, browserAuthQuery } from '../../platform/console-session';
import { pageLanguage, translateAuth as translate, useAuthLanguage } from '../../platform/auth-language';
import { codeCooldown, passAuthAccount, startCodeCooldown, takeAuthAccount } from '../../platform/auth-session';
import { isEnglish } from '../../domain/language';
import Taro, { useLoad } from '@tarojs/taro';
import { Button } from '../../platform/button';
import { Checkbox, Image, Input, Text, View } from '@tarojs/components';
import { useEffect, useRef, useState } from 'react';
import { Notice } from '../../components/ui';
import { ApiError, errorText, request, signIn, signOut, hasSuccessfulLogin, rememberedAccount, token } from '../../services/api';
import { Captcha, type CaptchaConfig, type CaptchaHandle } from '../../platform/captcha';
import eye from '../../assets/auth/eye.png';
import eyeOff from '../../assets/auth/eye-off.png';
import brandRobot from '../../generated/auth-logo.json';

type Mode = 'login' | 'register' | 'reset';
type RegistrationStep = 'account' | 'code' | 'password';
type Action = 'send' | 'verify' | 'submit';
type AuthInput = 'identifier' | 'code' | 'password';
const mainlandPhoneHint = '请输入中国大陆手机号，其他地区请使用邮箱';
const emailRequired = '请输入有效的邮箱地址';

function looksLikePhone(input: string) {
  return /^[+\d][\d\s()+.-]*$/.test(input.normalize('NFKC').trim());
}

function normalizeMainlandPhone(input: string) {
  const local = input.normalize('NFKC').replace(/[\s-]/g, '').replace(/^(\+86|0086|86)/, '');
  return /^1[3-9][0-9]{9}$/.test(local) ? '+86' + local : '';
}

export default function Login() {
  return <AuthPage />;
}

export function AuthPage({ initialMode }: { initialMode?: Mode } = {}) {
  const notification = useRef('');
  const pendingBind = useRef(false);
  const pendingShare = useRef(false);
  const [mode, setMode] = useState<Mode>(() => initialMode ?? (process.env.TARO_ENV !== 'h5' && !hasSuccessfulLogin() ? 'register' : 'login'));
  const [step, setStep] = useState<RegistrationStep>('account');
  const [registrationToken, setRegistrationToken] = useState('');
  const [identifier, setIdentifier] = useState('');
  const [destination, setDestination] = useState('');
  const [password, setPassword] = useState(''), [confirm, setConfirm] = useState(''), [code, setCode] = useState('');
  const [consent, setConsent] = useState(false), [visible, setVisible] = useState(false), [busy, setBusy] = useState(false);
  const [, tickCooldown] = useState(0);
  const [error, setError] = useState(''), [notice, setNotice] = useState(''), [config, setConfig] = useState<CaptchaConfig>();
  const [accountMissing, setAccountMissing] = useState(false);
  const [configLoading, setConfigLoading] = useState(true), [configError, setConfigError] = useState('');
  const [focusRequest, setFocusRequest] = useState<{ input: AuthInput } | null>({ input: 'identifier' });
  const captcha = useRef<CaptchaHandle>(null), alive = useRef(true), lock = useRef(false), configPending = useRef(false);
  const phoneRegistration = useRef<{ cancelled: boolean } | null>(null);
  const language = useAuthLanguage(next => {
    if (mode !== 'register' || !isEnglish(next)) return;
    if (!phoneRegistration.current && !looksLikePhone(destination || identifier)) return;
    if (phoneRegistration.current) phoneRegistration.current.cancelled = true;
    startRegistration();
    setIdentifier('');
    setError(translate(emailRequired, next));
  });
  const english = isEnglish(language);
  const tr = (copy: string) => translate(copy, language);
  useEffect(() => {
    if (process.env.TARO_ENV === 'h5') return;
    if (mode !== 'reset' && token()) return;
    const route = Taro.getCurrentPages().at(-1)?.route;
    if (route && !['pages/login/index', 'pages/register/index', 'pages/forgot-password/index'].includes(route)) return;
    void Taro.setNavigationBarTitle({ title: mode === 'reset' ? tr('找回密码') : tr('登录 / 注册') });
  }, [mode, language]);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);
  useEffect(() => {
    if (process.env.TARO_ENV !== 'h5' || !focusRequest || busy) return;
    const frame = requestAnimationFrame(() => {
      document.querySelector<HTMLInputElement>(`.auth-fields input[name="${focusRequest.input}"]`)?.focus({ preventScroll: true });
      setFocusRequest(current => current === focusRequest ? null : current);
    });
    return () => cancelAnimationFrame(frame);
  }, [focusRequest, busy]);
  async function loadConfig() {
    if (configPending.current) return;
    configPending.current = true; setConfigLoading(true); setConfigError('');
    try {
      const result = await request<CaptchaConfig>('/v1/config/captcha');
      if (!result || typeof result.enabled !== 'boolean') throw new ApiError(-1, '验证配置返回异常，请重新加载');
      if (alive.current) setConfig(result);
    }
    catch (e) { if (alive.current) setConfigError(tr(errorText(e))); }
    finally { configPending.current = false; if (alive.current) setConfigLoading(false); }
  }
  useLoad(options => {
    if (options.notification && /^[0-9a-f-]{36}$/.test(options.notification)) notification.current = options.notification;
    pendingShare.current = process.env.TARO_ENV === 'weapp' && activeScannedShare() &&
      (String(options.device_share) === '1' || initialMode === 'reset');
    pendingBind.current = process.env.TARO_ENV === 'weapp' && Boolean(peekPendingBind()) &&
      (options.device_bind === '1' || initialMode === 'reset' || initialMode === 'register');
    const nextMode = initialMode === 'reset' || options.mode === 'reset' ? 'reset'
      : options.tab === 'login' ? 'login'
      : options.tab === 'register' || initialMode === 'register' ? 'register'
      : pendingShare.current || pendingBind.current ? 'login' : mode;
    if (nextMode !== 'reset' && token()) {
      if (process.env.TARO_ENV === 'h5') location.replace(afterBrowserLogin());
      else void completeWeappAuth(true);
      return;
    }
    setMode(nextMode);

    const passedAccount = takeAuthAccount(nextMode);
    if (passedAccount !== undefined) {
      setIdentifier(passedAccount);
    } else if (nextMode !== 'register') {
      const lastAccount = rememberedAccount();
      if (options.channel !== 'phone' || /^1[3-9]\d{9}$/.test(lastAccount)) setIdentifier(lastAccount);
    }
    if (options.expired) setNotice(tr("登录状态已过期，请重新登录"));
    void loadConfig();
  });

  async function completeWeappAuth(alreadySignedIn = false) {
    if (pendingShare.current && activeScannedShare()) return returnToShare();
    if (pendingBind.current && peekPendingBind()) return returnToBind();
    if (alreadySignedIn) return Taro.switchTab({ url: '/pages/devices/index' });
    return Taro.reLaunch({ url: notification.current ? '/pages/notifications/index?ref=' + encodeURIComponent(notification.current) : '/pages/devices/index' });
  }

  async function returnToBind() {
    const pages = Taro.getCurrentPages();
    if (pages[pages.length - 2]?.route === bindPage.slice(1)) await Taro.navigateBack();
    else await Taro.reLaunch({ url: bindPage });
  }

  async function returnToShare() {
    const pages = Taro.getCurrentPages();
    if (pages[pages.length - 2]?.route === 'pages/device-share/index') await Taro.navigateBack();
    else await Taro.redirectTo({ url: sharePage });
  }

  const registration = mode === 'register';
  const login = mode === 'login';
  const accountStage = registration && step === 'account';
  const codeStage = registration && step === 'code';
  const passwordStage = registration && step === 'password';
  const sms = looksLikePhone(destination || identifier);
  const target = sms ? normalizeMainlandPhone(destination || identifier) : (destination || identifier).trim().toLowerCase();
  const wait = codeCooldown(target);
  useEffect(() => {
    if (!wait) return;
    const timer = setTimeout(() => tickCooldown(n => n + 1), 1000);
    return () => clearTimeout(timer);
  });
  const primaryAction = accountStage ? 'send' : codeStage ? 'verify' : 'submit';
  const primaryLabel = login ? '登录' : mode === 'reset' ? '重置密码' : accountStage ? '发送验证码' : codeStage ? '验证并继续' : '注册并登录';
  const emailOnly = registration && english;
  const accountLabel = emailOnly ? '邮箱' : '账号';
  const accountHint = emailOnly ? '请输入邮箱地址' : login && english ? '请输入账号' : mode === 'reset' ? '请输入邮箱或手机号' : '邮箱或手机号';
  const maskedDestination = sms
    ? destination.slice(3, 6) + '****' + destination.slice(-4)
    : destination.replace(/^(.).*?(@.*)$/u, '$1***$2');

  function startRegistration() {
    setStep('account');
    setDestination('');
    setRegistrationToken('');
    setPassword('');
    setConfirm('');
    setCode('');
    setVisible(false);
    setError('');
    setAccountMissing(false);
    setNotice('');
    setFocusRequest({ input: 'identifier' });
  }

  function nativeFocus(input: AuthInput) {
    if (process.env.TARO_ENV === 'h5') return {};
    return {
      focus: !busy && focusRequest?.input === input,
      onBlur: () => setFocusRequest(current => current === focusRequest && current?.input === input ? null : current),
    };
  }

  function switchAuth(next: 'login' | 'register', account?: string) {
    if (lock.current || mode === next) return;
    startRegistration();
    setIdentifier(account ?? (next === 'login' ? rememberedAccount() : ''));
    setConsent(false);
    setMode(next);
  }

  function navigate(next: Mode, account?: string) {
    if (lock.current) return;
    if (account) passAuthAccount(next, account);
    const page = next === 'reset' ? 'forgot-password' : next;
    let query = notification.current && next !== 'reset' ? '?notification=' + encodeURIComponent(notification.current) : '';
    const marker = pendingBind.current ? 'device_bind=1' : pendingShare.current ? 'device_share=1' : '';
    if (marker) query += (query ? '&' : '?') + marker;
    if (process.env.TARO_ENV === 'h5') {
      location.assign('/' + page + browserAuthQuery(query));
    } else if (next === 'login') {
      const pages = Taro.getCurrentPages();
      if ((pendingShare.current || pendingBind.current) && pages[pages.length - 2]?.route === 'pages/login/index') void Taro.navigateBack();
      else void Taro.reLaunch({ url: '/pages/login/index?tab=login' + (query ? '&' + query.slice(1) : '') });
    } else {
      void Taro.navigateTo({ url: '/pages/' + page + '/index' + query });
    }
  }

  async function submit(action: Action = primaryAction) {
    if (lock.current) return;
    const submitted = { identifier, password, confirm, code };
    if (process.env.TARO_ENV === 'h5') {
      // Password managers may fill native inputs without firing an input event.
      for (const key of ['identifier', 'password', 'confirm', 'code'] as const) {
        const input = document.querySelector<HTMLInputElement>('.auth-page input[name="' + key + '"]');
        if (input) submitted[key] = input.value;
      }
    }
    setError(''); setNotice(''); setAccountMissing(false);
    const entered = (destination || submitted.identifier).trim();
    const phoneAccount = looksLikePhone(entered);
    const requestLanguage = pageLanguage();
    if (registration && isEnglish(requestLanguage) && phoneAccount) {
      setError(translate(emailRequired, requestLanguage));
      return;
    }
    if (mode !== 'reset' && !consent) { setError(tr("请先阅读并同意用户协议和隐私政策")); return; }

    const account = phoneAccount ? normalizeMainlandPhone(entered) : entered.toLowerCase();
    if (phoneAccount && !account) { setError(tr(login && english ? '请输入有效的账号' : mainlandPhoneHint)); return; }
    if (!phoneAccount && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(account)) {
      setError(tr(emailOnly ? emailRequired : login && english ? '请输入有效的账号' : '请输入有效的邮箱或中国大陆手机号')); return;
    }
    if (action === 'send' && codeCooldown(account)) return;
    if ((action === 'verify' || mode === 'reset' && action === 'submit') && !/^\d{6}$/.test(submitted.code)) {
      setError(tr(phoneAccount ? '请输入 6 位短信验证码' : '请输入 6 位邮箱验证码')); return;
    }
    if (action === 'submit') {
      if (!submitted.password) { setError(tr('请输入密码')); return; }
      if (!login && [...submitted.password].length < 6) { setError(tr('密码至少 6 位')); return; }
      if (!login && submitted.password !== submitted.confirm) { setError(tr('两次密码不一致')); return; }
    }

    lock.current = true; setBusy(true);
    const attempt = registration && phoneAccount ? { cancelled: false } : null;
    phoneRegistration.current = attempt;
    const isCurrent = () => alive.current && !(attempt && (attempt.cancelled || isEnglish(pageLanguage())));
    const headers = mode !== 'reset' ? { 'Accept-Language': requestLanguage } : undefined;
    try {
      const needsCaptcha = action === 'send' || login;
      if (needsCaptcha && (!config || !captcha.current)) throw new ApiError(-1, '验证配置尚未就绪，请重新加载');
      const proof = needsCaptcha ? await captcha.current!.verify() : undefined;
      if (!isCurrent()) return;
      const identity = phoneAccount ? { phone: account } : { email: account };
      const payload = { ...identity, ...(proof ? { captcha: proof } : {}) };
      const base = phoneAccount ? '/v1/user/phone' : '/v1/user';
      if (action === 'send') {
        await request(base + (mode === 'reset' ? '/password-reset/send-code' : '/send-code'), 'POST', payload, headers);
        if (!isCurrent()) return;
        setIdentifier(phoneAccount ? account.slice(3) : account);
        startCodeCooldown(account);
        setCode('');
        if (registration) {
          setDestination(account);
          setStep('code');
        }
        setFocusRequest({ input: 'code' });
        setNotice(tr(phoneAccount ? '验证码请求已受理，请留意短信'
          : mode === 'reset' ? '验证码请求已受理，请留意邮箱' : '验证码已发送，请查看邮箱'));
      } else if (action === 'verify') {
        const result = await request<{ registration_token: string }>(base + '/register/verify-code', 'POST', { ...identity, code: submitted.code }, headers);
        if (!isCurrent()) return;
        if (typeof result?.registration_token !== 'string' || !result.registration_token) throw new ApiError(-1, tr('验证响应异常，请重新获取验证码'));
        setRegistrationToken(result.registration_token);
        setCode('');
        setStep('password');
        setFocusRequest({ input: 'password' });
      } else {
        const path = base + (login ? '/login' : mode === 'reset' ? '/password-reset' : '/register');
        const credential = registration ? { registration_token: registrationToken } : login ? {} : { code: submitted.code };
        const result = await request<{ token: string }>(path, 'POST', { ...payload, ...credential, password: submitted.password }, headers);
        if (!isCurrent()) return;
        if (mode === 'reset') {
          signOut();
          setIdentifier(phoneAccount ? account.slice(3) : account); setMode('login'); setPassword(''); setConfirm(''); setCode('');
          setFocusRequest({ input: 'identifier' });
          setConsent(false); setVisible(false);
          if (process.env.TARO_ENV === 'h5') history.replaceState(history.state, '', '/login' + browserAuthQuery());
          setNotice(tr("密码已重置，请使用新密码登录"));
        } else {
          if (!result?.token) throw new ApiError(-1, '登录响应异常，请重试');
          signIn(result.token, phoneAccount ? account.slice(3) : account);
          if (process.env.TARO_ENV === 'h5') {
            location.replace(notification.current ? '/notifications?ref=' + encodeURIComponent(notification.current) : afterBrowserLogin());
            return;
          }
          await completeWeappAuth();
        }
      }
    } catch (e) {
      if (isCurrent()) {
        if (registration && e instanceof ApiError && e.code === 4090) {
          startRegistration();
          setError(tr('该帐号已注册，请直接登录'));
        } else if (mode === 'reset' && e instanceof ApiError && e.code === 4092) {
          setAccountMissing(true);
          setCode('');
          setError(tr('该帐号尚未注册，请先注册'));
        } else if (action === 'send' && e instanceof ApiError && e.code === 429) {
          if (!codeCooldown(account)) startCodeCooldown(account);
          setError(tr(errorText(e)));
        } else if (passwordStage && e instanceof ApiError && e.code === 40013) {
          startRegistration();
          setError(tr('注册验证已失效，请重新获取验证码'));
        } else if (e instanceof ApiError && e.code === 40015) {
          setError(tr(emailRequired));
        } else if (login && isEnglish(pageLanguage()) && e instanceof ApiError && e.code === 40014) {
          setError(tr('请输入有效的账号'));
        } else if (login && isEnglish(pageLanguage()) && e instanceof ApiError && e.code === 503) {
          setError(tr('服务暂时不可用，请稍后重试'));
        } else {
          setError(tr(errorText(e)));
        }
      }
    } finally { phoneRegistration.current = null; lock.current = false; if (alive.current) setBusy(false); }
  }
  useEffect(() => {
    if (process.env.TARO_ENV !== 'h5') return;
    const onEnter = (event: KeyboardEvent) => {
      if (event.key !== 'Enter' || event.repeat || event.isComposing || !config || busy) return;
      if (!(event.target instanceof HTMLInputElement) || !event.target.closest('.auth-fields')) return;
      event.preventDefault();
      void submit();
    };
    document.addEventListener('keydown', onEnter, true);
    return () => document.removeEventListener('keydown', onEnter, true);
  });
  const showIdentifier = login || !registration || accountStage;
  const showCode = mode === 'reset' || codeStage;
  const showPassword = !registration || passwordStage;
  const showConsent = login || accountStage;
  const heading = mode === 'reset' ? '找回密码' : codeStage ? '验证账号' : passwordStage ? '设置密码' : '';

  return <View className={'page auth-page auth-' + mode}>
    {process.env.TARO_ENV !== 'h5' && <View className='auth-brand'>
      <Image className='auth-brand-robot' src={brandRobot} mode='aspectFit' ariaLabel={tr('小钛机器人')} />
      <View>
        <Text className='auth-brand-name'>{tr('小钛')}</Text>
        <Text className='auth-tagline'>{tr('连接设备，随时相伴')}</Text>
      </View>
    </View>}
    <View className='auth-panel'>
      {mode !== 'reset' && <View className='auth-tabs'>
        <Button className={'auth-tab' + (login ? ' is-active' : '')} aria-pressed={login} disabled={busy}
          onClick={() => switchAuth('login')}>{tr('登录')}<View className='auth-tab-line' /></Button>
        <Button className={'auth-tab' + (registration ? ' is-active' : '')} aria-pressed={registration} disabled={busy}
          onClick={() => switchAuth('register')}>{tr('注册')}<View className='auth-tab-line' /></Button>
      </View>}
      {heading && <View className='auth-heading'><Text>{tr(heading)}</Text></View>}
      {codeStage && <View className='auth-registration-detail'>
        <Text className='auth-destination'>{maskedDestination}</Text>
      </View>}
      <View className='auth-fields'>
        {showIdentifier && <View className='auth-field'>
          <Text className='auth-label'>{tr(accountLabel)}</Text>
          <Input key='identifier' className='auth-input' name='identifier' {...nativeFocus('identifier')} nativeProps={{ autoComplete: 'username', 'aria-label': tr(accountLabel) }}
            value={identifier} disabled={busy} maxlength={254} placeholder={tr(accountHint)} placeholderClass='auth-placeholder'
            onInput={e => {
              setIdentifier(e.detail.value);
              if (accountMissing) { setAccountMissing(false); setError(''); }
            }} />
        </View>}
        {showCode && <View className='auth-field'>
          <Text className='auth-label'>{tr('验证码')}</Text>
          <Input key='code' className='auth-input' name='code' {...nativeFocus('code')} nativeProps={{ autoComplete: 'one-time-code', inputMode: 'numeric', 'aria-label': tr('验证码') }}
            value={code} type={process.env.TARO_ENV === 'h5' ? 'text' : 'number'} maxlength={6} disabled={busy}
            placeholder={tr('6 位数字')} placeholderClass='auth-placeholder'
            onInput={e => setCode(e.detail.value.normalize('NFKC').replace(/\D/g, '').slice(0, 6))} />
          <Button className='auth-inline-button' disabled={busy || wait > 0 || !config} onClick={() => void submit('send')}>{wait ? tr('稍后重发') + ' ' + wait + 's' : tr(codeStage ? '重新发送' : '获取验证码')}</Button>
        </View>}
        {showPassword && <View className='auth-field auth-password-field'>
          <Text className='auth-label'>{tr('密码')}</Text>
          <Input key='password' className='auth-input' name='password' {...nativeFocus('password')} nativeProps={{ autoComplete: login ? 'current-password' : 'new-password', 'aria-label': tr('密码') }}
            value={password} password={!visible} maxlength={-1} disabled={busy} placeholder={tr(login ? '请输入密码' : '至少 6 位密码')}
            placeholderClass='auth-placeholder' onInput={e => setPassword(e.detail.value)} />
          <Button className='auth-inline-button auth-visibility' ariaLabel={tr(visible ? '隐藏密码' : '显示密码')} disabled={busy} onClick={() => setVisible(value => !value)}>
            <Image className='auth-eye' src={visible ? eye : eyeOff} mode='aspectFit' />
          </Button>
        </View>}
        {showPassword && !login && <View className='auth-field'>
          <Text className='auth-label'>{tr('确认密码')}</Text>
          <Input key='confirm' className='auth-input' name='confirm' nativeProps={{ autoComplete: 'new-password', 'aria-label': tr('确认密码') }}
            value={confirm} password={!visible} maxlength={-1} disabled={busy} placeholder={tr('再次输入密码')}
            placeholderClass='auth-placeholder' onInput={e => setConfirm(e.detail.value)} />
        </View>}
      </View>
      {config && <Captcha ref={captcha} config={config} />}
      <View className='auth-feedback'>
        <Notice error>{configError || error}</Notice><Notice>{notice}</Notice>
        {!config && !configLoading && configError && <Button className='auth-retry' disabled={busy} onClick={() => void loadConfig()}>{tr('重新加载验证配置')}</Button>}
      </View>
      {showConsent && <View className='auth-consent'>
        <Checkbox className='auth-checkbox' value='agree' checked={consent} disabled={busy} color='#07c160' onClick={() => { if (!busy) setConsent(value => !value); }} />
        <Text className='auth-consent-copy'>
          <Text onClick={() => { if (!busy) setConsent(value => !value); }}>{tr('我已阅读并同意')}</Text>
          <Text className='auth-link' onClick={() => void Taro.navigateTo({ url: '/pages/legal/index?kind=terms' })}>{tr('《用户协议》')}</Text>
          {tr('和')}<Text className='auth-link' onClick={() => void Taro.navigateTo({ url: '/pages/legal/index?kind=privacy' })}>{tr('《隐私政策》')}</Text>
        </Text>
      </View>}
      <Button className='auth-submit' loading={busy || configLoading} disabled={busy || !config || configLoading || (accountStage && wait > 0)} onClick={() => void submit()}>
        {configLoading ? tr('正在加载验证…') : busy ? tr('处理中') : !config ? tr('验证配置未就绪') : accountStage && wait ? tr('稍后重发') + ' ' + wait + 's' : tr(primaryLabel)}
      </Button>
      <View className='auth-footer'>
        {login ?
          <>
            <Button className='auth-link auth-footer-button' disabled={busy} onClick={() => navigate('reset', identifier)}>{tr('忘记密码？')}</Button>
            <Button className='auth-link auth-footer-button' disabled={busy} onClick={() => switchAuth('register', identifier)}>{tr('去注册')}</Button>
          </>
          : accountStage ? <>
            <Text className='auth-footer-copy'>{tr('已有账号？')}</Text>
            <Button className='auth-link auth-footer-button' disabled={busy} onClick={() => switchAuth('login', identifier)}>{tr('去登录')}</Button>
          </> : registration
          ? <Button className='auth-link auth-footer-button' disabled={busy} onClick={startRegistration}>{tr('更换账号')}</Button>
          : <Button className='auth-link auth-footer-button' disabled={busy} onClick={() => {
            if (mode === 'reset' && token()) {
              if (process.env.TARO_ENV === 'h5') location.replace('/devices');
              else void Taro.switchTab({ url: '/pages/devices/index' });
            } else navigate('login');
          }}>{tr(mode === 'reset' && token() ? '返回设备列表' : '返回登录')}</Button>}
        {accountMissing && <Button className='auth-link auth-footer-button' disabled={busy} onClick={() => navigate('register', identifier)}>{tr('去注册')}</Button>}
      </View>
    </View>
  </View>;
}
