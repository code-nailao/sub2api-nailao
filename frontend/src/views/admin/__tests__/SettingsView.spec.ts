import { beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h } from "vue";
import { routeLocationKey, START_LOCATION } from "vue-router";
import { flushPromises, mount, RouterLinkStub } from "@vue/test-utils";

import enCommon from "@/i18n/locales/en/common";
import enSettings from "@/i18n/locales/en/admin/settings";
import zhCommon from "@/i18n/locales/zh/common";
import zhSettings from "@/i18n/locales/zh/admin/settings";
import SettingsView from "../SettingsView.vue";

const {
  getEmailTemplates,
  getBackupSchedule,
  listAffiliateUsers,
  verifyTotp,
  getOpenCodeGoUsageSettings,
  getSettings,
  updateSettings,
  getWebSearchEmulationConfig,
  updateWebSearchEmulationConfig,
  getAdminApiKey,
  getOverloadCooldownSettings,
  getRateLimit429CooldownSettings,
  updateRateLimit429CooldownSettings,
  getPanelRateLimitSettings,
  updatePanelRateLimitSettings,
  getStreamTimeoutSettings,
  getRectifierSettings,
  getBetaPolicySettings,
  getUpstreamBillingProbeSettings,
  updateUpstreamBillingProbeSettings,
  getOllamaCloudUsageSettings,
  updateOllamaCloudUsageSettings,
  getGroups,
  listProxies,
  getProviders,
  updateProvider,
  createProvider,
  deleteProvider,
  fetchPublicSettings,
  adminSettingsFetch,
  showError,
  showSuccess,
} = vi.hoisted(() => ({
  getEmailTemplates: vi.fn().mockResolvedValue({ events: [], locales: [] }),
  getBackupSchedule: vi.fn().mockResolvedValue({ enabled: false }),
  listAffiliateUsers: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  verifyTotp: vi.fn(),
  getOpenCodeGoUsageSettings: vi.fn().mockResolvedValue({
    enabled: false, interval_minutes: 15, debounce_minutes: 1,
  }),
  getSettings: vi.fn(),
  updateSettings: vi.fn(),
  getWebSearchEmulationConfig: vi.fn(),
  updateWebSearchEmulationConfig: vi.fn(),
  getAdminApiKey: vi.fn(),
  getOverloadCooldownSettings: vi.fn(),
  getRateLimit429CooldownSettings: vi.fn(),
  updateRateLimit429CooldownSettings: vi.fn(),
  getPanelRateLimitSettings: vi.fn().mockResolvedValue({
    enabled: true,
    user_rpm: 240,
    heavy_rpm: 60,
    exempt_admin: true,
    public_ip_rpm: 300,
  }),
  updatePanelRateLimitSettings: vi.fn().mockImplementation(async (payload) => payload),
  getStreamTimeoutSettings: vi.fn(),
  getRectifierSettings: vi.fn(),
  getBetaPolicySettings: vi.fn(),
  getUpstreamBillingProbeSettings: vi.fn().mockResolvedValue({
    enabled: true,
    interval_minutes: 30,
  }),
  updateUpstreamBillingProbeSettings: vi.fn().mockImplementation(async (payload) => payload),
  getOllamaCloudUsageSettings: vi.fn().mockResolvedValue({
    enabled: false,
    interval_minutes: 60,
    debounce_minutes: 1,
  }),
  updateOllamaCloudUsageSettings: vi.fn().mockImplementation(async (payload) => payload),
  getGroups: vi.fn(),
  listProxies: vi.fn(),
  getProviders: vi.fn(),
  updateProvider: vi.fn(),
  createProvider: vi.fn(),
  deleteProvider: vi.fn(),
  fetchPublicSettings: vi.fn(),
  adminSettingsFetch: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}));

const localeRef = vi.hoisted(() => ({ value: "zh-CN" }));

vi.mock("@/api", () => ({
  totpAPI: { stepUp: verifyTotp },
  adminAPI: {
    backup: {
      getSchedule: getBackupSchedule,
      getS3Config: vi.fn().mockResolvedValue({}),
      getImageStorageConfig: vi.fn().mockResolvedValue({ config: {} }),
      listBackups: vi.fn().mockResolvedValue({ items: [] }),
    },
    settings: {
      getEmailTemplates,
      getSettings,
      updateSettings,
      getWebSearchEmulationConfig,
      updateWebSearchEmulationConfig,
      getAdminApiKey,
      getOverloadCooldownSettings,
      getRateLimit429CooldownSettings,
      updateRateLimit429CooldownSettings,
      getPanelRateLimitSettings,
      updatePanelRateLimitSettings,
      getStreamTimeoutSettings,
      getRectifierSettings,
      getBetaPolicySettings,
      getRegistrationEmailBlacklist: vi.fn().mockResolvedValue({ emails: [], max: 20000 }),
    },
    accounts: {
      getUpstreamBillingProbeSettings,
      updateUpstreamBillingProbeSettings,
      getOllamaCloudUsageSettings,
      updateOllamaCloudUsageSettings,
      getOpenCodeGoUsageSettings,
    },
    groups: {
      getAll: getGroups,
    },
    proxies: {
      list: listProxies,
    },
    payment: {
      getProviders,
      updateProvider,
      createProvider,
      deleteProvider,
    },
  },
}));

vi.mock("@/stores", () => ({
  useAuthStore: () => ({ isSimpleMode: false }),
  useAppStore: () => ({
    showError,
    showSuccess,
    showWarning: vi.fn(),
    showInfo: vi.fn(),
    fetchPublicSettings,
  }),
}));

vi.mock("@/stores/adminSettings", () => ({
  useAdminSettingsStore: () => ({
    fetch: adminSettingsFetch,
    setAdminSidebarOrderLocal: vi.fn(),
  }),
}));

vi.mock("@/api/admin/affiliates", () => {
  const affiliatesAPI = { listUsers: listAffiliateUsers };
  return { affiliatesAPI, default: affiliatesAPI };
});

vi.mock("@/composables/useClipboard", () => ({
  useClipboard: () => ({
    copyToClipboard: vi.fn(),
  }),
}));

// The policy editor owns its API and has focused component coverage.
vi.mock("@/features/sources/payment-policy/RechargeMethodPolicySettings.vue", () => ({
  default: { template: "<div />" },
}));

vi.mock("@/utils/apiError", () => ({
  extractApiErrorMessage: () => "error",
  extractI18nErrorMessage: () => "error",
}));

vi.mock("vue-i18n", async () => {
  const actual = await vi.importActual<typeof import("vue-i18n")>("vue-i18n");
  const translations: Record<string, string> = {
    "admin.settings.wechatConnect.title": "微信登录",
    "admin.settings.wechatConnect.description": "用于微信开放平台或公众号/小程序的第三方登录配置。",
    "admin.settings.wechatConnect.enabledLabel": "启用微信登录",
    "admin.settings.wechatConnect.enabledHint": "开启后可使用微信第三方登录回调与授权配置。",
    "admin.settings.wechatConnect.appIdLabel": "AppID",
    "admin.settings.wechatConnect.appIdPlaceholder": "微信开放平台 AppID",
    "admin.settings.wechatConnect.appSecretLabel": "AppSecret",
    "admin.settings.wechatConnect.appSecretConfiguredPlaceholder": "密钥已配置，留空以保留当前值。",
    "admin.settings.wechatConnect.appSecretPlaceholder": "微信开放平台 AppSecret",
    "admin.settings.wechatConnect.appSecretConfiguredHint": "密钥已配置，留空以保留当前值。",
    "admin.settings.wechatConnect.appSecretHint": "填写后会覆盖当前微信密钥。",
    "admin.settings.wechatConnect.modeLabel": "模式",
    "admin.settings.wechatConnect.openModeLabel": "非微信环境使用开放平台",
    "admin.settings.wechatConnect.openModeHint": "浏览器不在微信内时，自动走开放平台扫码授权。",
    "admin.settings.wechatConnect.mpModeLabel": "微信环境使用公众号",
    "admin.settings.wechatConnect.mpModeHint": "浏览器在微信内时，自动走公众号授权。",
    "admin.settings.wechatConnect.redirectUrlLabel": "回调地址",
    "admin.settings.wechatConnect.redirectUrlPlaceholder": "https://your-site.com/api/v1/auth/oauth/wechat/callback",
    "admin.settings.wechatConnect.generateAndCopy": "使用当前站点生成并复制",
    "admin.settings.wechatConnect.redirectUrlSetAndCopied": "已使用当前站点生成回调地址并复制到剪贴板",
    "admin.settings.wechatConnect.frontendRedirectUrlLabel": "前端回调地址",
    "admin.settings.wechatConnect.frontendRedirectUrlPlaceholder": "/auth/wechat/callback",
    "admin.settings.wechatConnect.frontendRedirectUrlHint": "通常用于前端路由回调地址，需与后端配置保持一致。",
    "admin.settings.authSourceDefaults.title": "认证来源默认值",
    "admin.settings.authSourceDefaults.description": "按注册来源配置新用户默认余额、并发、订阅与授权策略。",
    "admin.settings.authSourceDefaults.requireEmailLabel": "第三方注册强制补充邮箱",
    "admin.settings.authSourceDefaults.requireEmailHint": "启用后，Linux DO、OIDC、微信注册缺少邮箱时必须先补充邮箱地址。",
    "admin.settings.authSourceDefaults.enabledHint": "以下默认值会在该来源注册新用户时发放；首次绑定时授权仅作用于已有账号绑定该来源。",
    "admin.settings.authSourceDefaults.sources.email.title": "邮箱注册",
    "admin.settings.authSourceDefaults.sources.email.description": "适用于邮箱密码注册的新用户默认配额。",
    "admin.settings.authSourceDefaults.sources.linuxdo.title": "Linux DO 登录",
    "admin.settings.authSourceDefaults.sources.linuxdo.description": "适用于 Linux DO 第三方注册的新用户默认配额。",
    "admin.settings.authSourceDefaults.sources.oidc.title": "OIDC 登录",
    "admin.settings.authSourceDefaults.sources.oidc.description": "适用于 OIDC 第三方注册的新用户默认配额。",
    "admin.settings.authSourceDefaults.sources.wechat.title": "微信登录",
    "admin.settings.authSourceDefaults.sources.wechat.description": "适用于微信第三方注册的新用户默认配额。",
    "admin.settings.authSourceDefaults.grantOnFirstBindLabel": "首次绑定时授权",
    "admin.settings.authSourceDefaults.grantOnFirstBindHint": "已有账号首次绑定该来源时发放默认权益。",
    "admin.settings.authSourceDefaults.defaultSubscriptionsLabel": "默认订阅",
    "admin.settings.authSourceDefaults.defaultSubscriptionsHint": "仅对当前认证来源生效，未配置时不追加来源专属订阅。",
    "admin.settings.authSourceDefaults.noSourceSubscriptions": "当前来源未配置专属默认订阅。",
    "admin.settings.paymentVisibleMethods.methodLabel": "{title} 可见方式",
    "admin.settings.paymentVisibleMethods.methodHint": "控制前台结算页是否展示该方式，以及展示时使用的来源键。",
    "admin.settings.paymentVisibleMethods.sourceLabel": "支付来源",
    "admin.settings.paymentVisibleMethods.sourceHint": "启用后必须明确选择一个来源；未配置状态不会对外展示该支付方式。",
    "admin.settings.paymentVisibleMethods.sourceRequiredError": "{title} 已启用，请先选择支付来源。",
    "admin.settings.payment.configGuide": "查看支付配置说明",
    "admin.settings.payment.findProvider": "查看支持的支付方式",
    "admin.settings.openaiExperimentalScheduler.title": "OpenAI 实验调度策略",
    "admin.settings.openaiExperimentalScheduler.description": "默认关闭。开启后仅影响本网关在 OpenAI 账号间的实验性调度选择逻辑，不代表上游 OpenAI 官方能力。",
    "admin.settings.openaiExperimentalScheduler.lowRatePriorityTitle": "低倍率优先",
    "admin.settings.openaiExperimentalScheduler.lowRatePriorityDescription": "开启后优先选择计费倍率较低的账号；倍率相同时，再比较账号优先级和当前负载等。启用实验调度策略后，此开关不生效。",
    "admin.settings.openaiExperimentalScheduler.oauthRateTitle": "OAuth 调度参考倍率",
    "admin.settings.openaiExperimentalScheduler.oauthRatePriorityDescription": "OAuth 账号按此参考倍率参与低倍率优先排序；留空时使用各自的账号倍率。API Key 账号优先使用有效探测倍率，无有效探测时使用账号倍率。",
    "admin.settings.openaiExperimentalScheduler.oauthRateWeightedDescription": "计算“计费倍率”得分时，OAuth 账号使用此参考倍率；留空时使用各自的账号倍率。API Key 账号优先使用有效探测倍率，无有效探测时使用账号倍率。",
    "admin.settings.openaiExperimentalScheduler.oauthRateInvalid": "OAuth 调度参考倍率必须是非负数字，或留空以使用账号倍率。",
    "admin.settings.openaiExperimentalScheduler.stickyWeightedTitle": "粘性加权",
    "admin.settings.openaiExperimentalScheduler.stickyWeightedDescription": "开启后 previous_response_id 和 session_hash 粘性进入高级调度打分；关闭时仍按旧逻辑硬命中粘性账号。",
    "admin.settings.openaiExperimentalScheduler.subscriptionPriorityTitle": "订阅优先",
    "admin.settings.openaiExperimentalScheduler.subscriptionPriorityDescription": "开启后先在 ChatGPT 订阅账号池中按权值选取；订阅池拿不到席位时再回退到非订阅账号池。",
    "admin.settings.openaiExperimentalScheduler.weightsTitle": "调度权值覆盖",
    "admin.settings.openaiExperimentalScheduler.weightsDescription": "留空时使用配置/环境变量值；配置未设置时使用内置默认值。页面非空设置优先。",
    "admin.settings.openaiExperimentalScheduler.defaultPlaceholder": "配置/默认：{value}",
    "admin.settings.openaiExperimentalScheduler.topKLabel": "TopK",
    "admin.settings.openaiExperimentalScheduler.priorityWeight": "优先级",
    "admin.settings.openaiExperimentalScheduler.loadWeight": "负载",
    "admin.settings.openaiExperimentalScheduler.queueWeight": "排队",
    "admin.settings.openaiExperimentalScheduler.errorRateWeight": "错误率",
    "admin.settings.openaiExperimentalScheduler.ttftWeight": "首包延迟",
    "admin.settings.openaiExperimentalScheduler.resetWeight": "重置窗口",
    "admin.settings.openaiExperimentalScheduler.quotaHeadroomWeight": "额度余量",
    "admin.settings.openaiExperimentalScheduler.upstreamCostWeight": "计费倍率",
    "admin.settings.openaiExperimentalScheduler.previousResponseWeight": "previous_response 粘性",
    "admin.settings.openaiExperimentalScheduler.sessionStickyWeight": "session_hash 粘性",
    "admin.settings.upstreamBillingProbe.title": "上游倍率自动探测",
    "admin.settings.upstreamBillingProbe.description": "定期获取 OpenAI API Key 所连接上游 Sub2API 站点声明的计费倍率。",
    "admin.settings.upstreamBillingProbe.enabled": "启用全局自动探测",
    "admin.settings.upstreamBillingProbe.enabledHint": "开启后，仅对账号自身已启用自动检测的账号执行定时探测。",
    "admin.settings.upstreamBillingProbe.intervalMinutes": "探测周期（分钟）",
    "admin.settings.upstreamBillingProbe.intervalHint": "范围 5–1440 分钟。",
    "admin.settings.upstreamBillingProbe.saved": "上游倍率自动探测设置已保存",
    "admin.settings.upstreamBillingProbe.saveFailed": "保存上游倍率自动探测设置失败",
    "admin.settings.openaiFastPolicy.summaryTargetModels": "目标模型",
    "admin.settings.openaiFastPolicy.summaryAllModels": "全部模型",
    "admin.settings.openaiFastPolicy.summaryOtherModels": "其他模型",
    "admin.settings.openaiFastPolicy.summaryAction.filter": "过滤",
    "admin.settings.openaiFastPolicy.summaryAction.pass": "透传",
    "admin.settings.security.passkeyDeploymentHint":
      "请由服务器运维在部署配置中将 webauthn.enabled 设为 true，填写 webauthn.rp_id（仅域名）与 webauthn.rp_origins（完整 HTTPS 来源），然后重启服务。",
    "admin.settings.site.uploadImage": "上传图片",
    "admin.settings.site.remove": "移除",
    "admin.settings.platformQuota.platform": "平台",
    "admin.settings.platformQuota.daily": "日限额 (USD)",
    "admin.settings.platformQuota.weekly": "周限额 (USD)",
    "admin.settings.platformQuota.monthly": "月限额 (USD, 30天滚动)",
    "admin.settings.platformQuota.placeholder": "不限",
    "admin.settings.defaults.defaultPlatformQuotas": "默认平台限额（注册时分配）",
    "admin.settings.defaults.defaultPlatformQuotasHint": "新用户注册时自动写入平台限额记录；已有用户不受影响。留空 = 该平台该窗口不限制。",
    "admin.settings.defaults.platformQuotaNotice": "月限额为 30 天滚动窗口，非自然月",
    "admin.settings.authSourceDefaults.platformQuotasOverride": "平台限额覆盖",
    "admin.settings.authSourceDefaults.platformQuotasOverrideHint": "留空的字段继承「系统默认平台限额」；填 0 表示禁止该窗口使用。",
  };
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, string>) =>
        (translations[key] ?? key).replace(/\{(\w+)\}/g, (_, token) => params?.[token] ?? `{${token}}`),
      locale: localeRef,
    }),
  };
});

