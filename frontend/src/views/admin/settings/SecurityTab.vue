<template>
  <AdminKeySettings />
  <RegistrationSettings />
  <PanelRateLimitSettings />
  <CaptchaSettings />
  <SocialLoginSettings />
  <WeChatSettings />
  <DingTalkSettings />
  <OidcSettings />
</template>

<script setup lang="ts">
import { useSettingsTab } from "./useSettingsTab";
import AdminKeySettings from "./security/AdminKeySettings.vue";
import RegistrationSettings from "./security/RegistrationSettings.vue";
import PanelRateLimitSettings from "./security/PanelRateLimitSettings.vue";
import CaptchaSettings from "./security/CaptchaSettings.vue";
import SocialLoginSettings from "./security/SocialLoginSettings.vue";
import WeChatSettings from "./security/WeChatSettings.vue";
import DingTalkSettings from "./security/DingTalkSettings.vue";
import OidcSettings from "./security/OidcSettings.vue";

const tab = useSettingsTab();
defineExpose(tab);
</script>
