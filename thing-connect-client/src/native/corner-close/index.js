Component({
  options: { virtualHost: true },
  properties: { label: String, disabled: Boolean },
  methods: {
    dismiss() { if (!this.data.disabled) this.triggerEvent('dismiss'); },
  },
});