const AppLayoutStub = { template: "<div><slot /></div>" };
const ToggleStub = defineComponent({
  props: {
    modelValue: {
      type: Boolean,
      default: false,
    },
  },
  emits: ["update:modelValue"],
  inheritAttrs: false,
  setup(props, { attrs, emit }) {
    return () =>
      h("input", {
        ...attrs,
        class: "toggle-stub",
        type: "checkbox",
        checked: props.modelValue,
        onChange: (event: Event) => {
          emit("update:modelValue", (event.target as HTMLInputElement).checked);
        },
      });
  },
});

const SelectStub = defineComponent({
  props: {
    modelValue: {
      type: [String, Number, Boolean, null],
      default: "",
    },
    options: {
      type: Array,
      default: () => [],
    },
    placeholder: {
      type: String,
      default: "",
    },
  },
  emits: ["update:modelValue", "change"],
  setup(props, { emit }) {
    const onChange = (event: Event) => {
      const target = event.target as HTMLSelectElement;
      emit("update:modelValue", target.value);
      const option =
        (props.options as Array<Record<string, unknown>>).find(
          (item) => String(item.value ?? "") === target.value,
        ) ?? null;
      emit("change", target.value, option);
    };

    return () =>
      h(
        "select",
        {
          class: "select-stub",
          value: props.modelValue ?? "",
          "data-placeholder": props.placeholder,
          onChange,
        },
        (props.options as Array<Record<string, unknown>>).map((option) =>
          h(
            "option",
            {
              key: `${String(option.value ?? "")}:${String(option.label ?? "")}`,
              value: option.value as string,
            },
            String(option.label ?? ""),
          ),
        ),
      );
  },
});

const ImageUploadStub = defineComponent({
  props: {
    modelValue: {
      type: String,
      default: "",
    },
    uploadLabel: {
      type: String,
      default: "",
    },
    removeLabel: {
      type: String,
      default: "",
    },
    placeholder: {
      type: String,
      default: "",
    },
  },
  setup(props) {
    return () =>
      h("div", {
        class: "image-upload-stub",
        "data-model-value": props.modelValue,
        "data-upload-label": props.uploadLabel,
        "data-remove-label": props.removeLabel,
        "data-placeholder": props.placeholder,
      });
  },
});

const baseSettingsResponse = {
  registration_enabled: true,
  email_verify_enabled: false,
  registration_email_suffix_whitelist: [],
  promo_code_enabled: true,
  invitation_code_enabled: false,
  password_reset_enabled: false,
  totp_enabled: false,
  totp_encryption_key_configured: false,
  passkey_enabled: true,
  passkey_configured: true,
  passkey_rp_id: "sub3.nebula-spaces.com",
  passkey_rp_origins: ["https://sub3.nebula-spaces.com"],
  default_balance: 0,
  default_concurrency: 1,
  default_subscriptions: [],
  site_name: "Sub2API",
  site_logo: "",
  site_subtitle: "",
  api_base_url: "",
  contact_info: "",
  doc_url: "",
  home_content: "",
  compact_home_enabled: false,
  hide_ccs_import_button: false,
  table_default_page_size: 20,
  table_page_size_options: [10, 20, 50, 100],
  backend_mode_enabled: false,
  custom_menu_items: [],
  custom_endpoints: [],
  frontend_url: "",
  smtp_host: "",
  smtp_port: 587,
  smtp_username: "",
  smtp_password_configured: false,
  smtp_from_email: "",
  smtp_from_name: "",
  smtp_use_tls: true,
  turnstile_enabled: false,
  turnstile_site_key: "",
  turnstile_secret_key_configured: false,
  tencent_captcha_enabled: false,
  tencent_captcha_app_id: "",
  tencent_captcha_app_secret_key_configured: false,
  tencent_captcha_cloud_secret_id_configured: false,
  tencent_captcha_cloud_secret_key_configured: false,
  api_key_acl_trust_forwarded_ip: true,
  forwarded_client_ip_headers: [],
  linuxdo_connect_enabled: false,
  linuxdo_connect_client_id: "",
  linuxdo_connect_client_secret_configured: false,
  linuxdo_connect_redirect_url: "",
  wechat_connect_enabled: true,
  wechat_connect_app_id: "wx-app-id-123",
  wechat_connect_app_secret_configured: true,
  wechat_connect_open_enabled: false,
  wechat_connect_mp_enabled: true,
  wechat_connect_mode: "mp",
  wechat_connect_scopes: "",
  wechat_connect_redirect_url:
    "https://admin.example.com/api/v1/auth/oauth/wechat/callback",
  wechat_connect_frontend_redirect_url: "/auth/wechat/callback",
  oidc_connect_enabled: false,
  oidc_connect_provider_name: "OIDC",
  oidc_connect_client_id: "",
  oidc_connect_client_secret_configured: false,
  oidc_connect_issuer_url: "",
  oidc_connect_discovery_url: "",
  oidc_connect_authorize_url: "",
  oidc_connect_token_url: "",
  oidc_connect_userinfo_url: "",
  oidc_connect_jwks_url: "",
  oidc_connect_scopes: "openid email profile",
  oidc_connect_redirect_url: "",
  oidc_connect_frontend_redirect_url: "/auth/oidc/callback",
  oidc_connect_token_auth_method: "client_secret_post",
  oidc_connect_use_pkce: true,
  oidc_connect_validate_id_token: true,
  oidc_connect_allowed_signing_algs: "RS256,ES256,PS256",
  oidc_connect_clock_skew_seconds: 120,
  oidc_connect_require_email_verified: false,
  oidc_connect_userinfo_email_path: "",
  oidc_connect_userinfo_id_path: "",
  oidc_connect_userinfo_username_path: "",
  enable_model_fallback: false,
  fallback_model_anthropic: "",
  fallback_model_openai: "",
  fallback_model_gemini: "",
  fallback_model_antigravity: "",
  grok_default_text_model: "grok-4.5",
  grok_cross_client_model_map_enabled: false,
  enable_identity_patch: false,
  identity_patch_prompt: "",
  ops_monitoring_enabled: false,
  ops_realtime_monitoring_enabled: false,
  ops_query_mode_default: "auto",
  ops_metrics_interval_seconds: 60,
  min_claude_code_version: "",
  max_claude_code_version: "",
  allow_ungrouped_key_scheduling: false,
  openai_ttft_mode: "semantic",
  enable_fingerprint_unification: true,
  enable_metadata_passthrough: false,
  enable_cch_signing: false,
  enable_claude_oauth_system_prompt_injection: true,
  claude_oauth_system_prompt: "",
  claude_oauth_system_prompt_blocks: "",
  enable_anthropic_cache_ttl_1h_injection: false,
  rewrite_message_cache_control: false,
  enable_client_dateline_normalization: true,
  antigravity_user_agent_version: "",
  openai_codex_user_agent: "",
  payment_enabled: true,
  payment_min_amount: 1,
  payment_max_amount: 10000,
  payment_daily_limit: 50000,
  payment_order_timeout_minutes: 30,
  payment_max_pending_orders: 3,
  payment_enabled_types: [],
  payment_balance_disabled: false,
  payment_balance_recharge_multiplier: 1,
  payment_subscription_usd_to_cny_rate: 0,
  payment_recharge_fee_rate: 0,
  payment_recharge_bonus_tiers: [],
  payment_recharge_bonus_mode: "bonus",
  payment_recharge_bonus_notice: "",
  payment_load_balance_strategy: "round-robin",
  payment_product_name_prefix: "",
  payment_product_name_suffix: "",
  payment_help_image_url: "",
  payment_help_text: "",
  payment_cancel_rate_limit_enabled: false,
  payment_cancel_rate_limit_max: 10,
  payment_cancel_rate_limit_window: 1,
  payment_cancel_rate_limit_unit: "day",
  payment_cancel_rate_limit_window_mode: "rolling",
  payment_visible_method_alipay_source: "alipay_direct",
  payment_visible_method_wxpay_source: "invalid-source",
  payment_visible_method_alipay_enabled: true,
  payment_visible_method_wxpay_enabled: true,
  openai_low_upstream_rate_priority_enabled: false,
  openai_oauth_scheduling_rate_multiplier: 1,
  openai_advanced_scheduler_enabled: false,
  openai_advanced_scheduler_sticky_weighted_enabled: false,
  openai_advanced_scheduler_subscription_priority_enabled: false,
  openai_advanced_scheduler_lb_top_k: "",
  openai_advanced_scheduler_weight_priority: "",
  openai_advanced_scheduler_weight_load: "",
  openai_advanced_scheduler_weight_queue: "",
  openai_advanced_scheduler_weight_error_rate: "",
  openai_advanced_scheduler_weight_ttft: "",
  openai_advanced_scheduler_weight_reset: "",
  openai_advanced_scheduler_weight_quota_headroom: "",
  openai_advanced_scheduler_weight_upstream_cost: "",
  openai_advanced_scheduler_weight_previous_response: "",
  openai_advanced_scheduler_weight_session_sticky: "",
  openai_advanced_scheduler_effective_lb_top_k: "7",
  openai_advanced_scheduler_effective_weight_priority: "1",
  openai_advanced_scheduler_effective_weight_load: "1",
  openai_advanced_scheduler_effective_weight_queue: "0.7",
  openai_advanced_scheduler_effective_weight_error_rate: "0.8",
  openai_advanced_scheduler_effective_weight_ttft: "0.5",
  openai_advanced_scheduler_effective_weight_reset: "0",
  openai_advanced_scheduler_effective_weight_quota_headroom: "0",
  openai_advanced_scheduler_effective_weight_upstream_cost: "0",
  openai_advanced_scheduler_effective_weight_previous_response: "5",
  openai_advanced_scheduler_effective_weight_session_sticky: "3",
  balance_low_notify_enabled: false,
  balance_low_notify_threshold: 0,
  balance_low_notify_recharge_url: "",
  subscription_expiry_notify_enabled: true,
  account_quota_notify_enabled: false,
  account_quota_notify_emails: [],
  // 平台限额嵌套字段（新后端契约）
  default_platform_quotas: {
    anthropic:   { daily: null, weekly: null, monthly: null },
    openai:      { daily: null, weekly: 12.5, monthly: null },
    gemini:      { daily: null, weekly: null, monthly: 200 },
    antigravity: { daily: null, weekly: null, monthly: null },
  },
};

function mountView(attachTo?: HTMLElement, realProviders = false) {
  return mount(SettingsView, {
    attachTo,
    global: {
      provide: { [routeLocationKey]: START_LOCATION },
      stubs: {
        AppLayout: AppLayoutStub,
        RouterLink: RouterLinkStub,
        AdminAccessKeysSettings: true,
        Select: SelectStub,
        Toggle: ToggleStub,
        Icon: true,
        ConfirmDialog: true,
        PaymentProviderList: !realProviders,
        PaymentProviderDialog: !realProviders,
        GroupBadge: true,
        GroupOptionItem: true,
        ProxySelector: true,
        ImageUpload: ImageUploadStub,
        BackupSettings: true,
      },
    },
  });
}

async function setToggleByLabel(wrapper: ReturnType<typeof mountView>, text: string, enabled: boolean) {
  const label = wrapper.findAll("label").find((item) => item.text() === text);
  expect(label).toBeDefined();
  const row = label!.element.closest(".flex");
  const toggle = wrapper.findAll<HTMLInputElement>("input.toggle-stub")
    .find((input) => row!.contains(input.element))!;
  expect(toggle.element.checked).toBe(!enabled);
  await toggle.setValue(enabled);
  expect(toggle.element.checked).toBe(enabled);
}

async function submit(wrapper: ReturnType<typeof mountView>) {
  await wrapper.get("form").trigger("submit");
  await flushPromises();
}

async function openTab(wrapper: ReturnType<typeof mountView>, key: string) {
  const button = wrapper.get(`#settings-tab-${key}`);
  expect(button.text()).toContain(`admin.settings.tabs.${key}`);
  await button.trigger("click");
  await vi.dynamicImportSettled();
  await flushPromises();
  expect(wrapper.get('[role="tabpanel"]').attributes("aria-labelledby")).toBe(`settings-tab-${key}`);
}

describe("admin SettingsView email domain quota copy", () => {
  it("documents the email domain quota and empty-whitelist behavior in both locales", () => {
    expect(zhCommon.auth.emailDomainRegistrationLimit).toContain("主流邮箱");
    expect(zhCommon.auth.emailDomainRegistrationLimit).toContain("联系客服");
    expect(enCommon.auth.emailDomainRegistrationLimit).toContain("mainstream email");
    expect(enCommon.auth.emailDomainRegistrationLimit).toContain("contact support");

    // 白名单 hint 描述严格默认语义；额度语义移入独立开关的 hint。
    const zhWhitelistHint = zhSettings.settings.registration.emailSuffixWhitelistHint;
    const enWhitelistHint = enSettings.settings.registration.emailSuffixWhitelistHint;
    expect(zhWhitelistHint).toContain("留空则不限制");
    expect(enWhitelistHint).toContain("leave empty for no restriction");

    const zhQuotaHint = zhSettings.settings.registration.emailDomainQuotaHint;
    const enQuotaHint = enSettings.settings.registration.emailDomainQuotaHint;
    expect(zhQuotaHint).toContain("其他可注册主域名各限注册一个账户");
    expect(zhQuotaHint).toContain("关闭时非白名单域名直接拒绝");
    expect(enQuotaHint).toContain("one account");
    expect(enQuotaHint).toContain("When disabled");
  });
});

