<template>
  <ProbeSettingsCard />
  <OverloadCooldownSettings />
  <RateLimit429CooldownSettings />
  <StreamTimeoutSettings />
  <RectifierSettings />
  <BetaPolicySettings />
  <FastPolicySettings />
  <ClientVersionSettings />
  <UpstreamBillingProbeSettings />
  <OllamaCloudUsageSettings />
  <OpenCodeGoUsageSettings />
  <SchedulingSettings />
  <ForwardingSettings />
  <WebSearchSettings ref="webSearch" />
  <UsageRecordsSettings />
</template>

<script setup lang="ts">
import { ref } from "vue";
import { useSettingsTab } from "./useSettingsTab";
import ProbeSettingsCard from "@/features/sources/accounts/quality/ProbeSettingsCard.vue";
import OverloadCooldownSettings from "./gateway/OverloadCooldownSettings.vue";
import RateLimit429CooldownSettings from "./gateway/RateLimit429CooldownSettings.vue";
import StreamTimeoutSettings from "./gateway/StreamTimeoutSettings.vue";
import RectifierSettings from "./gateway/RectifierSettings.vue";
import BetaPolicySettings from "./gateway/BetaPolicySettings.vue";
import FastPolicySettings from "./gateway/FastPolicySettings.vue";
import ClientVersionSettings from "./gateway/ClientVersionSettings.vue";
import UpstreamBillingProbeSettings from "./gateway/UpstreamBillingProbeSettings.vue";
import OllamaCloudUsageSettings from "./gateway/OllamaCloudUsageSettings.vue";
import OpenCodeGoUsageSettings from "./gateway/OpenCodeGoUsageSettings.vue";
import SchedulingSettings from "./gateway/SchedulingSettings.vue";
import ForwardingSettings from "./gateway/ForwardingSettings.vue";
import WebSearchSettings from "./gateway/WebSearchSettings.vue";
import UsageRecordsSettings from "./gateway/UsageRecordsSettings.vue";

const { form, save: saveGateway } = useSettingsTab();
const webSearch = ref<InstanceType<typeof WebSearchSettings>>();

async function save() {
  const search = webSearch.value?.prepareSave();
  if (search === false || !await saveGateway()) return false;
  if (search) await search();
  return true;
}

defineExpose({ form, save });
</script>
