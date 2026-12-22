const READY_FALLBACK_MS = 1000;
const INVISIBLE_TYPES = ['intellisense', 'bind', 'invisible'];
const POPUP_METHODS = ['popUp', 'popup', 'show'];
const VERIFY_MODE_ERROR = /only be invoked in intellisense/i;

function prefersPopup(widget, ready) {
  let type;
  try {
    if (typeof widget.getCaptchaType === 'function') {
      type = String(widget.getCaptchaType() || '').trim().toLowerCase();
    }
  } catch {
    // Some plugin instances cannot report a type until initialization finishes.
  }
  if (type) return !INVISIBLE_TYPES.includes(type);

  const data = widget.data;
  const serverConfig = data?.config?.__serverConfig__;
  // The plugin can expose a default smart=false before it has initialized.
  if (ready === true || data?.isInit === true || serverConfig != null) {
    const smart = serverConfig?.smart ?? data?.smart ?? data?.configSmart;
    if (smart === true) return false;
    if (smart === false) return true;
  }
  // The cross-plugin handle may expose neither a type nor data before opening a slider.
  return ready === true;
}

function isVerifyModeError(detail) {
  try {
    return VERIFY_MODE_ERROR.test(detail?.message)
      || VERIFY_MODE_ERROR.test(detail?.errMsg)
      || VERIFY_MODE_ERROR.test(String(detail));
  } catch {
    return false;
  }
}

Component({
  properties: { captchaId: String },
  data: { mounted: true, generation: 0 },
  lifetimes: {
    created() {
      this.captcha = {
        generation: 0, ready: false, errored: false, verified: false, remounting: false,
        pendingTrigger: false, active: false, openedMethod: undefined, popupRetried: false,
        timer: undefined,
      };
    },
    detached() {
      clearTimeout(this.captcha.timer);
      this.captcha = undefined;
    },
  },
  observers: {
    captchaId(id) {
      const state = this.captcha;
      if (!state || state.id === id) return;
      const initial = state.id === undefined && !state.active;
      state.id = id;
      if (initial) return;
      this.clearTrigger();
      this.remount();
    },
  },
  methods: {
    verify() {
      const state = this.captcha;
      if (!state) throw new Error('验证控件已卸载');
      if (state.active || state.pendingTrigger) return;
      if (state.errored) {
        state.pendingTrigger = true;
        this.remount();
        return;
      }
      if (state.remounting || state.verified) {
        state.pendingTrigger = true;
        return;
      }
      // Some plugin instances only emit ready after the first verify call.
      this.openWidget();
    },
    show() { this.verify(); },
    cancel() {
      if (!this.captcha) return;
      this.clearTrigger();
      this.remount();
    },
    openWidget(popupOnly = false) {
      const state = this.captcha;
      const widget = this.selectComponent('#verification');
      if (!widget) throw new Error('验证控件尚未就绪');
      if (!popupOnly) state.popupRetried = false;
      let methods = POPUP_METHODS;
      if (!popupOnly) {
        methods = prefersPopup(widget, state.ready) ? [...POPUP_METHODS, 'verify'] : ['verify', ...POPUP_METHODS];
      }
      const generation = state.generation;
      for (const name of methods) {
        const open = widget[name];
        if (typeof open !== 'function') continue;
        const openedMethod = name === 'verify' ? 'verify' : 'popup';
        state.openedMethod = openedMethod;
        state.active = true;
        try {
          open.call(widget);
        } catch {
          // A synchronous plugin callback may already have retried or finished this attempt.
          if (this.captcha !== state || state.generation !== generation
              || !state.active || state.openedMethod !== openedMethod) return;
          state.active = false;
          throw new Error('无法打开验证控件');
        }
        return;
      }
      throw new Error('验证控件尚未就绪');
    },
    clearTrigger() {
      const state = this.captcha;
      clearTimeout(state.timer);
      state.timer = undefined;
      state.pendingTrigger = false;
      state.active = false;
    },
    remount() {
      const state = this.captcha;
      const generation = ++state.generation;
      const isCurrent = () => this.captcha === state && state.generation === generation;
      clearTimeout(state.timer);
      state.ready = false;
      state.errored = false;
      state.verified = false;
      state.remounting = true;
      state.active = false;
      // Leave the plugin callback before removing the instance.
      state.timer = setTimeout(() => {
        if (!isCurrent()) return;
        this.setData({ mounted: false }, () => {
          if (!isCurrent()) return;
          this.setData({ mounted: true, generation }, () => {
            if (!isCurrent()) return;
            state.remounting = false;
            if (!state.pendingTrigger) return;
            if (state.ready) this.flushTrigger();
            else state.timer = setTimeout(() => {
              if (isCurrent()) this.flushTrigger();
            }, READY_FALLBACK_MS);
          });
        });
      }, 0);
    },
    flushTrigger() {
      if (!this.captcha.pendingTrigger || this.captcha.remounting) return;
      this.clearTrigger();
      try {
        this.openWidget();
      } catch (error) {
        this.triggerEvent('error', { errMsg: error.message });
      }
    },
    isCurrentEvent(event) {
      return this.captcha && this.data.mounted && !this.captcha.verified
        && String(event.currentTarget?.dataset?.generation) === String(this.captcha.generation);
    },
    onInit(event) {
      if (this.isCurrentEvent(event)) this.captcha.errored = false;
    },
    onReady(event) {
      if (!this.isCurrentEvent(event)) return;
      this.captcha.ready = true;
      this.captcha.errored = false;
      this.flushTrigger();
      this.triggerEvent('ready', event.detail);
    },
    onError(event) {
      if (!this.isCurrentEvent(event)) return;
      const state = this.captcha;
      const wasActive = state.active;
      const detail = event.detail;
      if (wasActive && state.openedMethod === 'verify' && !state.popupRetried && isVerifyModeError(detail)) {
        state.popupRetried = true;
        state.active = false;
        try {
          this.openWidget(true);
          return;
        } catch {
          // Report the plugin error when no popup method can open the challenge.
        }
      }
      if (!wasActive) state.errored = true;
      if (state.remounting) state.pendingTrigger = false;
      else this.clearTrigger();
      if (wasActive) this.remount();
      this.triggerEvent('error', detail);
    },
    onClose(event) {
      if (!this.isCurrentEvent(event)) return;
      const wasActive = this.captcha.active;
      if (this.captcha.remounting) this.captcha.pendingTrigger = false;
      else this.clearTrigger();
      if (wasActive) this.remount();
      this.triggerEvent('close', event.detail);
    },
    onVerify(event) {
      if (!this.isCurrentEvent(event) || !this.captcha.active) return;
      const [error, value] = Array.isArray(event.detail) ? event.detail : [];
      const token = typeof value === 'string' ? value : value?.validate;
      const success = !error && typeof token === 'string' && Boolean(token.trim());
      if (success) {
        this.captcha.verified = true;
        this.captcha.active = false;
      }
      const state = this.captcha;
      const generation = state.generation;
      this.triggerEvent('verify', event.detail);
      if (success && this.captcha === state && state.generation === generation) this.remount();
    },
  },
});