describe("admin SettingsView payment visible method controls", () => {
  beforeEach(() => {
    getSettings.mockReset();
    updateSettings.mockReset();
    getWebSearchEmulationConfig.mockReset();
    updateWebSearchEmulationConfig.mockReset();
    getAdminApiKey.mockReset();
    getOverloadCooldownSettings.mockReset();
    getRateLimit429CooldownSettings.mockReset();
    updateRateLimit429CooldownSettings.mockReset();
    getStreamTimeoutSettings.mockReset();
    getRectifierSettings.mockReset();
    getBetaPolicySettings.mockReset();
    getUpstreamBillingProbeSettings.mockReset();
    updateUpstreamBillingProbeSettings.mockReset();
    getOllamaCloudUsageSettings.mockReset();
    updateOllamaCloudUsageSettings.mockReset();
    getGroups.mockReset();
    listProxies.mockReset();
    getProviders.mockReset();
    updateProvider.mockReset();
    createProvider.mockReset();
    deleteProvider.mockReset();
    fetchPublicSettings.mockReset();
    adminSettingsFetch.mockReset();
    showError.mockReset();
    showSuccess.mockReset();
    localeRef.value = "zh-CN";

    getSettings.mockResolvedValue({ ...baseSettingsResponse });
    // Echo the actual GET fixture plus accumulated writes, as the endpoint does.
    let saved: Record<string, unknown> | undefined;
    updateSettings.mockImplementation(async (payload) => {
      saved = { ...(saved ?? await getSettings.mock.results.at(-1)?.value), ...payload };
      return saved;
    });
    getWebSearchEmulationConfig.mockResolvedValue({
      enabled: false,
      providers: [],
    });
    updateWebSearchEmulationConfig.mockResolvedValue({
      enabled: false,
      providers: [],
    });
    getAdminApiKey.mockResolvedValue({
      exists: false,
      masked_key: "",
    });
    getOverloadCooldownSettings.mockResolvedValue({
      enabled: true,
      cooldown_minutes: 10,
    });
    getRateLimit429CooldownSettings.mockResolvedValue({
      enabled: true,
      cooldown_seconds: 5,
    });
    updateRateLimit429CooldownSettings.mockImplementation(async (payload) => payload);
    getStreamTimeoutSettings.mockResolvedValue({
      enabled: true,
      action: "temp_unsched",
      temp_unsched_minutes: 5,
      threshold_count: 3,
      threshold_window_minutes: 10,
    });
    getRectifierSettings.mockResolvedValue({
      enabled: true,
      thinking_signature_enabled: true,
      thinking_budget_enabled: true,
      apikey_signature_enabled: false,
      apikey_signature_patterns: [],
    });
    getBetaPolicySettings.mockResolvedValue({
      rules: [],
    });
    getUpstreamBillingProbeSettings.mockResolvedValue({
      enabled: true,
      interval_minutes: 30,
    });
    updateUpstreamBillingProbeSettings.mockImplementation(async (payload) => payload);
    getOllamaCloudUsageSettings.mockResolvedValue({
      enabled: false,
      interval_minutes: 60,
      debounce_minutes: 1,
    });
    updateOllamaCloudUsageSettings.mockImplementation(async (payload) => payload);
    getGroups.mockResolvedValue([]);
    listProxies.mockResolvedValue({
      items: [],
    });
    getProviders.mockResolvedValue({
      data: [],
    });
    fetchPublicSettings.mockResolvedValue(undefined);
    adminSettingsFetch.mockResolvedValue(undefined);
  });

  describe("cached settings reconciliation", () => {
    it("refreshes the checked groups from a different tab's response without losing an edited label", async () => {
      getGroups.mockResolvedValue([
        { id: 3, name: "First", platform: "openai", sort_order: 1 },
        { id: 4, name: "Second", platform: "openai", sort_order: 2 },
      ]);
      let current = { ...baseSettingsResponse, key_recommended_group_ids: [3], key_recommended_label: "Initial" };
      getSettings.mockResolvedValueOnce(current);
      updateSettings.mockImplementation(async (patch) => {
        current = { ...current, key_recommended_group_ids: [4], key_recommended_label: "Remote", ...patch };
        return current;
      });
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "features");
      const checks = () => wrapper.findAll<HTMLInputElement>('[data-test="recommended-group-picker"] input[type="checkbox"]')
        .map((item) => item.element.checked);
      const label = () => wrapper.get<HTMLInputElement>('[data-test="key-recommended-settings"] input[maxlength="20"]');
      expect(checks()).toEqual([true, false]);
      await label().setValue("Draft");
      await openTab(wrapper, "general");
      await wrapper.get('[data-testid="compact-home-toggle"]').setValue(true);
      await submit(wrapper);
      await openTab(wrapper, "features");
      expect(checks()).toEqual([false, true]);
      expect(label().element.value).toBe("Draft");
      await submit(wrapper);
      expect(updateSettings).toHaveBeenLastCalledWith({ key_recommended_label: "Draft" });
      expect(checks()).toEqual([false, true]);
      await submit(wrapper);
      expect(updateSettings).toHaveBeenCalledTimes(2);
      wrapper.unmount();
    });

    it("never converts untouched legacy values into edits on subsequent saves", async () => {
      getSettings.mockResolvedValueOnce({
        ...baseSettingsResponse, doc_url: "legacy", table_page_size_options: [50, 20, 10],
      });
      const wrapper = mountView();
      await flushPromises();
      const compact = wrapper.get('[data-testid="compact-home-toggle"]');
      await compact.setValue(true);
      await submit(wrapper);
      await compact.setValue(false);
      await submit(wrapper);
      expect(updateSettings.mock.calls).toEqual([[{ compact_home_enabled: true }], [{ compact_home_enabled: false }]]);
      expect(wrapper.get<HTMLInputElement>('input[placeholder="admin.settings.site.docUrlPlaceholder"]').element.value).toBe("legacy");
      wrapper.unmount();
    });

    it("treats a matching remote edit as the new baseline when the administrator then switches back", async () => {
      getSettings.mockResolvedValueOnce({ ...baseSettingsResponse, payment_enabled: false });
      const wrapper = mountView();
      await flushPromises();
      const paymentSwitch = () => wrapper.get<HTMLInputElement>('[role="tabpanel"] input.toggle-stub');
      await openTab(wrapper, "payment");
      await paymentSwitch().setValue(true);
      await openTab(wrapper, "general");
      updateSettings.mockResolvedValueOnce({ ...baseSettingsResponse, compact_home_enabled: true, payment_enabled: true });
      await wrapper.get('[data-testid="compact-home-toggle"]').setValue(true);
      await submit(wrapper);
      await openTab(wrapper, "payment");
      expect(paymentSwitch().element.checked).toBe(true);
      await paymentSwitch().setValue(false);
      await submit(wrapper);
      expect(updateSettings).toHaveBeenLastCalledWith({ payment_enabled: false });
      expect(paymentSwitch().element.checked).toBe(false);
      wrapper.unmount();
    });

    it.each(["", undefined])("preserves first-token mode when PUT returns %j and writes only explicit switches", async (modeInResponse) => {
      const initial = { ...baseSettingsResponse, openai_ttft_mode: "visible" };
      getSettings.mockResolvedValueOnce(initial);
      updateSettings.mockImplementation(async (patch) => ({
        ...initial, ...patch, openai_ttft_mode: modeInResponse,
      }));
      const wrapper = mountView();
      await flushPromises();
      await wrapper.get('[data-testid="compact-home-toggle"]').setValue(true);
      await submit(wrapper);
      await openTab(wrapper, "gateway");
      const mode = () => wrapper.get<HTMLSelectElement>('[data-testid="openai-ttft-mode"]');
      expect(mode().element.value).toBe("visible");
      await wrapper.get('[data-testid="grok-cross-client-model-map-toggle"]').setValue(true);
      await submit(wrapper);
      expect(updateSettings).toHaveBeenLastCalledWith({ grok_cross_client_model_map_enabled: true });
      expect(mode().element.value).toBe("visible");
      await mode().setValue("semantic");
      await submit(wrapper);
      expect(updateSettings).toHaveBeenLastCalledWith({ openai_ttft_mode: "semantic" });
      expect(mode().element.value).toBe("semantic");
      await mode().setValue("visible");
      await submit(wrapper);
      expect(updateSettings).toHaveBeenLastCalledWith({ openai_ttft_mode: "visible" });
      expect(mode().element.value).toBe("visible");
      wrapper.unmount();
    });

    it("preserves a hidden SMTP draft across notification saves and submits it only when shown again", async () => {
      let current = { ...baseSettingsResponse, email_verify_enabled: true, smtp_host: "MAIL_HOST", smtp_from_name: "Original" };
      getSettings.mockResolvedValueOnce(current);
      updateSettings.mockImplementation(async (patch) => {
        current = { ...current, ...patch };
        return current;
      });
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "email");
      const sender = () => wrapper.get<HTMLInputElement>('input[placeholder="admin.settings.smtp.fromNamePlaceholder"]');
      const password = () => wrapper.get<HTMLInputElement>('input[autocomplete="new-password"]');
      expect(sender().element.value).toBe("Original");
      await sender().setValue("Draft");
      await password().setValue("Edited");
      await openTab(wrapper, "security");
      await wrapper.get('[data-testid="email-verification-toggle"]').setValue(false);
      await submit(wrapper);
      await openTab(wrapper, "email");
      expect(wrapper.find('input[placeholder="admin.settings.smtp.fromNamePlaceholder"]').exists()).toBe(false);
      await wrapper.get('[data-testid="subscription-expiry-toggle"]').setValue(false);
      await submit(wrapper);
      expect(updateSettings).toHaveBeenLastCalledWith({ subscription_expiry_notify_enabled: false });
      await openTab(wrapper, "security");
      await wrapper.get('[data-testid="email-verification-toggle"]').setValue(true);
      await submit(wrapper);
      await openTab(wrapper, "email");
      expect(sender().element.value).toBe("Draft");
      expect(password().element.value).toBe("Edited");
      await submit(wrapper);
      expect(updateSettings).toHaveBeenLastCalledWith({
        smtp_host: "MAIL_HOST", smtp_from_name: "Draft", smtp_password: "Edited",
      });
      expect(password().element.value).toBe("");
      wrapper.unmount();
    });

    it("holds the real provider submit until general saving finishes and persists the payment switch once", async () => {
      const initial = { ...baseSettingsResponse, payment_enabled: false };
      getSettings.mockResolvedValueOnce(initial);
      let finishGeneral!: (value: unknown) => void;
      updateSettings.mockImplementationOnce(() => new Promise((resolve) => { finishGeneral = resolve; }));
      const wrapper = mountView(document.body, true);
      try {
        await flushPromises();
        await openTab(wrapper, "payment");
        const paymentSwitch = () => wrapper.get<HTMLInputElement>('[role="tabpanel"] input.toggle-stub');
        await paymentSwitch().setValue(true);
        await flushPromises();
        await openTab(wrapper, "general");
        await wrapper.get('[data-testid="compact-home-toggle"]').setValue(true);
        await submit(wrapper);
        await openTab(wrapper, "payment");
        const create = wrapper.findAll("button").find((button) => button.text() === "admin.settings.payment.createProvider");
        await create!.trigger("click");
        await flushPromises();
        const dialog = document.querySelector<HTMLFormElement>("#provider-form")!;
        const fill = (selector: string, value: string) => {
          const field = dialog.querySelector<HTMLInputElement>(selector)!;
          field.value = value;
          field.dispatchEvent(new Event("input", { bubbles: true }));
        };
        fill("input[type=text]", "Fixture");
        fill("#payment-provider-apiBase", "EXAMPLE_URL");
        fill("#payment-provider-apiToken", "EXAMPLE_INPUT");
        await flushPromises();
        const save = document.querySelector<HTMLButtonElement>('button[form="provider-form"]')!;
        expect(save.disabled).toBe(true);
        save.click();
        expect(createProvider).not.toHaveBeenCalled();
        finishGeneral({ ...initial, compact_home_enabled: true });
        await flushPromises();
        expect(paymentSwitch().element.checked).toBe(true);
        expect(save.disabled).toBe(false);
        let finishReload!: (value: unknown) => void;
        getProviders.mockImplementationOnce(() => new Promise((resolve) => { finishReload = resolve; }));
        updateSettings.mockImplementationOnce(async (patch) => ({ ...initial, compact_home_enabled: true, ...patch }));
        save.click();
        await vi.waitFor(() => expect(document.querySelector("#provider-form")).toBeNull());
        expect(createProvider).toHaveBeenCalledTimes(1);
        expect(getProviders).toHaveBeenCalledTimes(2);

        // The modal has closed, but refreshing the list and saving the switch
        // still belong to the same operation.
        await openTab(wrapper, "general");
        await wrapper.get('[data-testid="compact-home-toggle"]').setValue(false);
        expect(wrapper.get<HTMLButtonElement>(".settings-save-dock button").element.disabled).toBe(true);
        await submit(wrapper);
        expect(updateSettings.mock.calls).toEqual([[{ compact_home_enabled: true }]]);
        finishReload({ data: [] });
        await flushPromises();
        expect(createProvider).toHaveBeenCalledTimes(1);
        expect(showError).not.toHaveBeenCalled();
        expect(updateSettings.mock.calls).toEqual([[{ compact_home_enabled: true }], [{ payment_enabled: true }]]);
        expect(wrapper.get<HTMLInputElement>('[data-testid="compact-home-toggle"]').element.checked).toBe(false);
        await openTab(wrapper, "payment");
        expect(paymentSwitch().element.checked).toBe(true);
      } finally {
        wrapper.unmount();
      }
    });
  });

  describe("tab lifecycle and scoped saves", () => {
    beforeEach(() => {
      getPanelRateLimitSettings.mockClear();
      getEmailTemplates.mockClear();
      getBackupSchedule.mockClear();
      getOpenCodeGoUsageSettings.mockClear();
      listAffiliateUsers.mockClear();
      verifyTotp.mockClear();
    });

    it.each([
      ["general", "users", "UsersTab", "site_name", "Draft"],
      ["users", "gateway", "GatewayTab", "default_concurrency", 7],
    ] as const)("keeps %s in place while %s loads without submitting the previous draft", async (from, to, module, field, value) => {
      let release!: () => void;
      const pending = new Promise<void>((resolve) => { release = resolve; });
      const path = `../settings/${module}.vue`;
      vi.doMock(path, async (importOriginal) => {
        await pending;
        return importOriginal();
      });
      const wrapper = mountView();
      try {
        await flushPromises();
        await openTab(wrapper, from);
        const vm = wrapper.vm as unknown as { form: Record<string, unknown> };
        vm.form[field] = value;
        const host = wrapper.get('[role="tabpanel"]');
        const card = host.get(".card").element;
        const dock = wrapper.get(".settings-save-dock");

        await wrapper.get(`#settings-tab-${to}`).trigger("click");
        await flushPromises();
        expect(host.attributes("aria-busy")).toBe("true");
        expect(host.attributes("inert")).toBeDefined();
        expect(host.get(".card").element).toBe(card);
        expect(host.find('[role="status"]').exists()).toBe(false);
        expect(wrapper.get('.settings-tabs-shell [role="status"]').classes()).toContain("console-placeholder");
        expect(dock.isVisible()).toBe(true);
        expect(dock.get("button").attributes("disabled")).toBeDefined();
        expect(vm.form).toBeUndefined();
        await submit(wrapper);
        expect(updateSettings).not.toHaveBeenCalled();

        release();
        await vi.dynamicImportSettled();
        await flushPromises();
        expect(host.attributes("aria-busy")).toBe("false");
        expect(wrapper.find('.settings-tabs-shell [role="status"]').exists()).toBe(false);
        expect(host.attributes("inert")).toBeUndefined();
        expect(host.get(".card").element).not.toBe(card);
        expect(dock.get("button").attributes("disabled")).toBeUndefined();
        await openTab(wrapper, from);
        expect(vm.form[field]).toBe(value);
        await submit(wrapper);
        expect(updateSettings).toHaveBeenCalledWith({ [field]: value });
      } finally {
        release();
        vi.doUnmock(path);
        wrapper.unmount();
      }
    });

    it("ignores a tab that finishes importing after navigating back to general", async () => {
      // Hold the actual module until after navigation, even with a warm Vite cache.
      let begin!: () => void;
      let finish!: () => void;
      const started = new Promise<void>((resolve) => { begin = resolve; });
      const released = new Promise<void>((resolve) => { finish = resolve; });
      vi.doMock("../settings/GatewayTab.vue", async (importOriginal) => {
        begin();
        await released;
        return importOriginal();
      });
      const wrapper = mountView();
      try {
        await flushPromises();
        await wrapper.get("#settings-tab-gateway").trigger("click");
        await started;
        expect(wrapper.get(".settings-save-dock button").attributes("disabled")).toBeDefined();
        await wrapper.get("#settings-tab-general").trigger("click");
        finish();
        await vi.dynamicImportSettled();
        await wrapper.get('[data-testid="compact-home-toggle"]').setValue(true);
        await submit(wrapper);
        expect(updateSettings).toHaveBeenCalledWith(expect.objectContaining({ compact_home_enabled: true }));
        expect(updateSettings.mock.calls[0][0]).not.toHaveProperty("grok_default_text_model");
        expect(getWebSearchEmulationConfig).not.toHaveBeenCalled();
        await openTab(wrapper, "gateway");
        expect(getWebSearchEmulationConfig).toHaveBeenCalledTimes(1);
      } finally {
        finish();
        vi.doUnmock("../settings/GatewayTab.vue");
        wrapper.unmount();
      }
    });

    it("loads only the initial tab, shares group lookups and mounts each dependent editor once", async () => {
      getSettings.mockResolvedValueOnce({ ...baseSettingsResponse, affiliate_enabled: true });
      const wrapper = mountView();
      await flushPromises();
      expect(getSettings).toHaveBeenCalledTimes(1);
      expect(wrapper.find('[data-test="site-appearance"]').exists()).toBe(false);
      expect(wrapper.find('[data-testid="passkey-toggle"]').exists()).toBe(false);
      for (const read of [getGroups, listAffiliateUsers, getEmailTemplates, getProviders, getAdminApiKey,
        getPanelRateLimitSettings, getOverloadCooldownSettings, getRateLimit429CooldownSettings,
        getStreamTimeoutSettings, getRectifierSettings, getBetaPolicySettings, getUpstreamBillingProbeSettings,
        getOllamaCloudUsageSettings, getOpenCodeGoUsageSettings, getWebSearchEmulationConfig, listProxies,
        getBackupSchedule]) {
        expect(read).not.toHaveBeenCalled();
      }

      await openTab(wrapper, "users");
      expect(getGroups).toHaveBeenCalledTimes(1);
      expect(listAffiliateUsers).not.toHaveBeenCalled();
      await openTab(wrapper, "features");
      await openTab(wrapper, "security");
      await openTab(wrapper, "email");
      expect(getProviders).not.toHaveBeenCalled();
      expect(getWebSearchEmulationConfig).not.toHaveBeenCalled();
      await openTab(wrapper, "gateway");
      expect(listProxies).not.toHaveBeenCalled();
      await openTab(wrapper, "payment");
      expect(getBackupSchedule).not.toHaveBeenCalled();
      await openTab(wrapper, "backup");
      await submit(wrapper);
      expect(updateSettings).not.toHaveBeenCalled();
      for (const key of ["features", "security", "email", "gateway", "users", "payment", "backup"]) {
        await openTab(wrapper, key);
      }
      for (const read of [getSettings, getGroups, listAffiliateUsers, getEmailTemplates, getProviders,
        getAdminApiKey, getPanelRateLimitSettings, getOverloadCooldownSettings, getRateLimit429CooldownSettings,
        getStreamTimeoutSettings, getRectifierSettings, getBetaPolicySettings, getUpstreamBillingProbeSettings,
        getOllamaCloudUsageSettings, getOpenCodeGoUsageSettings, getWebSearchEmulationConfig, getBackupSchedule]) {
        expect(read).toHaveBeenCalledTimes(1);
      }
      expect(showError).not.toHaveBeenCalled();
      wrapper.unmount();
    });

    it("preserves the appearance deep link and retries a failed initial load without saving defaults", async () => {
      const original = location.href;
      history.replaceState(null, "", "?tab=appearance");
      getSettings.mockRejectedValueOnce(new Error("unavailable"));
      const wrapper = mountView();
      history.replaceState(null, "", original);
      await flushPromises();
      expect(wrapper.find("form").exists()).toBe(false);
      await (wrapper.vm as unknown as { saveSettings(): Promise<void> }).saveSettings();
      expect(updateSettings).not.toHaveBeenCalled();
      await wrapper.get('[role="alert"] button').trigger("click");
      await vi.dynamicImportSettled();
      await flushPromises();
      expect(wrapper.get("#settings-tab-appearance").attributes("aria-selected")).toBe("true");
      expect(wrapper.get('[data-test="site-appearance"]').exists()).toBe(true);
      expect(getSettings).toHaveBeenCalledTimes(2);
      expect(getProviders).not.toHaveBeenCalled();
      expect(getGroups).not.toHaveBeenCalled();
      wrapper.unmount();
    });

    it("keeps invalid agreement and appearance drafts through unrelated saves and validates only the active tab", async () => {
      getSettings.mockResolvedValueOnce({
        ...baseSettingsResponse,
        login_agreement_enabled: true,
        login_agreement_documents: [
          { id: "terms", title: "Terms", content_md: "Terms" },
          { id: "privacy", title: "Privacy", content_md: "Privacy" },
        ],
      });
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "agreement");
      const routes = () => wrapper.findAll<HTMLInputElement>('input[placeholder="usage-policy"]');
      await routes()[1].setValue("terms");
      await submit(wrapper);
      expect(showError).toHaveBeenCalledWith(expect.stringContaining("/legal/terms"));
      expect(updateSettings).not.toHaveBeenCalled();

      await openTab(wrapper, "appearance");
      const radius = () => wrapper.get<HTMLInputElement>('[data-test="console-corner-radius"] input[type="range"]');
      await radius().setValue("0");
      await openTab(wrapper, "general");
      await wrapper.get('[data-testid="compact-home-toggle"]').setValue(true);
      await submit(wrapper);
      const general = updateSettings.mock.calls[0][0];
      expect(general.compact_home_enabled).toBe(true);
      for (const key of ["login_agreement_documents", "console_corner_radius", "step_up_enabled", "smtp_host",
        "payment_enabled", "payment_balance_disabled", "affiliate_enabled", "default_balance",
        "openai_fast_policy_settings", "channel_monitor_enabled"]) {
        expect(general).not.toHaveProperty(key);
      }
      await openTab(wrapper, "agreement");
      expect(routes()[1].element.value).toBe("terms");
      await routes()[1].setValue("privacy-policy");
      await submit(wrapper);
      expect(updateSettings.mock.calls[1][0].login_agreement_documents[1].id).toBe("privacy-policy");
      expect(updateSettings.mock.calls[1][0]).not.toHaveProperty("site_name");
      await openTab(wrapper, "appearance");
      expect(radius().element.value).toBe("0");
      await submit(wrapper);
      expect(updateSettings).toHaveBeenLastCalledWith({ console_corner_radius: 0 });
      expect(updateWebSearchEmulationConfig).not.toHaveBeenCalled();
      wrapper.unmount();
    });

    it("binds a pending save to its original tab even after switching and editing another tab", async () => {
      let resolveSave!: (value: unknown) => void;
      updateSettings.mockImplementationOnce(() => new Promise((resolve) => { resolveSave = resolve; }));
      const wrapper = mountView();
      await flushPromises();
      await wrapper.get('[data-testid="compact-home-toggle"]').setValue(true);
      await submit(wrapper);
      await openTab(wrapper, "features");
      const label = wrapper.get<HTMLInputElement>('[data-test="key-recommended-settings"] input[maxlength="20"]');
      await label.setValue("Draft");
      await submit(wrapper);
      expect(updateSettings).toHaveBeenCalledTimes(1);
      resolveSave({ ...baseSettingsResponse, compact_home_enabled: true, key_recommended_label: "Original" });
      await flushPromises();
      expect(label.element.value).toBe("Draft");
      await submit(wrapper);
      expect(updateSettings.mock.calls[1][0].key_recommended_label).toBe("Draft");
      expect(updateSettings.mock.calls[1][0]).not.toHaveProperty("compact_home_enabled");
      expect(updateSettings.mock.calls[1][0]).not.toHaveProperty("payment_balance_disabled");
      wrapper.unmount();
    });

    it("writes both billing mode flags only on selection and lazily loads enabled payment providers", async () => {
      getSettings.mockResolvedValueOnce({ ...baseSettingsResponse, payment_enabled: false, subscription_enabled: false });
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "payment");
      expect(getProviders).not.toHaveBeenCalled();
      await openTab(wrapper, "features");
      await wrapper.get('[role="tabpanel"] select').setValue("subscription_only");
      await submit(wrapper);
      expect(updateSettings).toHaveBeenCalledWith(expect.objectContaining({
        subscription_enabled: true, payment_balance_disabled: true,
      }));
      expect(updateSettings.mock.calls[0][0]).not.toHaveProperty("payment_enabled");
      expect(getProviders).not.toHaveBeenCalled();
      await openTab(wrapper, "payment");
      await wrapper.get('[role="tabpanel"] input.toggle-stub').setValue(true);
      await flushPromises();
      expect(getProviders).toHaveBeenCalledTimes(1);
      await submit(wrapper);
      expect(updateSettings.mock.calls[1][0].payment_enabled).toBe(true);
      expect(updateSettings.mock.calls[1][0]).not.toHaveProperty("payment_balance_disabled");
      wrapper.unmount();
    });

    it("saves only the payment draft when a provider dialog requests its compatibility auto-save", async () => {
      const wrapper = mountView();
      await flushPromises();
      await wrapper.get('[data-testid="compact-home-toggle"]').setValue(true);
      await openTab(wrapper, "payment");
      await wrapper.get('input[placeholder="Sources"]').setValue("Draft");
      const dialog = wrapper.getComponent({ name: "PaymentProviderDialog" });
      dialog.vm.$emit("save", { enabled: false, name: "Example" });
      await flushPromises();
      expect(createProvider).toHaveBeenCalledTimes(1);
      expect(getProviders).toHaveBeenCalledTimes(2);
      expect(updateSettings).toHaveBeenCalledTimes(1);
      expect(Object.keys(updateSettings.mock.calls[0][0]).every((key) => key.startsWith("payment_"))).toBe(true);
      await openTab(wrapper, "general");
      expect(wrapper.get<HTMLInputElement>('[data-testid="compact-home-toggle"]').element.checked).toBe(true);
      wrapper.unmount();
    });

    it("does not use a failed group lookup to reset missing recommendations or subscriptions", async () => {
      getGroups.mockRejectedValueOnce(new Error("offline"));
      getSettings.mockResolvedValueOnce({ ...baseSettingsResponse, channel_monitor_enabled: true });
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "features");
      await wrapper.get('[role="tabpanel"] .toggle-stub').setValue(false);
      await submit(wrapper);
      const patch = updateSettings.mock.calls[0][0];
      expect(patch).not.toHaveProperty("key_recommended_group_ids");
      expect(patch).not.toHaveProperty("default_subscriptions");
      await wrapper.get('[data-test="key-recommended-settings"] [role="alert"] button').trigger("click");
      await flushPromises();
      expect(getGroups).toHaveBeenCalledTimes(2);
      await openTab(wrapper, "users");
      expect(getGroups).toHaveBeenCalledTimes(2);
      await wrapper.get('input[placeholder="1"]').setValue("2");
      await submit(wrapper);
      expect(updateSettings.mock.calls[1][0]).not.toHaveProperty("auth_source_default_email_platform_quotas");
      wrapper.unmount();
    });

    it("retries just the failed independent card and never exposes its uninitialized save action", async () => {
      getPanelRateLimitSettings.mockRejectedValueOnce(new Error("offline"));
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "security");
      expect(wrapper.find('[data-testid="panel-rate-limit-save"]').exists()).toBe(false);
      await wrapper.get('[role="alert"] button').trigger("click");
      await flushPromises();
      expect(getPanelRateLimitSettings).toHaveBeenCalledTimes(2);
      expect(getAdminApiKey).toHaveBeenCalledTimes(1);
      expect(wrapper.get('[data-testid="panel-rate-limit-save"]').exists()).toBe(true);
      expect(updateSettings).not.toHaveBeenCalled();
      wrapper.unmount();
    });
  });

  describe("sensitive settings and step-up", () => {
    it("shares the email switch without submitting the security draft and clears a password only on success", async () => {
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "email");
      const password = () => wrapper.get<HTMLInputElement>('input[autocomplete="new-password"]');
      expect(wrapper.text()).toContain("admin.settings.emailTabDisabledTitle");
      await openTab(wrapper, "security");
      await wrapper.get('[data-testid="email-verification-toggle"]').setValue(true);
      await wrapper.get('[data-testid="wechat-connect-mp-app-secret"]').setValue("draft");
      await openTab(wrapper, "email");
      await password().setValue("edited");
      updateSettings.mockRejectedValueOnce(new Error("failed"));
      await submit(wrapper);
      expect(password().element.value).toBe("edited");
      expect(updateSettings.mock.calls[0][0].smtp_password).toBe("edited");
      expect(updateSettings.mock.calls[0][0]).not.toHaveProperty("email_verify_enabled");
      expect(updateSettings.mock.calls[0][0]).not.toHaveProperty("wechat_connect_mp_app_secret");
      await submit(wrapper);
      expect(password().element.value).toBe("");
      await wrapper.get('[data-testid="subscription-expiry-toggle"]').setValue(false);
      await submit(wrapper);
      expect(updateSettings.mock.calls[2][0]).not.toHaveProperty("smtp_password");
      await openTab(wrapper, "security");
      expect(wrapper.get<HTMLInputElement>('[data-testid="wechat-connect-mp-app-secret"]').element.value).toBe("draft");
      await submit(wrapper);
      expect(updateSettings.mock.calls[3][0].email_verify_enabled).toBe(true);
      expect(updateSettings.mock.calls[3][0]).not.toHaveProperty("smtp_host");
      wrapper.unmount();
    });

    it("keeps fresh security values when saving unrelated settings", async () => {
      getSettings.mockResolvedValueOnce({
        ...baseSettingsResponse,
        totp_encryption_key_configured: true,
        session_binding_enabled: false,
        step_up_enabled: false,
      });
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "security");
      await openTab(wrapper, "general");

      // Simulate another administrator changing the switches after this page loaded.
      let current = {
        ...baseSettingsResponse,
        totp_encryption_key_configured: true,
        totp_enabled: true,
        passkey_enabled: false,
        session_binding_enabled: true,
        step_up_enabled: true,
      };
      updateSettings.mockImplementation(async (payload) => {
        current = { ...current, ...payload };
        return current;
      });
      await wrapper.get('[data-testid="compact-home-toggle"]').setValue(true);
      await submit(wrapper);

      await openTab(wrapper, "security");
      expect(wrapper.get<HTMLInputElement>('[data-testid="totp-toggle"]').element.checked).toBe(true);
      expect(wrapper.get<HTMLInputElement>('[data-testid="passkey-toggle"]').element.checked).toBe(false);
      expect(wrapper.get<HTMLInputElement>('[data-testid="step-up-toggle"]').element.checked).toBe(true);
      await wrapper.get('[data-testid="email-verification-toggle"]').setValue(true);
      await submit(wrapper);

      expect(updateSettings.mock.calls).toEqual([
        [{ compact_home_enabled: true }],
        [{ email_verify_enabled: true }],
      ]);
      expect(getSettings).toHaveBeenCalledTimes(1);
      wrapper.unmount();
    });

    it("keeps the explicit step-up edit through TOTP verification without replaying the unchanged TOTP switch", async () => {
      verifyTotp.mockReset().mockResolvedValue(undefined);
      getSettings.mockResolvedValueOnce({
        ...baseSettingsResponse,
        step_up_enabled: true,
        totp_enabled: true,
        totp_encryption_key_configured: true,
      });
      updateSettings.mockRejectedValueOnce({ reason: "STEP_UP_REQUIRED" });
      const wrapper = mountView(document.body);
      await flushPromises();
      await openTab(wrapper, "security");
      const totp = wrapper.get('[data-testid="totp-toggle"]');
      await totp.setValue(false);
      await totp.setValue(true);
      await wrapper.get('[data-testid="step-up-toggle"]').setValue(false);
      await submit(wrapper);
      expect(updateSettings).toHaveBeenCalledTimes(1);
      expect(fetchPublicSettings).not.toHaveBeenCalled();
      const input = document.querySelector<HTMLInputElement>('input[autocomplete="one-time-code"]');
      expect(input).not.toBeNull();
      input!.value = "0".repeat(6);
      input!.dispatchEvent(new Event("input", { bubbles: true }));
      await flushPromises();
      expect(verifyTotp).toHaveBeenCalledTimes(1);
      expect(updateSettings).toHaveBeenCalledTimes(2);
      expect(updateSettings).toHaveBeenNthCalledWith(1, { step_up_enabled: false });
      expect(updateSettings).toHaveBeenNthCalledWith(2, { step_up_enabled: false });
      expect(fetchPublicSettings).toHaveBeenCalledTimes(1);
      expect(showError).not.toHaveBeenCalled();
      wrapper.unmount();
    });

    it("retries a TOTP switch edit after failure and omits it after success", async () => {
      getSettings.mockResolvedValueOnce({ ...baseSettingsResponse, totp_encryption_key_configured: true });
      updateSettings.mockRejectedValueOnce(new Error("save failed"));
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "security");

      const totp = wrapper.get<HTMLInputElement>('[data-testid="totp-toggle"]');
      await totp.setValue(true);
      await submit(wrapper);
      expect(totp.element.checked).toBe(true);
      await submit(wrapper);
      await wrapper.get('[data-testid="email-verification-toggle"]').setValue(true);
      await submit(wrapper);

      expect(updateSettings.mock.calls).toEqual([
        [{ totp_enabled: true }],
        [{ totp_enabled: true }],
        [{ email_verify_enabled: true }],
      ]);
      wrapper.unmount();
    });

    it("keeps the security draft and stays silent when the TOTP prompt is cancelled", async () => {
      getSettings.mockResolvedValueOnce({ ...baseSettingsResponse, step_up_enabled: true });
      updateSettings.mockRejectedValueOnce({ code: "STEP_UP_REQUIRED" });
      const wrapper = mountView(document.body);
      await flushPromises();
      await openTab(wrapper, "security");
      const toggle = wrapper.get<HTMLInputElement>('[data-testid="step-up-toggle"]');
      await toggle.setValue(false);
      await submit(wrapper);
      const cancel = document.querySelector<HTMLButtonElement>('[role="dialog"] button.btn-secondary');
      expect(cancel).not.toBeNull();
      cancel!.click();
      await flushPromises();
      expect(updateSettings).toHaveBeenCalledTimes(1);
      expect(toggle.element.checked).toBe(false);
      expect(showError).not.toHaveBeenCalled();
      expect(showSuccess).not.toHaveBeenCalled();
      expect(fetchPublicSettings).not.toHaveBeenCalled();
      await submit(wrapper);
      expect(updateSettings).toHaveBeenCalledTimes(2);
      wrapper.unmount();
    });

    it.each([
      ["STEP_UP_ADMIN_API_KEY_FORBIDDEN", "stepUp.adminApiKeyForbidden"],
      ["STEP_UP_TOTP_NOT_ENABLED", "stepUp.notEnabled"],
      ["STEP_UP_ENABLE_REQUIRES_TOTP", "admin.settings.security.stepUpEnableRequiresTotp"],
    ])("handles %s without retrying the write", async (reason, expected) => {
      updateSettings.mockRejectedValueOnce({ reason });
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "security");
      await wrapper.get('[data-testid="step-up-toggle"]').setValue(true);
      await submit(wrapper);
      expect(showError).toHaveBeenCalledWith(expected);
      expect(updateSettings).toHaveBeenCalledTimes(1);
      expect(fetchPublicSettings).not.toHaveBeenCalled();
      wrapper.unmount();
    });
  });

  describe("gateway request boundaries", () => {
    it("preserves legacy gateway fields and does not invent an absent group-tier switch", async () => {
      getSettings.mockResolvedValueOnce({
        ...baseSettingsResponse,
        enable_model_fallback: true,
        openai_fast_policy_settings: { rules: [{ service_tier: "all", action: "pass", scope: "all" }] },
      });
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "gateway");
      const vm = wrapper.vm as unknown as { form: Record<string, unknown> };
      expect(vm.form.enable_model_fallback).toBe(true);
      await wrapper.get('button[title="admin.settings.openaiFastPolicy.removeRule"]').trigger("click");
      await submit(wrapper);
      expect(updateSettings.mock.calls[0][0].openai_fast_policy_settings).toEqual({ rules: [] });
      expect(updateSettings.mock.calls[0][0]).not.toHaveProperty("enable_model_fallback");
      await wrapper.get('[data-testid="group-tier-policies-enabled"]').setValue(true);
      await submit(wrapper);
      expect(updateSettings.mock.calls[1][0].openai_fast_policy_settings.group_tier_policies_enabled).toBe(true);
      await wrapper.get('[data-testid="group-tier-policies-enabled"]').setValue(false);
      await submit(wrapper);
      expect(updateSettings.mock.calls[2][0].openai_fast_policy_settings.group_tier_policies_enabled).toBe(false);
      wrapper.unmount();
    });

    it("does not write pending, failed or unchanged search settings or an omitted Fast policy", async () => {
      let rejectSearch!: (reason: unknown) => void;
      getWebSearchEmulationConfig.mockImplementationOnce(() => new Promise((_, reject) => { rejectSearch = reject; }));
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "gateway");
      const mapping = wrapper.get('[data-testid="grok-cross-client-model-map-toggle"]');
      await mapping.setValue(true);
      await submit(wrapper);
      expect(updateSettings.mock.calls[0][0]).not.toHaveProperty("openai_fast_policy_settings");
      expect(updateSettings.mock.calls[0][0]).not.toHaveProperty("account_scheduling_thresholds");
      expect(updateWebSearchEmulationConfig).not.toHaveBeenCalled();
      rejectSearch({ status: 503 });
      await mapping.setValue(false);
      await flushPromises();
      await submit(wrapper);
      expect(updateWebSearchEmulationConfig).not.toHaveBeenCalled();
      await wrapper.get('[data-testid="web-search-settings"] [role="alert"] button').trigger("click");
      await flushPromises();
      await mapping.setValue(true);
      await submit(wrapper);
      expect(updateSettings).toHaveBeenCalledTimes(3);
      expect(getWebSearchEmulationConfig).toHaveBeenCalledTimes(2);
      expect(updateWebSearchEmulationConfig).not.toHaveBeenCalled();
      expect(listProxies).not.toHaveBeenCalled();
      wrapper.unmount();
    });

    it("loads proxies on demand and validates edited search limits before either request", async () => {
      getWebSearchEmulationConfig.mockRejectedValueOnce({ status: 404 });
      updateWebSearchEmulationConfig.mockImplementation(async (config) => config);
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "gateway");
      const search = wrapper.get('[data-testid="web-search-settings"]');
      await submit(wrapper);
      expect(updateWebSearchEmulationConfig).not.toHaveBeenCalled();
      await search.get(".toggle-stub").setValue(true);
      expect(listProxies).not.toHaveBeenCalled();
      await search.get("button").trigger("click");
      await flushPromises();
      expect(listProxies).toHaveBeenCalledTimes(1);
      const provider = search.get("select");
      expect(provider.get('option[value="searchapi"]').text()).toBe("SearchApi");
      await provider.setValue("searchapi");
      const limit = search.get('input[type="number"]');
      await wrapper.get('[data-testid="grok-cross-client-model-map-toggle"]').setValue(true);
      await limit.setValue("-1");
      await submit(wrapper);
      expect(showError).toHaveBeenCalledWith("admin.settings.webSearchEmulation.quotaLimitMustBePositive");
      expect(updateSettings).not.toHaveBeenCalled();
      expect(updateWebSearchEmulationConfig).not.toHaveBeenCalled();

      await limit.setValue("18");
      await openTab(wrapper, "general");
      await wrapper.get('[data-testid="compact-home-toggle"]').setValue(true);
      await submit(wrapper);
      expect(updateWebSearchEmulationConfig).not.toHaveBeenCalled();
      await openTab(wrapper, "gateway");
      showSuccess.mockClear();
      updateWebSearchEmulationConfig.mockRejectedValueOnce(new Error("failed"));
      await submit(wrapper);
      expect(showSuccess).not.toHaveBeenCalled();
      expect(updateSettings).toHaveBeenLastCalledWith({ grok_cross_client_model_map_enabled: true });
      expect(updateWebSearchEmulationConfig).toHaveBeenCalledWith({
        enabled: true, providers: [expect.objectContaining({ type: "searchapi", quota_limit: 18 })],
      });
      await submit(wrapper);
      expect(showSuccess).toHaveBeenCalledTimes(1);
      await submit(wrapper);
      expect(updateWebSearchEmulationConfig).toHaveBeenCalledTimes(2);
      expect(updateSettings).toHaveBeenCalledTimes(2);
      expect(getWebSearchEmulationConfig).toHaveBeenCalledTimes(1);
      wrapper.unmount();
    });
  });

  it("does not move a fitting strip or oscillate when a narrow strip leaves little room for the edge buttons", async () => {
    const wrapper = mountView();
    await flushPromises();
    const nav = wrapper.get<HTMLElement>('[role="tablist"]').element;
    const users = wrapper.get("#settings-tab-users");
    const scroll = vi.fn();
    let offset = 0;
    let width = 900;
    Object.defineProperties(nav, {
      clientWidth: { get: () => width },
      scrollWidth: { value: 900 },
      scrollLeft: { get: () => offset, set: (n: number) => { offset = n; scroll(n); } },
    });
    nav.style.scrollPaddingLeft = "48px";
    Object.defineProperties(users.element, {
      offsetLeft: { value: 350 },
      offsetWidth: { value: 280 },
    });
    await openTab(wrapper, "users");
    await wrapper.get("#settings-tab-general").trigger("click");
    expect(scroll).not.toHaveBeenCalled();

    width = 320;
    await users.trigger("click");
    expect(offset).toBe(330);
    await users.trigger("click");
    expect(scroll).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });

  it("scrolls the tab strip without changing settings and keeps keyboard selection in view", async () => {
    const wrapper = mountView(document.body);
    await flushPromises();
    const nav = wrapper.get<HTMLElement>('[role="tablist"]');
    const first = nav.get<HTMLButtonElement>("#settings-tab-general");
    const last = nav.get<HTMLButtonElement>("#settings-tab-backup");
    const left = wrapper.get(".scroll-left");
    const right = wrapper.get(".scroll-right");
    Object.defineProperties(nav.element, {
      clientWidth: { value: 320 },
      scrollWidth: { value: 900 },
    });
    Object.defineProperties(last.element, {
      offsetLeft: { value: 800 },
      offsetWidth: { value: 100 },
    });

    await nav.trigger("scroll");
    expect(left.isVisible()).toBe(false);
    expect(right.isVisible()).toBe(true);
    expect(right.attributes("type")).toBe("button");
    await right.trigger("click");
    expect(nav.element.scrollLeft).toBeGreaterThan(0);
    expect(first.attributes("aria-selected")).toBe("true");

    await first.trigger("keydown", { key: "End" });
    expect(document.activeElement).toBe(last.element);
    expect(last.attributes("tabindex")).toBe("0");
    expect(nav.element.scrollLeft).toBe(580);
    expect(left.isVisible()).toBe(true);
    expect(right.isVisible()).toBe(false);
    expect(wrapper.get(".settings-save-dock").isVisible()).toBe(false);

    await last.trigger("keydown", { key: "ArrowRight" });
    expect(document.activeElement).toBe(first.element);
    expect(nav.element.scrollLeft).toBe(0);
    expect(first.attributes("aria-selected")).toBe("true");
    expect(wrapper.get(".settings-save-dock").isVisible()).toBe(true);
    expect(updateSettings).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("defaults missing ticket limits to one without writing them back on unrelated edits", async () => {
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "features");
    const input = wrapper.get<HTMLInputElement>("#ticket-daily-limit");
    expect(input.element.value).toBe("1");
    expect(input.attributes()).toMatchObject({ type: "number", min: "0", max: "100", step: "1" });
    expect(input.element.labels?.[0].textContent).toContain("admin.settings.features.ticketDailyLimit.label");
    expect(wrapper.get(`#${input.attributes("aria-describedby")}`).text()).toContain("ticketDailyLimit.hint");
    await wrapper.get("#key-recommended-label").setValue("Draft");
    await submit(wrapper);
    expect(updateSettings).toHaveBeenCalledWith({ key_recommended_label: "Draft" });
    wrapper.unmount();
  });

  it("preserves unlimited tickets, saves the upper bound and sends explicit zero", async () => {
    getSettings.mockResolvedValue({ ...baseSettingsResponse, ticket_daily_limit: 0 });
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "features");
    const input = wrapper.get<HTMLInputElement>("#ticket-daily-limit");
    expect(input.element.value).toBe("0");
    await input.setValue("100");
    await submit(wrapper);
    expect(updateSettings).toHaveBeenCalledWith({ ticket_daily_limit: 100 });
    await submit(wrapper);
    expect(updateSettings).toHaveBeenCalledTimes(1);
    await input.setValue("0");
    await submit(wrapper);
    expect(updateSettings).toHaveBeenLastCalledWith({ ticket_daily_limit: 0 });
    expect(wrapper.get("#ticket-daily-limit").element).toBe(input.element);
    wrapper.unmount();
  });

  it("blocks empty, fractional and out-of-range ticket limits before saving other fields", async () => {
    getSettings.mockResolvedValue({ ...baseSettingsResponse, ticket_daily_limit: 0 });
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "features");
    const input = wrapper.get<HTMLInputElement>("#ticket-daily-limit");
    await wrapper.get("#key-recommended-label").setValue("Draft");
    for (const value of ["", "1.5", "-1", "101"]) {
      await input.setValue(value);
      expect(input.attributes("aria-invalid")).toBe("true");
      await submit(wrapper);
      expect(showError).toHaveBeenLastCalledWith("admin.settings.features.ticketDailyLimit.rangeError");
      expect(updateSettings).not.toHaveBeenCalled();
    }
    await input.setValue("3");
    await submit(wrapper);
    expect(updateSettings).toHaveBeenCalledWith({ key_recommended_label: "Draft", ticket_daily_limit: 3 });
    wrapper.unmount();
  });

  it("loads and saves the recommended groups of the create-key dialog", async () => {
    getSettings.mockResolvedValue({
      ...baseSettingsResponse,
      key_recommended_group_ids: [2, 5],
      key_recommended_label: "Starter picks",
    });
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "features");
    const vm = wrapper.vm as unknown as { form: Record<string, unknown>; saveSettings: () => Promise<void> };
    expect(wrapper.find('[data-test="key-recommended-settings"]').exists()).toBe(true);
    expect(vm.form.key_recommended_group_ids).toEqual([2, 5]);
    expect(vm.form.key_recommended_label).toBe("Starter picks");
    vm.form.key_recommended_group_ids = [5];
    vm.form.key_recommended_label = "Team picks";
    await vm.saveSettings();
    expect(updateSettings).toHaveBeenCalledWith(expect.objectContaining({
      key_recommended_group_ids: [5],
      key_recommended_label: "Team picks",
    }));
    wrapper.unmount();
  });

  it("defaults the recommended groups to empty and saves them as an empty list", async () => {
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "features");
    const vm = wrapper.vm as unknown as { form: Record<string, unknown>; saveSettings: () => Promise<void> };
    expect(vm.form.key_recommended_group_ids).toEqual([]);
    expect(vm.form.key_recommended_label).toBe("");
    await vm.saveSettings();
    expect(updateSettings).not.toHaveBeenCalled();
    vm.form.key_recommended_group_ids = [3];
    vm.form.key_recommended_label = "Draft";
    await vm.saveSettings();
    vm.form.key_recommended_group_ids = [];
    vm.form.key_recommended_label = "";
    await vm.saveSettings();
    expect(updateSettings).toHaveBeenLastCalledWith(expect.objectContaining({
      key_recommended_group_ids: [],
      key_recommended_label: "",
    }));
    wrapper.unmount();
  });

  it("loads and saves hot channel monitor timing", async () => {
    getSettings.mockResolvedValue({ ...baseSettingsResponse,
      channel_monitor_mode: "v1", channel_monitor_degraded_threshold_seconds: 20,
      channel_monitor_request_timeout_seconds: 60 });
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "features");
    const vm = wrapper.vm as unknown as { form: Record<string, unknown>; saveSettings: () => Promise<void> };
    expect(vm.form.channel_monitor_degraded_threshold_seconds).toBe(20);
    expect(vm.form.channel_monitor_request_timeout_seconds).toBe(60);
    vm.form.channel_monitor_degraded_threshold_seconds = 25;
    vm.form.channel_monitor_request_timeout_seconds = 90;
    await vm.saveSettings();
    expect(updateSettings).toHaveBeenCalledWith(expect.objectContaining({
      channel_monitor_degraded_threshold_seconds: 25,
      channel_monitor_request_timeout_seconds: 90,
    }));
    wrapper.unmount();
  });

  it.each([[0, 60], [20, 20], [20, 301], [1.5, 60], [20, 60.5]])(
    "rejects invalid monitor timing %s/%s before saving", async (yellow, timeout) => {
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "features");
      const vm = wrapper.vm as unknown as { form: Record<string, unknown>; saveSettings: () => Promise<void> };
      vm.form.channel_monitor_degraded_threshold_seconds = yellow;
      vm.form.channel_monitor_request_timeout_seconds = timeout;
      await vm.saveSettings();
      expect(updateSettings).not.toHaveBeenCalled();
      expect(showError).toHaveBeenCalled();
      wrapper.unmount();
    },
  );

  it("saves square console corners with the form and refreshes public settings only after success", async () => {
    const order = ["orders", "purchase", "redeem", "vouchers"];
    getSettings.mockResolvedValue({ ...baseSettingsResponse, console_corner_radius: 12, billing_menu_order: order });
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "appearance");
    const editor = wrapper.get('[data-test="console-corner-radius"]');
    const slider = editor.get<HTMLInputElement>('input[type="range"]');
    expect(slider.element.value).toBe("12");
    await editor.get("button").trigger("click");
    expect(slider.element.value).toBe("8");
    await slider.setValue("0");
    await flushPromises();
    expect(updateSettings).not.toHaveBeenCalled();
    expect(fetchPublicSettings).not.toHaveBeenCalled();
    expect(getSettings).toHaveBeenCalledTimes(1);

    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(updateSettings).toHaveBeenCalledTimes(1);
    expect(updateSettings).toHaveBeenCalledWith(expect.objectContaining({ console_corner_radius: 0 }));
    expect(updateSettings.mock.calls[0][0]).not.toHaveProperty("billing_menu_order");
    expect(fetchPublicSettings).toHaveBeenCalledTimes(1);
    expect(fetchPublicSettings).toHaveBeenCalledWith(true);
    expect(adminSettingsFetch).toHaveBeenCalledTimes(1);
    expect(adminSettingsFetch).toHaveBeenCalledWith(true);
    expect(slider.element.value).toBe("0");
    wrapper.unmount();
  });

  it("loads a zero console radius and keeps unsaved changes local if saving fails", async () => {
    getSettings.mockResolvedValue({ ...baseSettingsResponse, console_corner_radius: 0 });
    updateSettings.mockRejectedValueOnce(new Error("Save failed"));
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "appearance");
    const number = wrapper.get<HTMLInputElement>('[data-test="console-corner-radius"] input[type="number"]');
    expect(number.element.value).toBe("0");
    await number.setValue("16");
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(updateSettings).toHaveBeenCalledWith(expect.objectContaining({ console_corner_radius: 16 }));
    expect(number.element.value).toBe("16");
    expect(fetchPublicSettings).not.toHaveBeenCalled();
    expect(showError).toHaveBeenCalled();
    wrapper.unmount();
  });

  it.each([{}, { console_corner_radius: 17 }, { console_corner_radius: "0" }])(
    "defaults missing or invalid console radius %j without blocking other settings", async (settings) => {
      getSettings.mockResolvedValue({ ...baseSettingsResponse, ...settings });
      const wrapper = mountView();
      await flushPromises();
      await openTab(wrapper, "appearance");
      const slider = wrapper.get<HTMLInputElement>('[data-test="console-corner-radius"] input[type="range"]');
      expect(slider.element.value).toBe("8");
      await openTab(wrapper, "general");
      await wrapper.get('[data-testid="compact-home-toggle"]').setValue(true);
      await wrapper.get("form").trigger("submit");
      await flushPromises();
      expect(updateSettings).toHaveBeenCalledWith(expect.objectContaining({ compact_home_enabled: true }));
      const saved = updateSettings.mock.calls[0][0];
      for (const key of ["console_corner_radius", "console_theme_color", "console_theme_neutral", "user_sidebar_order", "admin_sidebar_order", "custom_menu_items"]) {
        expect(saved).not.toHaveProperty(key);
      }
      wrapper.unmount();
    },
  );

  it("saves just the edited appearance fields, including an explicit false, and keeps the site preview local", async () => {
    const adminOrder = { sections: ["adminResources", "adminCore"] };
    getSettings.mockResolvedValue({ ...baseSettingsResponse, console_theme_mode: "dark", admin_sidebar_order: adminOrder });
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "appearance");
    const panel = wrapper.get('[data-test="site-appearance"]');
    expect(panel.get<HTMLInputElement>('input[value="dark"]').element.checked).toBe(true);
    await panel.get('input[value="ink"]').setValue();
    await panel.get('input[value="system"]').setValue();
    await panel.get('[data-testid="console-theme-customizable-toggle"]').setValue(false);
    expect(updateSettings).not.toHaveBeenCalled();
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(updateSettings).toHaveBeenCalledWith({
      console_theme_color: "ink", console_theme_mode: "system", console_theme_customizable: false,
    });
    expect(fetchPublicSettings).toHaveBeenCalledWith(true);
    wrapper.unmount();
  });

  it("saves just the chosen preset colors and preserves settings when previewing or editing only neutrals", async () => {
    const initial = { ...baseSettingsResponse, console_theme_neutral: "unknown", console_theme_mode: "dark", console_corner_radius: 12 };
    getSettings.mockResolvedValue(initial);
    updateSettings.mockImplementation(async patch => ({ ...initial, ...patch }));
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "appearance");
    const area = wrapper.get('[data-test="site-appearance"]');
    expect(area.get('[data-test="theme-neutrals"] input:checked').attributes("value")).toBe("auto");
    await area.get('[data-preview-mode="light"]').trigger("click");
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(updateSettings).not.toHaveBeenCalled();
    await area.get('[data-preset="graphite"] input').setValue();
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(updateSettings).toHaveBeenLastCalledWith({ console_theme_color: "slate", console_theme_neutral: "graphite" });
    expect(area.get('[data-test="theme-presets"] input:checked').attributes("value")).toBe("preset-graphite");
    await area.get('[data-test="theme-neutrals"] input[value="warm"]').setValue();
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(updateSettings).toHaveBeenLastCalledWith({ console_theme_neutral: "warm" });
    expect(fetchPublicSettings).toHaveBeenCalledTimes(2);
    wrapper.unmount();
  });

  it("loads legacy billing order in the unified editor and saves user and admin orders independently", async () => {
    const initial = ["orders", "purchase", "redeem", "vouchers"];
    getSettings.mockResolvedValue({ ...baseSettingsResponse, billing_menu_order: initial });
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "appearance");
    await wrapper.get('[data-test="sidebar-order-user"]').trigger("click");
    const rows = () => Array.from(document.querySelectorAll<HTMLElement>('[data-sort-section="billing"] [data-sort-item]'));
    expect(rows().slice(0, 3).map(row => row.dataset.sortItem)).toEqual(["/orders", "/invoices", "/purchase"]);
    const purchase = rows()[2];
    for (let i = 0; i < 2; i++) {
      purchase.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true }));
      await flushPromises();
    }
    document.querySelector<HTMLButtonElement>('[data-test="sidebar-order-apply"]')!.click();
    await flushPromises();
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    const saved = updateSettings.mock.calls[0][0];
    expect(saved.billing_menu_order).toEqual(["purchase", "orders", "redeem", "vouchers"]);
    expect(saved.user_sidebar_order.items.billing.slice(0, 3)).toEqual(["/purchase", "/orders", "/invoices"]);
    expect(saved).not.toHaveProperty("admin_sidebar_order");
    wrapper.unmount();
    getSettings.mockResolvedValue({ ...baseSettingsResponse, ...saved });
    const reopened = mountView();
    await flushPromises();
    await openTab(reopened, "appearance");
    await reopened.get('[data-test="sidebar-order-user"]').trigger("click");
    expect(rows()[0].dataset.sortItem).toBe("/purchase");
    reopened.unmount();
  });

  it("loads and saves the open button visibility for each custom menu", async () => {
    const menuItems = [
      { id: "docs", label: "Docs", url: "https://example.com/docs", icon_svg: "", visibility: "user", sort_order: 0 },
      { id: "help", label: "Help", url: "https://example.com/help", icon_svg: "", visibility: "user", sort_order: 1, hide_open_button: true },
    ];
    getSettings.mockResolvedValue({ ...baseSettingsResponse, custom_menu_items: menuItems });
    const wrapper = mountView();
    await flushPromises();

    await openTab(wrapper, "appearance");
    const toggles = wrapper.findAll<HTMLInputElement>('[data-testid="custom-menu-hide-open-button"]');
    expect(toggles.map(toggle => toggle.element.checked)).toEqual([false, true]);
    await toggles[0].setValue(true);
    await toggles[1].setValue(false);
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledWith({
      custom_menu_items: [
        { ...menuItems[0], hide_open_button: true },
        { ...menuItems[1], hide_open_button: false },
      ],
    });
    wrapper.unmount();
  });

  it("submits the compact home page toggle", async () => {
    const wrapper = mountView();
    await flushPromises();

    const toggle = wrapper.get('[data-testid="compact-home-toggle"]');
    expect((toggle.element as HTMLInputElement).checked).toBe(false);

    await toggle.setValue(true);
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({ compact_home_enabled: true }),
    );
  });

  it("renders panel rate limit card and saves settings", async () => {
    getPanelRateLimitSettings.mockClear();
    updatePanelRateLimitSettings.mockClear();
    getPanelRateLimitSettings.mockResolvedValue({
      enabled: true,
      user_rpm: 240,
      heavy_rpm: 60,
      exempt_admin: true,
      public_ip_rpm: 300,
    });
    updatePanelRateLimitSettings.mockImplementation(async (payload) => payload);

    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "security");

    expect(getPanelRateLimitSettings).toHaveBeenCalled();
    expect(wrapper.text()).toContain("admin.settings.panelRateLimit.title");
    expect(wrapper.text()).toContain("admin.settings.panelRateLimit.proxySafeNote");

    const userRpmInput = wrapper.find('[data-testid="panel-rate-limit-user-rpm"]');
    expect(userRpmInput.exists()).toBe(true);
    await userRpmInput.setValue("120");

    const saveButton = wrapper.find('[data-testid="panel-rate-limit-save"]');
    expect(saveButton.exists()).toBe(true);
    await saveButton.trigger("click");
    await flushPromises();

    expect(updatePanelRateLimitSettings).toHaveBeenCalledWith({
      enabled: true,
      user_rpm: 120,
      heavy_rpm: 60,
      exempt_admin: true,
      public_ip_rpm: 300,
    });
    expect(showSuccess).toHaveBeenCalled();
  });

  it("does not render legacy visible payment method controls", async () => {
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "payment");

    expect(wrapper.text()).not.toContain("可见方式");
    expect(wrapper.text()).not.toContain("支付来源");
  });

  it.each([true, false])("only reads after a saved login change loses its response snapshot (read succeeds: %s)", async (available) => {
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "security");
    await wrapper.get('[data-testid="passkey-toggle"]').setValue(false);
    updateSettings.mockResolvedValueOnce({ settings_committed: true, settings_refresh_required: true, changed_keys: ["passkey_enabled"] });
    if (available) getSettings.mockResolvedValueOnce({ ...baseSettingsResponse, passkey_enabled: false });
    else getSettings.mockRejectedValueOnce(new Error("Read unavailable"));
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();
    expect(getSettings).toHaveBeenCalledTimes(2);
    expect(showError).not.toHaveBeenCalled();
    if (!available) {
      expect(wrapper.text()).toContain("设置已保存");
      expect(showSuccess).not.toHaveBeenCalled();
    } else {
      expect(showSuccess).toHaveBeenCalledTimes(1);
    }
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();
    expect(updateSettings).toHaveBeenCalledTimes(1);
  });

  it("shows valid passkey RP configuration and persists the sign-in toggle", async () => {
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "security");

    const settings = wrapper.get('[data-testid="passkey-settings"]');
    const toggle = settings.get('[data-testid="passkey-toggle"]');
    expect(toggle.attributes("disabled")).toBeUndefined();
    expect(settings.text()).toContain("sub3.nebula-spaces.com");
    expect(settings.text()).toContain("https://sub3.nebula-spaces.com");
    expect(settings.text()).not.toContain("webauthn.enabled");

    await toggle.setValue(false);
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledWith({ passkey_enabled: false });

    await toggle.setValue(true);
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();
    expect(updateSettings).toHaveBeenCalledTimes(2);
    expect(updateSettings).toHaveBeenLastCalledWith({ passkey_enabled: true });
  });

  it("人机验证切换到腾讯天御并保存四项配置", async () => {
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "security");

    const masterToggle = wrapper.get('[data-testid="captcha-enabled-toggle"]');
    await masterToggle.setValue(true);
    // 默认选中 Turnstile
    expect(wrapper.text()).toContain("admin.settings.turnstile.siteKey");

    await wrapper.get('[data-testid="captcha-provider-tencent"]').trigger("click");
    await flushPromises();

    const card = wrapper
      .findAll(".card")
      .find((node) => node.text().includes("admin.settings.captcha.title"));
    expect(card).toBeDefined();
    expect(card!.text()).not.toContain("admin.settings.turnstile.siteKey");
    expect(card!.get('a[href="https://console.cloud.tencent.com/captcha"]').exists()).toBe(true);
    expect(card!.get('a[href="https://console.cloud.tencent.com/cam/capi"]').exists()).toBe(true);
    expect(
      card!.get('a[href="https://cloud.tencent.com/document/product/1110/36841"]').exists(),
    ).toBe(true);
    const inputs = card!.findAll("input").filter((input) => input.attributes("type") !== "checkbox");
    await inputs[0]!.setValue("123456789");
    await inputs[1]!.setValue("app-secret-value");
    await inputs[2]!.setValue("cloud-secret-id-value");
    await inputs[3]!.setValue("cloud-secret-key-value");

    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        turnstile_enabled: false,
        tencent_captcha_enabled: true,
        aliyun_captcha_enabled: false,
        tencent_captcha_app_id: "123456789",
        tencent_captcha_app_secret_key: "app-secret-value",
        tencent_captcha_cloud_secret_id: "cloud-secret-id-value",
        tencent_captcha_cloud_secret_key: "cloud-secret-key-value",
        tencent_captcha_region: "cn",
      }),
    );
    for (const input of inputs.slice(1, 4)) {
      expect((input.element as HTMLInputElement).value).toBe("");
    }
    await wrapper.get('[data-testid="tencent-captcha-region-intl"]').trigger("click");
    await submit(wrapper);
    for (const field of ["tencent_captcha_app_secret_key", "tencent_captcha_cloud_secret_id", "tencent_captcha_cloud_secret_key"]) {
      expect(updateSettings.mock.calls[1][0]).not.toHaveProperty(field);
    }
  });

  it("腾讯天御切换到国际站后保存站点并更新控制台入口", async () => {
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "security");

    await wrapper.get('[data-testid="captcha-enabled-toggle"]').setValue(true);
    await wrapper.get('[data-testid="captcha-provider-tencent"]').trigger("click");
    await wrapper.get('[data-testid="tencent-captcha-region-intl"]').trigger("click");

    const card = wrapper
      .findAll(".card")
      .find((node) => node.text().includes("admin.settings.captcha.title"));
    expect(card).toBeDefined();
    expect(card!.get('a[href="https://console.tencentcloud.com/captcha/graphical"]').exists()).toBe(
      true,
    );
    expect(card!.get('a[href="https://console.tencentcloud.com/cam/capi"]').exists()).toBe(true);

    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        tencent_captcha_enabled: true,
        tencent_captcha_region: "intl",
      }),
    );
  });

  it("人机验证切换到阿里云并保存配置", async () => {
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "security");

    const masterToggle = wrapper.get('[data-testid="captcha-enabled-toggle"]');
    await masterToggle.setValue(true);

    await wrapper.get('[data-testid="captcha-provider-aliyun"]').trigger("click");
    await flushPromises();

    const card = wrapper
      .findAll(".card")
      .find((node) => node.text().includes("admin.settings.captcha.title"));
    expect(card).toBeDefined();
    expect(card!.text()).toContain("admin.settings.aliyunCaptcha.region");
    expect(card!.text()).not.toContain("admin.settings.turnstile.siteKey");
    const inputs = card!.findAll("input").filter((input) => input.attributes("type") !== "checkbox");
    await inputs[0]!.setValue("prefix-1");
    await inputs[1]!.setValue("scene-1");
    await inputs[2]!.setValue("ak-id");
    await inputs[3]!.setValue("ak-secret-value");

    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        turnstile_enabled: false,
        tencent_captcha_enabled: false,
        aliyun_captcha_enabled: true,
        aliyun_captcha_prefix: "prefix-1",
        aliyun_captcha_scene_id: "scene-1",
        aliyun_captcha_access_key_id: "ak-id",
        aliyun_captcha_access_key_secret: "ak-secret-value",
        aliyun_captcha_region: "cn",
      }),
    );
  });

  it("关闭人机验证总开关会同时关闭所有服务商", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      tencent_captcha_enabled: true,
      tencent_captcha_app_id: "123456789",
      tencent_captcha_app_secret_key_configured: true,
      tencent_captcha_cloud_secret_id_configured: true,
      tencent_captcha_cloud_secret_key_configured: true,
    });
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "security");

    const masterToggle = wrapper.get('[data-testid="captcha-enabled-toggle"]');
    expect((masterToggle.element as HTMLInputElement).checked).toBe(true);
    // 加载后选中项跟随已启用的服务商
    expect(wrapper.text()).toContain("admin.settings.tencentCaptcha.appId");

    await masterToggle.setValue(false);
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        turnstile_enabled: false,
        tencent_captcha_enabled: false,
        aliyun_captcha_enabled: false,
      }),
    );
  });

  it("disables passkey sign-in when the RP configuration is unavailable", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      passkey_enabled: false,
      passkey_configured: false,
      passkey_rp_id: "",
      passkey_rp_origins: [],
    });
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "security");

    const settings = wrapper.get('[data-testid="passkey-settings"]');
    expect(settings.get('[data-testid="passkey-toggle"]').attributes("disabled")).toBeDefined();
    const status = settings.get('[data-testid="passkey-config-status"]');
    expect(status.text()).toContain(
      "admin.settings.security.passkeyNotConfigured",
    );
    expect(status.text()).toContain("webauthn.enabled");
    expect(status.text()).toContain("webauthn.rp_id");
    expect(status.text()).toContain("webauthn.rp_origins");
    expect(status.text()).toContain("然后重启服务");
  });

  it("loads, edits, validates, and saves forwarded client-IP headers", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      api_key_acl_trust_forwarded_ip: false,
      forwarded_client_ip_headers: ["cf-connecting-ip", "X-Real-IP"],
    });
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "security");

    const card = wrapper
      .findAll(".card")
      .find((node) => node.text().includes("admin.settings.apiKeyAcl.title"));
    expect(card).toBeDefined();
    const toggle = card!.get('input[type="checkbox"]');
    expect((toggle.element as HTMLInputElement).checked).toBe(false);
    expect(card!.find('[data-testid="forwarded-client-ip-headers-input"]').exists()).toBe(false);

    await toggle.setValue(true);
    expect(card!.findAll('[data-testid="forwarded-client-ip-header-tag"]')).toHaveLength(2);
    expect(card!.text()).toContain("Cf-Connecting-Ip");
    expect(card!.text()).toContain("X-Real-Ip");
    showError.mockClear();

    const input = card!.get('[data-testid="forwarded-client-ip-headers-input"]');
    await input.setValue("x-client-ip");
    await input.trigger("keydown", { key: "Enter" });
    await input.setValue("X-CLIENT-IP");
    await input.trigger("keydown", { key: "Enter" });
    await input.setValue("invalid header");
    await input.trigger("keydown", { key: "Enter" });
    expect(showError).toHaveBeenCalledTimes(1);
    expect(card!.findAll('[data-testid="forwarded-client-ip-header-tag"]')).toHaveLength(3);

    const realIpTag = card!
      .findAll('[data-testid="forwarded-client-ip-header-tag"]')
      .find((tag) => tag.text().includes("X-Real-Ip"));
    expect(realIpTag).toBeDefined();
    await realIpTag!.get("button").trigger("click");
    expect(card!.text()).not.toContain("X-Real-Ip");

    await toggle.setValue(false);
    expect(card!.find('[data-testid="forwarded-client-ip-headers-input"]').exists()).toBe(false);
    await toggle.setValue(true);
    expect(card!.text()).toContain("X-Client-Ip");

    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        api_key_acl_trust_forwarded_ip: true,
        forwarded_client_ip_headers: ["Cf-Connecting-Ip", "X-Client-Ip"],
      }),
    );
  });

  it("loads, edits, and saves recharge bonus tiers and the notice", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      payment_recharge_bonus_tiers: [
        { min_amount: 500, bonus_percent: 30 },
        { min_amount: 100, bonus_percent: 20 },
      ],
      payment_recharge_bonus_notice: "满 100 送 20%",
    });
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "payment");

    // 回填按阈值升序，并渲染区间预览（首段为「不赠送」）
    let rows = wrapper.findAll('[data-testid="recharge-bonus-tier-row"]');
    expect(rows).toHaveLength(2);
    const minValue = (row: (typeof rows)[number]) =>
      (row.get('[data-testid="recharge-bonus-tier-min-input"]').element as HTMLInputElement).value;
    expect(minValue(rows[0]!)).toBe("100");
    expect(minValue(rows[1]!)).toBe("500");
    expect(wrapper.get('[data-testid="recharge-bonus-tier-preview"]').text()).toContain(
      "admin.settings.payment.rechargeBonus.previewRangeNone",
    );

    await wrapper.get('[data-testid="recharge-bonus-tier-add"]').trigger("click");
    rows = wrapper.findAll('[data-testid="recharge-bonus-tier-row"]');
    expect(rows).toHaveLength(3);
    expect(rows[2]!.find('[data-testid="recharge-bonus-tier-incomplete"]').exists()).toBe(true);

    // 与已有档位重复的阈值行内报错，改成新阈值后消失
    await rows[2]!.get('[data-testid="recharge-bonus-tier-min-input"]').setValue("100");
    await rows[2]!.get('[data-testid="recharge-bonus-tier-percent-input"]').setValue("25");
    rows = wrapper.findAll('[data-testid="recharge-bonus-tier-row"]');
    expect(rows[2]!.find('[data-testid="recharge-bonus-tier-error"]').exists()).toBe(true);
    await rows[2]!.get('[data-testid="recharge-bonus-tier-min-input"]').setValue("1000");
    rows = wrapper.findAll('[data-testid="recharge-bonus-tier-row"]');
    expect(rows[2]!.find('[data-testid="recharge-bonus-tier-error"]').exists()).toBe(false);

    // 切到折扣模式：百分比 ≥ 100 行内报错，改回 < 100 后消失
    await wrapper.get('[data-testid="recharge-bonus-mode-discount"]').trigger("click");
    rows = wrapper.findAll('[data-testid="recharge-bonus-tier-row"]');
    await rows[2]!.get('[data-testid="recharge-bonus-tier-percent-input"]').setValue("100");
    rows = wrapper.findAll('[data-testid="recharge-bonus-tier-row"]');
    expect(rows[2]!.get('[data-testid="recharge-bonus-tier-error"]').text()).toContain("invalidDiscountPercent");
    await rows[2]!.get('[data-testid="recharge-bonus-tier-percent-input"]').setValue("25");
    rows = wrapper.findAll('[data-testid="recharge-bonus-tier-row"]');
    expect(rows[2]!.find('[data-testid="recharge-bonus-tier-error"]').exists()).toBe(false);
    expect(wrapper.get('[data-testid="recharge-bonus-tier-preview"]').text()).toContain(
      "admin.settings.payment.rechargeBonus.previewRangeDiscount",
    );

    const notice = wrapper.get('[data-testid="recharge-bonus-notice-input"]');
    expect((notice.element as HTMLTextAreaElement).value).toBe("满 100 送 20%");
    await notice.setValue("**新活动**");

    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        payment_recharge_bonus_tiers: [
          { min_amount: 100, bonus_percent: 20 },
          { min_amount: 500, bonus_percent: 30 },
          { min_amount: 1000, bonus_percent: 25 },
        ],
        payment_recharge_bonus_mode: "discount",
        payment_recharge_bonus_notice: "**新活动**",
      }),
    );
  });

  it("drops incomplete recharge bonus rows and submits an empty list when cleared", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      payment_recharge_bonus_tiers: [{ min_amount: 100, bonus_percent: 20 }],
    });
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "payment");

    await wrapper.get('[data-testid="recharge-bonus-tier-remove"]').trigger("click");
    await wrapper.get('[data-testid="recharge-bonus-tier-add"]').trigger("click");
    expect(wrapper.findAll('[data-testid="recharge-bonus-tier-row"]')).toHaveLength(1);

    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({ payment_recharge_bonus_tiers: [] }),
    );
  });

  it("links payment guidance to README sections instead of removed payment docs", async () => {
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "payment");

    const paymentLinks = wrapper
      .findAll("a")
      .filter((node) =>
        ["查看支付配置说明", "查看支持的支付方式"].includes(node.text()),
      );

    expect(paymentLinks).toHaveLength(2);
    expect(paymentLinks[0]?.attributes("href")).toBe(
      "https://github.com/Wei-Shaw/sub2api/blob/main/docs/PAYMENT_CN.md",
    );
    expect(paymentLinks[1]?.attributes("href")).toBe(
      "https://github.com/Wei-Shaw/sub2api/blob/main/docs/PAYMENT_CN.md#支持的支付方式",
    );
    for (const link of paymentLinks) {
      expect(link.attributes("href")).toContain("docs/PAYMENT");
    }
  });

  it("does not submit legacy visible payment method settings", async () => {
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "payment");
    await wrapper.get('input[placeholder="Sources"]').setValue("New prefix");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledTimes(1);
    const payload = updateSettings.mock.calls[0]?.[0];
    expect(payload).not.toHaveProperty("payment_visible_method_alipay_source");
    expect(payload).not.toHaveProperty("payment_visible_method_wxpay_source");
    expect(payload).not.toHaveProperty("payment_visible_method_alipay_enabled");
    expect(payload).not.toHaveProperty("payment_visible_method_wxpay_enabled");
    expect(payload?.payment_paused_usdt_networks).toBeUndefined();
    expect(payload?.payment_usdt_transfer_notice).toBeUndefined();
  });

  it("previews the USDT notice with the draft timeout and only saves explicit edits", async () => {
    getSettings.mockResolvedValue({
      ...baseSettingsResponse, payment_order_timeout_minutes: 17,
      payment_usdt_transfer_notice: "请在 {minutes} 分钟内转账",
    });
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "payment");
    const input = wrapper.get("#usdt-transfer-notice");
    const preview = () => wrapper.get('[data-testid="usdt-notice-preview"]').text();
    const save = async () => {
      await wrapper.get("form").trigger("submit.prevent");
      await flushPromises();
    };
    expect(preview()).toBe("请在 17 分钟内转账");
    const form = (wrapper.vm as unknown as { form: Record<string, unknown> }).form;
    form.payment_order_timeout_minutes = 12;
    await flushPromises();
    expect(preview()).toBe("请在 12 分钟内转账");
    form.payment_order_timeout_minutes = 17;
    await input.setValue("请在 {minute} 分钟内转账");
    expect(input.attributes("aria-invalid")).toBe("true");
    await save();
    expect(updateSettings).not.toHaveBeenCalled();
    await input.setValue("请按收银台数量转账");
    expect(preview()).toBe("请按收银台数量转账");
    await save();
    expect(updateSettings).toHaveBeenLastCalledWith({ payment_usdt_transfer_notice: "请按收银台数量转账" });
    await input.setValue("");
    await save();
    expect(updateSettings).toHaveBeenLastCalledWith({ payment_usdt_transfer_notice: "" });
    expect(preview()).toBe("payment.rechargeQuote.usdt.deadline");
    expect(updateProvider).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("saves only the selected USDT network pause without editing any provider instance", async () => {
    const legacyEnabledTypes = ["usdt_bsc", "usdt_arbitrum", "easypay"];
    getSettings.mockResolvedValue({ ...baseSettingsResponse, payment_enabled_types: legacyEnabledTypes });
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "payment");

    const group = wrapper.get('[aria-label="admin.settings.payment.usdtNetworkCheckout"]');
    const bsc = group.findAll("button").find((button) => button.text() === "USDT · BSC")!;
    const arbitrum = group.findAll("button").find((button) => button.text() === "USDT · Arbitrum")!;
    expect(bsc.attributes("aria-pressed")).toBe("true");
    await bsc.trigger("click");
    expect(bsc.attributes("aria-pressed")).toBe("false");
    expect(arbitrum.attributes("aria-pressed")).toBe("true");
    expect(updateProvider).not.toHaveBeenCalled();
    expect(updateSettings).not.toHaveBeenCalled();

    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();
    expect(updateSettings).toHaveBeenLastCalledWith({ payment_paused_usdt_networks: ["usdt_bsc"] });
    const vm = wrapper.vm as unknown as { form: Record<string, unknown> };
    expect(vm.form.payment_enabled_types).toEqual(legacyEnabledTypes);
    expect(bsc.attributes("aria-pressed")).toBe("false");

    await bsc.trigger("click");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();
    expect(updateSettings).toHaveBeenLastCalledWith(expect.objectContaining({ payment_paused_usdt_networks: [] }));
    expect(updateProvider).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("submits the admin recharge affiliate rebate setting", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      affiliate_enabled: true,
      affiliate_admin_recharge_enabled: false,
    });

    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "features");
    await setToggleByLabel(wrapper, "admin.settings.features.affiliate.adminRechargeRebate", true);
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledTimes(1);
    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        affiliate_admin_recharge_enabled: true,
      }),
    );
  });

  it("submits Anthropic cache TTL injection gateway setting", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      enable_anthropic_cache_ttl_1h_injection: false,
    });

    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "gateway");
    await setToggleByLabel(wrapper, "admin.settings.gatewayForwarding.anthropicCacheTTL1hInjection", true);
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledTimes(1);
    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        enable_anthropic_cache_ttl_1h_injection: true,
      }),
    );
  });

  it("submits message cache_control rewrite gateway setting", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      rewrite_message_cache_control: false,
    });

    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "gateway");
    await setToggleByLabel(wrapper, "admin.settings.gatewayForwarding.rewriteMessageCacheControl", true);
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledTimes(1);
    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        rewrite_message_cache_control: true,
      }),
    );
  });

  it("submits Claude OAuth system prompt injection gateway settings", async () => {
    const blocks = `[{"type":"text","text":"initial block","cache_control":true}]`;
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      enable_claude_oauth_system_prompt_injection: true,
      claude_oauth_system_prompt_blocks: blocks,
    });

    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "gateway");
    await setToggleByLabel(wrapper, "admin.settings.gatewayForwarding.claudeOAuthSystemPromptInjection", false);
    const block = wrapper.get<HTMLTextAreaElement>('textarea[rows="6"]');
    expect(block.element.value).toBe("initial block");
    await block.setValue("custom block");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledTimes(1);
    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        enable_claude_oauth_system_prompt_injection: false,
      }),
    );
    const payload = updateSettings.mock.calls[0][0] as {
      claude_oauth_system_prompt_blocks: string;
    };
    expect(JSON.parse(payload.claude_oauth_system_prompt_blocks)).toEqual([
      {
        enabled: true,
        type: "text",
        text: "custom block",
        cache_control: {
          type: "ephemeral",
          ttl: "5m",
        },
      },
    ]);
  });

  it("submits Antigravity user agent version gateway setting", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      antigravity_user_agent_version: "1.23.1",
    });

    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "gateway");
    await wrapper.get('input[placeholder="admin.settings.gatewayForwarding.antigravityUserAgentVersionPlaceholder"]').setValue("1.23.2");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledTimes(1);
    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        antigravity_user_agent_version: "1.23.2",
      }),
    );
  });

  it("updates provider enablement immediately and reloads providers", async () => {
    const provider = {
      id: 7,
      provider_key: "alipay",
      name: "Official Alipay",
      config: {},
      supported_types: ["alipay"],
      enabled: false,
      payment_mode: "",
      refund_enabled: false,
      allow_user_refund: false,
      limits: "",
      sort_order: 0,
    };
    getProviders.mockReset();
    getProviders
      .mockResolvedValueOnce({ data: [provider] })
      .mockResolvedValueOnce({ data: [{ ...provider, enabled: true }] });
    updateProvider.mockResolvedValue({ data: { ...provider, enabled: true } });

    const PaymentProviderListStub = defineComponent({
      emits: ["toggleField"],
      setup(_, { emit }) {
        return () =>
          h(
            "button",
            {
              class: "provider-toggle-stub",
              onClick: () => emit("toggleField", provider, "enabled"),
            },
            "toggle provider",
          );
      },
    });

    const wrapper = mount(SettingsView, {
      global: {
        provide: { [routeLocationKey]: START_LOCATION },
        stubs: {
          AppLayout: AppLayoutStub,
          RouterLink: RouterLinkStub,
          AdminAccessKeysSettings: true,
          Select: SelectStub,
          Toggle: ToggleStub,
          Icon: true,
          ConfirmDialog: true,
          PaymentProviderList: PaymentProviderListStub,
          PaymentProviderDialog: true,
          GroupBadge: true,
          GroupOptionItem: true,
          ProxySelector: true,
          ImageUpload: ImageUploadStub,
          BackupSettings: true,
        },
      },
    });

    await flushPromises();
    await openTab(wrapper, "payment");
    await wrapper.get(".provider-toggle-stub").trigger("click");
    await flushPromises();

    expect(updateProvider).toHaveBeenCalledWith(7, { enabled: true });
    expect(getProviders).toHaveBeenCalledTimes(2);
  });

  it("renders advanced scheduler copy as local experimental gateway policy", async () => {
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "gateway");

    expect(wrapper.text()).toContain("OpenAI 实验调度策略");
    expect(wrapper.text()).toContain(
      "默认关闭。开启后仅影响本网关在 OpenAI 账号间的实验性调度选择逻辑",
    );
    expect(wrapper.text()).not.toContain("OpenAI 高级调度器");
  });

  it("summarizes target and other-model actions, then switches to all models", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      openai_fast_policy_settings: {
        rules: [
          {
            service_tier: "all",
            action: "filter",
            scope: "all",
            model_whitelist: ["gpt-5.6-sol"],
            fallback_action: "pass",
          },
        ],
      },
    });
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "gateway");

    const summary = wrapper.get('[data-testid="openai-fast-policy-summary-0"]');
    expect(summary.text()).toContain("目标模型");
    expect(summary.text()).toContain("过滤");
    expect(summary.text()).toContain("其他模型");
    expect(summary.text()).toContain("透传");

    await wrapper
      .get(
        '[role="group"][aria-labelledby="openai-fast-policy-models-label-0"] input[type="text"]',
      )
      .setValue("");
    expect(summary.text()).toContain("全部模型");
    expect(summary.text()).toContain("过滤");
    expect(summary.text()).not.toContain("其他模型");
    expect(summary.text()).not.toContain("透传");
  });

  it("loads and saves upstream billing probe settings from the gateway tab", async () => {
    getUpstreamBillingProbeSettings.mockResolvedValueOnce({
      enabled: false,
      interval_minutes: 45,
    });

    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "gateway");

    const card = wrapper.get('[data-testid="upstream-billing-probe-settings"]');
    expect(card.isVisible()).toBe(true);
    expect(card.text()).toContain("上游倍率自动探测");
    expect(
      (card.get('[data-testid="upstream-billing-probe-enabled"]').element as HTMLInputElement)
        .checked,
    ).toBe(false);
    expect(card.find('[data-testid="upstream-billing-probe-interval"]').exists()).toBe(false);

    await card.get('[data-testid="upstream-billing-probe-enabled"]').setValue(true);
    await card.get('[data-testid="upstream-billing-probe-interval"]').setValue(60);
    await card.get('[data-testid="upstream-billing-probe-save"]').trigger("click");
    await flushPromises();

    expect(updateUpstreamBillingProbeSettings).toHaveBeenCalledWith({
      enabled: true,
      interval_minutes: 60,
    });
    expect(showSuccess).toHaveBeenCalledWith("上游倍率自动探测设置已保存");
  });

  it("loads and saves configurable Grok cross-client model mapping", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      grok_default_text_model: "grok-4.1-fast",
      grok_cross_client_model_map_enabled: true,
    });
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "gateway");

    const modelInput = wrapper.get('[data-testid="grok-default-text-model"]');
    const mappingToggle = wrapper.get(
      '[data-testid="grok-cross-client-model-map-toggle"]',
    );
    expect((modelInput.element as HTMLInputElement).value).toBe("grok-4.1-fast");
    expect((mappingToggle.element as HTMLInputElement).checked).toBe(true);

    await modelInput.setValue("grok-custom-text");
    await mappingToggle.setValue(false);
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    const payload = updateSettings.mock.calls.at(-1)?.[0] as Record<string, unknown>;
    expect(payload.grok_default_text_model).toBe("grok-custom-text");
    expect(payload.grok_cross_client_model_map_enabled).toBe(false);
  });

  it("loads and saves the OpenAI Responses first-token metric mode", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      openai_ttft_mode: "visible",
    });
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "gateway");

    const modeSelect = wrapper.get('[data-testid="openai-ttft-mode"]');
    expect((modeSelect.element as HTMLSelectElement).value).toBe("visible");

    await modeSelect.setValue("semantic");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    const payload = updateSettings.mock.calls.at(-1)?.[0] as Record<string, unknown>;
    expect(payload.openai_ttft_mode).toBe("semantic");
  });

  it("loads fail-safe-off Ollama Cloud usage refresh settings and saves an explicit opt-in", async () => {
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "gateway");

    const card = wrapper.get('[data-testid="ollama-cloud-usage-global-settings"]');
    expect(card.isVisible()).toBe(true);
    expect(
      (card.get('[data-testid="ollama-cloud-usage-global-enabled"]').element as HTMLInputElement)
        .checked,
    ).toBe(false);
    expect(card.find('[data-testid="ollama-cloud-usage-global-interval"]').exists()).toBe(false);

    await card.get('[data-testid="ollama-cloud-usage-global-enabled"]').setValue(true);
    await card.get('[data-testid="ollama-cloud-usage-global-debounce"]').setValue(3);
    await card.get('[data-testid="ollama-cloud-usage-global-interval"]').setValue(90);
    await card.get('[data-testid="ollama-cloud-usage-global-save"]').trigger("click");
    await flushPromises();

    expect(updateOllamaCloudUsageSettings).toHaveBeenCalledWith({
      enabled: true,
      interval_minutes: 90,
      debounce_minutes: 3,
    });
  });

  it.each([false, true])("clears the OAuth rate without losing zero (weighted=%s)", async (weighted) => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      openai_low_upstream_rate_priority_enabled: !weighted,
      openai_advanced_scheduler_enabled: weighted,
      openai_oauth_scheduling_rate_multiplier: 0.7,
    });
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "gateway");
    const input = wrapper.get('[data-testid="openai-oauth-scheduling-rate-multiplier"]');
    expect(input.attributes("required")).toBeUndefined();
    await input.setValue("");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();
    expect(updateSettings).toHaveBeenLastCalledWith(expect.objectContaining({
      openai_oauth_scheduling_rate_multiplier: null,
    }));
    await input.setValue("0");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();
    expect(updateSettings).toHaveBeenLastCalledWith(expect.objectContaining({
      openai_oauth_scheduling_rate_multiplier: 0,
    }));
    updateSettings.mockClear();
    await input.setValue("-1");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();
    expect(updateSettings).not.toHaveBeenCalled();
    expect(showError).toHaveBeenCalledWith("OAuth 调度参考倍率必须是非负数字，或留空以使用账号倍率。");
  });

  it("loads and preserves an explicitly cleared OAuth rate", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      openai_advanced_scheduler_enabled: true,
      openai_oauth_scheduling_rate_multiplier: null,
    });
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "gateway");
    const input = wrapper.get<HTMLInputElement>('[data-testid="openai-oauth-scheduling-rate-multiplier"]');
    expect(input.element.value).toBe("");
    await submit(wrapper);
    expect(updateSettings).not.toHaveBeenCalled();
    await input.setValue("0");
    await submit(wrapper);
    await input.setValue("");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();
    expect(updateSettings).toHaveBeenCalledWith(expect.objectContaining({
      openai_oauth_scheduling_rate_multiplier: null,
    }));
  });

  it("places and explains rate controls for both scheduling modes", async () => {
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "gateway");
    expect(
      wrapper.find('[data-testid="openai-oauth-scheduling-rate-multiplier"]').exists(),
    ).toBe(false);

    const lowRateToggle = wrapper.get('[data-testid="openai-low-rate-priority-toggle"]');
    await lowRateToggle.setValue(true);
    const priorityModeText = wrapper.text();
    expect(priorityModeText).toContain(
      "OAuth 账号按此参考倍率参与低倍率优先排序；留空时使用各自的账号倍率。",
    );
    expect(priorityModeText.indexOf("低倍率优先")).toBeLessThan(
      priorityModeText.indexOf("OAuth 调度参考倍率"),
    );
    expect(priorityModeText.indexOf("OAuth 调度参考倍率")).toBeLessThan(
      priorityModeText.indexOf("OpenAI 实验调度策略"),
    );

    const oauthRateInput = wrapper.get(
      '[data-testid="openai-oauth-scheduling-rate-multiplier"]',
    );
    await oauthRateInput.setValue("0.05");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        openai_low_upstream_rate_priority_enabled: true,
        openai_oauth_scheduling_rate_multiplier: 0.05,
      }),
    );

    await wrapper
      .get('[data-testid="openai-advanced-scheduler-toggle"]')
      .setValue(true);
    expect(
      wrapper.find('[data-testid="openai-low-rate-priority-toggle"]').exists(),
    ).toBe(false);
    expect(
      wrapper.find('[data-testid="openai-oauth-scheduling-rate-multiplier"]').exists(),
    ).toBe(true);
    const weightedModeText = wrapper.text();
    expect(weightedModeText).toContain(
      "计算“计费倍率”得分时，OAuth 账号使用此参考倍率；留空时使用各自的账号倍率。",
    );
    expect(weightedModeText).not.toContain(
      "OAuth 账号按此参考倍率参与低倍率优先排序；",
    );
    expect(weightedModeText.indexOf("订阅优先")).toBeLessThan(
      weightedModeText.indexOf("OAuth 调度参考倍率"),
    );
    expect(weightedModeText.indexOf("OAuth 调度参考倍率")).toBeLessThan(
      weightedModeText.indexOf("调度权值覆盖"),
    );
    expect(weightedModeText).toContain("计费倍率");
  });

  it("passes translated upload and remove labels to the payment help image uploader", async () => {
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "payment");

    const imageUploads = wrapper.findAll(".image-upload-stub");
    expect(imageUploads.length).toBeGreaterThan(0);

    const paymentHelpImageUpload = imageUploads.find(
      (node) => node.attributes("data-placeholder") === "admin.settings.payment.helpImagePlaceholder",
    );

    expect(paymentHelpImageUpload).toBeDefined();
    expect(paymentHelpImageUpload?.attributes("data-upload-label")).toBe("上传图片");
    expect(paymentHelpImageUpload?.attributes("data-remove-label")).toBe("移除");
  });

  it("normalizes null supported_types from API so provider card stays visible", async () => {
    // Backend returns null for supported_types when the list is empty
    // (Go nil slice → JSON null). Without normalization, ProviderCard's
    // isSelected() throws TypeError on null.includes(), causing the card
    // to vanish from the list.
    const providerWithNullTypes = {
      id: 42,
      provider_key: "easypay",
      name: "EasyPay",
      config: {},
      supported_types: null as unknown as string[],
      enabled: true,
      payment_mode: "",
      refund_enabled: false,
      allow_user_refund: false,
      limits: "",
      sort_order: 0,
    };
    getProviders.mockReset();
    getProviders.mockResolvedValue({ data: [providerWithNullTypes] });

    let receivedProviders: Array<Record<string, unknown>> = [];
    const PaymentProviderListCapture = defineComponent({
      props: {
        providers: {
          type: Array,
          default: () => [],
        },
      },
      setup(props) {
        receivedProviders = props.providers as Array<Record<string, unknown>>;
        return () => h("div", { class: "provider-list-capture" });
      },
    });

    const wrapper = mount(SettingsView, {
      global: {
        provide: { [routeLocationKey]: START_LOCATION },
        stubs: {
          AppLayout: AppLayoutStub,
          RouterLink: RouterLinkStub,
          AdminAccessKeysSettings: true,
          Select: SelectStub,
          Toggle: ToggleStub,
          Icon: true,
          ConfirmDialog: true,
          PaymentProviderList: PaymentProviderListCapture,
          PaymentProviderDialog: true,
          GroupBadge: true,
          GroupOptionItem: true,
          ProxySelector: true,
          ImageUpload: ImageUploadStub,
          BackupSettings: true,
        },
      },
    });

    await flushPromises();
    await openTab(wrapper, "payment");

    // The provider should still be in the list
    expect(receivedProviders.length).toBe(1);
    // supported_types should be normalized to an empty array, not null
    expect(Array.isArray(receivedProviders[0].supported_types)).toBe(true);
    expect(receivedProviders[0].supported_types).toEqual([]);
  });
});

describe("admin SettingsView wechat connect controls", () => {
  beforeEach(() => {
    getSettings.mockReset();
    updateSettings.mockReset();
    getWebSearchEmulationConfig.mockReset();
    updateWebSearchEmulationConfig.mockReset();
    getAdminApiKey.mockReset();
    getOverloadCooldownSettings.mockReset();
    getRateLimit429CooldownSettings.mockReset();
    updateRateLimit429CooldownSettings.mockReset();
    getStreamTimeoutSettings.mockReset();
    getRectifierSettings.mockReset();
    getBetaPolicySettings.mockReset();
    getGroups.mockReset();
    listProxies.mockReset();
    getProviders.mockReset();
    updateProvider.mockReset();
    createProvider.mockReset();
    deleteProvider.mockReset();
    fetchPublicSettings.mockReset();
    adminSettingsFetch.mockReset();
    showError.mockReset();
    showSuccess.mockReset();

    getSettings.mockResolvedValue({
      ...baseSettingsResponse,
      payment_visible_method_wxpay_source: "official_wxpay",
    });
    updateSettings.mockImplementation(async (payload) => ({
      ...baseSettingsResponse,
      payment_visible_method_wxpay_source: "official_wxpay",
      ...payload,
    }));
    getWebSearchEmulationConfig.mockResolvedValue({
      enabled: false,
      providers: [],
    });
    updateWebSearchEmulationConfig.mockResolvedValue({
      enabled: false,
      providers: [],
    });
    getAdminApiKey.mockResolvedValue({
      exists: false,
      masked_key: "",
    });
    getOverloadCooldownSettings.mockResolvedValue({
      enabled: true,
      cooldown_minutes: 10,
    });
    getRateLimit429CooldownSettings.mockResolvedValue({
      enabled: true,
      cooldown_seconds: 5,
    });
    updateRateLimit429CooldownSettings.mockImplementation(async (payload) => payload);
    getStreamTimeoutSettings.mockResolvedValue({
      enabled: true,
      action: "temp_unsched",
      temp_unsched_minutes: 5,
      threshold_count: 3,
      threshold_window_minutes: 10,
    });
    getRectifierSettings.mockResolvedValue({
      enabled: true,
      thinking_signature_enabled: true,
      thinking_budget_enabled: true,
      apikey_signature_enabled: false,
      apikey_signature_patterns: [],
    });
    getBetaPolicySettings.mockResolvedValue({
      rules: [],
    });
    getGroups.mockResolvedValue([]);
    listProxies.mockResolvedValue({
      items: [],
    });
    getProviders.mockResolvedValue({
      data: [],
    });
    fetchPublicSettings.mockResolvedValue(undefined);
    adminSettingsFetch.mockResolvedValue(undefined);
  });

  it("loads and echoes WeChat Connect fields from the backend payload", async () => {
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "security");

    expect(
      (
        wrapper.get('[data-testid="wechat-connect-mp-app-id"]')
          .element as HTMLInputElement
      ).value,
    ).toBe("wx-app-id-123");
    expect(
      (
        wrapper.get('[data-testid="wechat-connect-open-enabled"]')
          .element as HTMLInputElement
      ).checked,
    ).toBe(false);
    expect(
      (
        wrapper.get('[data-testid="wechat-connect-mp-enabled"]')
          .element as HTMLInputElement
      ).checked,
    ).toBe(true);
    expect(wrapper.find('[data-testid="wechat-connect-scopes"]').exists()).toBe(
      false,
    );
    expect(
      wrapper
        .get('[data-testid="wechat-connect-mp-app-secret"]')
        .attributes("placeholder"),
    ).toContain("密钥已配置");
    expect(
      (
        wrapper.get('[data-testid="wechat-connect-frontend-redirect-url"]')
          .element as HTMLInputElement
      ).value,
    ).toBe("/auth/wechat/callback");
  });

  it("links GitHub OAuth Apps guide to GitHub developer settings", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      github_oauth_enabled: true,
    });

    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "security");

    const link = wrapper.get('[data-testid="github-oauth-apps-guide-link"]');
    expect(link.text()).toContain("OAuth Apps");
    expect(link.attributes("href")).toBe("https://github.com/settings/developers");
    expect(link.attributes("target")).toBe("_blank");
    expect(link.attributes("rel")).toContain("noopener");
  });

  it("saves WeChat Connect fields using the backend contract and clears the secret after save", async () => {
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "security");

    await wrapper
      .get('[data-testid="wechat-connect-mp-app-id"]')
      .setValue("wx-app-id-updated");
    await wrapper
      .get('[data-testid="wechat-connect-mp-app-secret"]')
      .setValue("new-secret");
    await wrapper
      .get('[data-testid="wechat-connect-open-enabled"]')
      .setValue(true);
    await wrapper
      .get('[data-testid="wechat-connect-mp-enabled"]')
      .setValue(true);
    await wrapper
      .get('[data-testid="wechat-connect-redirect-url"]')
      .setValue("https://admin.example.com/api/v1/auth/oauth/wechat/callback");
    await wrapper
      .get('[data-testid="wechat-connect-frontend-redirect-url"]')
      .setValue("/auth/wechat/callback");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalledTimes(1);
    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        wechat_connect_enabled: true,
        wechat_connect_app_id: "wx-app-id-updated",
        wechat_connect_open_enabled: true,
        wechat_connect_mp_enabled: true,
        wechat_connect_mp_app_id: "wx-app-id-updated",
        wechat_connect_mp_app_secret: "new-secret",
        wechat_connect_redirect_url:
          "https://admin.example.com/api/v1/auth/oauth/wechat/callback",
        wechat_connect_frontend_redirect_url: "/auth/wechat/callback",
      }),
    );
    expect(
      (
        wrapper.get('[data-testid="wechat-connect-mp-app-secret"]')
          .element as HTMLInputElement
      ).value,
    ).toBe("");
    expect(
      wrapper
        .get('[data-testid="wechat-connect-mp-app-secret"]')
        .attributes("placeholder"),
    ).toContain("密钥已配置");
  });

  it("collapses auth source defaults until the source is enabled", async () => {
    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "users");

    expect(
      (
        wrapper.get('[data-testid="auth-source-email-enabled"]')
          .element as HTMLInputElement
      ).checked,
    ).toBe(false);
    expect(
      wrapper.find('[data-testid="auth-source-email-panel"]').exists(),
    ).toBe(false);
    expect(wrapper.text()).not.toContain("注册即授权");

    await wrapper
      .get('[data-testid="auth-source-email-enabled"]')
      .setValue(true);

    expect(
      wrapper.find('[data-testid="auth-source-email-panel"]').exists(),
    ).toBe(true);
    expect(wrapper.text()).toContain("首次绑定时授权");
  });

  it("sends only edited OIDC fields and keeps failed mixed edits for retry", async () => {
    const initial = {
      ...baseSettingsResponse,
      oidc_connect_enabled: true,
      oidc_connect_use_pkce: false,
      oidc_connect_validate_id_token: false,
    };
    getSettings.mockResolvedValueOnce(initial);
    updateSettings.mockImplementation(async (patch) => ({ ...initial, ...patch }));

    const wrapper = mountView();

    await flushPromises();
    await openTab(wrapper, "security");
    await wrapper.get('input[placeholder="admin.settings.oidc.providerNamePlaceholder"]').setValue("New provider");
    await wrapper.get('[data-testid="passkey-toggle"]').setValue(false);
    updateSettings.mockRejectedValueOnce({ reason: "OIDC_SETTINGS_CHANGED" });
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    const expected = { oidc_connect_provider_name: "New provider", passkey_enabled: false };
    expect(updateSettings).toHaveBeenCalledWith(expected);
    expect(showSuccess).not.toHaveBeenCalled();
    expect(showError).toHaveBeenCalledWith(expect.stringContaining("OIDC"));
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();
    expect(updateSettings).toHaveBeenNthCalledWith(2, expected);
    await wrapper.get('[data-testid="oidc-connect-use-pkce"]').setValue(true);
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();
    expect(updateSettings).toHaveBeenNthCalledWith(3, { oidc_connect_use_pkce: true });
  });
});

describe("admin SettingsView platform quota matrix", () => {
  beforeEach(() => {
    getSettings.mockReset();
    updateSettings.mockReset();
    getWebSearchEmulationConfig.mockReset();
    updateWebSearchEmulationConfig.mockReset();
    getAdminApiKey.mockReset();
    getOverloadCooldownSettings.mockReset();
    getRateLimit429CooldownSettings.mockReset();
    updateRateLimit429CooldownSettings.mockReset();
    getStreamTimeoutSettings.mockReset();
    getRectifierSettings.mockReset();
    getBetaPolicySettings.mockReset();
    getGroups.mockReset();
    listProxies.mockReset();
    getProviders.mockReset();
    updateProvider.mockReset();
    createProvider.mockReset();
    deleteProvider.mockReset();
    fetchPublicSettings.mockReset();
    adminSettingsFetch.mockReset();
    showError.mockReset();
    showSuccess.mockReset();
    localeRef.value = "zh-CN";

    getSettings.mockResolvedValue({ ...baseSettingsResponse });
    updateSettings.mockImplementation(async (payload) => ({
      ...baseSettingsResponse,
      ...payload,
    }));
    getWebSearchEmulationConfig.mockResolvedValue({ enabled: false, providers: [] });
    updateWebSearchEmulationConfig.mockResolvedValue({ enabled: false, providers: [] });
    getAdminApiKey.mockResolvedValue({ exists: false, masked_key: "" });
    getOverloadCooldownSettings.mockResolvedValue({});
    getRateLimit429CooldownSettings.mockResolvedValue({});
    updateRateLimit429CooldownSettings.mockResolvedValue({});
    getStreamTimeoutSettings.mockResolvedValue({});
    getRectifierSettings.mockResolvedValue({});
    getBetaPolicySettings.mockResolvedValue({});
    getGroups.mockResolvedValue([]);
    listProxies.mockResolvedValue({ items: [] });
    getProviders.mockResolvedValue({ data: [] });
  });

  it("从 baseSettings 加载默认平台配额数据并在 Users tab 渲染 6 平台行", async () => {
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "users");

    expect(getSettings).toHaveBeenCalled();

    const html = wrapper.html();
    // 表格行的平台字段：font-mono 渲染纯英文 platform key
    expect(html).toContain("anthropic");
    expect(html).toContain("openai");
    expect(html).toContain("gemini");
    expect(html).toContain("antigravity");
    expect(html).toContain("typesafe");
  });

  it("保存时 updateSettings payload 应包含嵌套 default_platform_quotas 对象（含全平台）", async () => {
    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "users");

    await submit(wrapper);
    expect(updateSettings).not.toHaveBeenCalled();
    const row = wrapper.findAll("tr").find((item) => item.text().includes("grok"))!;
    await row.get('input[type="number"]').setValue("7");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    expect(updateSettings).toHaveBeenCalled();
    const lastCallArgs = updateSettings.mock.calls.at(-1);
    expect(lastCallArgs).toBeDefined();
    const payload = lastCallArgs![0] as Record<string, unknown>;

    // 应携带嵌套对象，而非扁平字段
    expect(payload).toHaveProperty("default_platform_quotas");
    expect(payload.default_platform_quotas).toMatchObject({ grok: { daily: 7 } });
    const quotas = payload["default_platform_quotas"] as Record<string, unknown>;
    const platforms = ["anthropic", "openai", "gemini", "antigravity", "grok", "typesafe"];
    for (const p of platforms) {
      expect(quotas).toHaveProperty(p);
      const pq = quotas[p] as Record<string, unknown>;
      expect(pq).toHaveProperty("daily");
      expect(pq).toHaveProperty("weekly");
      expect(pq).toHaveProperty("monthly");
    }

    // 不应存在旧扁平字段
    expect(payload).not.toHaveProperty("default_platform_quota_anthropic_daily");
    expect(payload).not.toHaveProperty("default_platform_quota_openai_weekly");
  });

  it("未改配额不回写，编辑单个平台后保留 ollama_cloud/kimi 等新平台（整体替换不丢行）", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      default_platform_quotas: {
        anthropic:   { daily: 5, weekly: null, monthly: null },
        ollama_cloud: { daily: 3, weekly: 30, monthly: 300 },
        kimi:         { daily: 1, weekly: null, monthly: null },
        zhipu:        { daily: null, weekly: 2, monthly: null },
        deepseek:     { daily: null, weekly: null, monthly: 4 },
        minimax:      { daily: 0.5, weekly: null, monthly: null },
        opencode_go:  { daily: 0.6, weekly: 6, monthly: 60 },
      },
    });

    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "users");

    await submit(wrapper);
    expect(updateSettings).not.toHaveBeenCalled();
    const row = wrapper.findAll("tr").find((item) => item.text().includes("grok"))!;
    await row.get('input[type="number"]').setValue("7");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    const payload = updateSettings.mock.calls.at(-1)![0] as Record<string, unknown>;
    expect(payload.default_platform_quotas).toMatchObject({ grok: { daily: 7 } });
    const quotas = payload["default_platform_quotas"] as Record<string, Record<string, unknown>>;

    // 整体替换语义下，这些平台配额行必须原样出现在提交 payload 中
    expect(quotas["ollama_cloud"]).toEqual({ daily: 3, weekly: 30, monthly: 300 });
    expect(quotas["kimi"]).toEqual({ daily: 1, weekly: null, monthly: null });
    expect(quotas["zhipu"]).toEqual({ daily: null, weekly: 2, monthly: null });
    expect(quotas["deepseek"]).toEqual({ daily: null, weekly: null, monthly: 4 });
    expect(quotas["minimax"]).toEqual({ daily: 0.5, weekly: null, monthly: null });
    expect(quotas["opencode_go"]).toEqual({ daily: 0.6, weekly: 6, monthly: 60 });
    // 已知平台不受影响
    expect(quotas["anthropic"]).toEqual({ daily: 5, weekly: null, monthly: null });
  });

  it("加载后 form.default_platform_quotas 含全 6 平台，从嵌套 JSON 正确读取数值", async () => {
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      default_platform_quotas: {
        anthropic: { daily: 5, weekly: null, monthly: null },
        openai:    { daily: null, weekly: 12.5, monthly: null },
        // gemini / antigravity 缺失 → 应被归一化为全 null
      },
    });

    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "users");

    await submit(wrapper);
    expect(updateSettings).not.toHaveBeenCalled();
    const row = wrapper.findAll("tr").find((item) => item.text().includes("grok"))!;
    await row.get('input[type="number"]').setValue("7");
    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    const payload = updateSettings.mock.calls.at(-1)![0] as Record<string, unknown>;
    expect(payload.default_platform_quotas).toMatchObject({ grok: { daily: 7 } });
    const quotas = payload["default_platform_quotas"] as Record<string, Record<string, unknown>>;

    expect(quotas["anthropic"]?.["daily"]).toBe(5);
    expect(quotas["openai"]?.["weekly"]).toBe(12.5);
    // 缺失平台应补全为 null
    expect(quotas["gemini"]).toEqual({ daily: null, weekly: null, monthly: null });
    expect(quotas["antigravity"]).toEqual({ daily: null, weekly: null, monthly: null });
    expect(quotas["typesafe"]).toEqual({ daily: null, weekly: null, monthly: null });
  });

  it("空输入（v-model.number 产出 \"\"）在提交时清洗为 null 而非空字符串", async () => {
    // 模拟后端返回带有 anthropic daily 值的配额
    getSettings.mockResolvedValueOnce({
      ...baseSettingsResponse,
      default_platform_quotas: {
        anthropic: { daily: 10, weekly: null, monthly: null },
        openai:    { daily: null, weekly: null, monthly: null },
        gemini:    { daily: null, weekly: null, monthly: null },
        antigravity: { daily: null, weekly: null, monthly: null },
      },
    });

    const wrapper = mountView();
    await flushPromises();
    await openTab(wrapper, "users");

    // 找到 anthropic daily 输入框并清空（模拟用户删除值）
    const inputs = wrapper.findAll('input[type="number"]');
    const anthropicDailyInput = inputs.find((i) => {
      const parent = i.element.closest("tr");
      return parent?.textContent?.includes("anthropic");
    });

    if (anthropicDailyInput) {
      // 设置为空字符串，模拟 v-model.number 在清空时产出 ""
      await anthropicDailyInput.setValue("");
    }

    await wrapper.find("form").trigger("submit.prevent");
    await flushPromises();

    const payload = updateSettings.mock.calls.at(-1)![0] as Record<string, unknown>;
    const quotas = payload["default_platform_quotas"] as Record<string, Record<string, unknown>>;
    // 不管输入是什么，提交值应为 null（而非 "" 或 NaN）
    expect(quotas["anthropic"]?.["daily"]).toBe(null);
  });
});
