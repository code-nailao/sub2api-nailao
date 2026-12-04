<template>
  <div
    class="sources-home min-h-screen overflow-x-hidden bg-white text-slate-950 dark:bg-dark-950 dark:text-white"
  >
    <header
      data-testid="home-navbar"
      class="fixed inset-x-0 top-0 z-50 border-b bg-white/90 backdrop-blur-md transition-all duration-300 dark:bg-dark-950/95"
      :class="
        navbarScrolled
          ? 'border-slate-200/70 shadow-sm dark:border-dark-800 dark:shadow-dark-950/40'
          : 'border-slate-100 dark:border-dark-800/70'
      "
    >
      <nav
        class="mx-auto flex h-16 max-w-7xl items-center justify-between px-5 sm:px-6 lg:px-8"
      >
        <a
          :href="mainURL('/home')"
          target="_top"
          class="flex min-w-0 items-center gap-2.5"
        >
          <span
            class="flex h-8 w-8 flex-shrink-0 items-center justify-center overflow-hidden rounded-lg bg-slate-950 shadow-sm dark:bg-white"
          >
            <img
              data-testid="home-logo"
              :src="siteLogo"
              :alt="siteName"
              class="h-full w-full object-cover"
            />
          </span>
          <span
            class="truncate text-lg font-bold tracking-tight text-slate-950 dark:text-white"
            >{{ siteName }}</span
          >
        </a>

        <div class="hidden items-center gap-8 md:flex">
          <a
            :href="mainURL('/home')"
            target="_top"
            class="home-nav-link text-slate-950 dark:text-white"
            >{{ t("home.nav.home") }}</a
          >
          <a
            v-if="sectionVisible.pricing"
            href="#pricing"
            class="home-nav-link"
            >{{ t("home.nav.pricing") }}</a
          >
          <a v-bind="statusLinkBinding" class="home-nav-link">{{ t("home.nav.status") }}</a>
          <a
            v-if="docUrl"
            :href="docUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="home-nav-link"
            >{{ t("home.docs") }}</a
          >
        </div>

        <div class="flex items-center gap-2 sm:gap-3">
          <button
            type="button"
            class="rounded-full p-2 text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-900 dark:text-dark-300 dark:hover:bg-dark-800 dark:hover:text-white"
            :title="isDark ? t('home.switchToLight') : t('home.switchToDark')"
            @click="toggleTheme"
          >
            <Icon v-if="isDark" name="sun" size="sm" />
            <Icon v-else name="moon" size="sm" />
          </button>
          <a
            :href="dashboardTarget"
            target="_top"
            class="home-console-button"
            data-testid="home-dashboard-link"
          >
            {{ dashboardLabel }}
          </a>
        </div>
      </nav>

      <div
        v-if="announcement.enabled && announcement.text"
        class="border-t border-primary-100 bg-primary-50 px-4 py-2.5 text-primary-700 dark:border-primary-500/20 dark:bg-dark-900/95 dark:text-primary-200"
      >
        <div
          class="mx-auto flex max-w-7xl items-center justify-center gap-2 text-[13px] font-medium"
        >
          <Icon
            name="bell"
            size="sm"
            class="text-primary-500 dark:text-primary-400"
          />
          <span>{{ announcement.text }}</span>
        </div>
      </div>
    </header>

    <main>
      <section
        data-testid="home-hero"
        class="hero-bg relative flex min-h-screen min-h-[100svh] items-center overflow-hidden px-5 pb-20 pt-32 sm:px-6 lg:px-8"
      >
        <div
          class="mx-auto grid w-full max-w-7xl grid-cols-1 items-center gap-14 lg:grid-cols-[minmax(0,1.05fr)_minmax(360px,0.95fr)] lg:gap-16"
        >
          <div class="flex flex-col items-start pt-8 lg:pt-0">
            <p class="animate-fade-in-up hero-eyebrow">
              <span class="hero-eyebrow-dot" aria-hidden="true"></span>
              {{ brand.hero_badge }}
            </p>

            <h1 class="animate-fade-in-up delay-100 hero-title">
              {{ heroTitlePrefix
              }}<span class="home-title-accent hero-accent-underline">{{
                heroTitleAccent
              }}</span>
            </h1>

            <p class="animate-fade-in-up delay-200 hero-subtitle">
              {{ brand.hero_subtitle }}
            </p>

            <div class="animate-fade-in-up delay-200 hero-points">
              <span
                v-for="highlight in highlights"
                :key="highlight.label"
                class="hero-point"
              >
                <Icon name="check" size="xs" :stroke-width="3" />
                {{ highlight.label }}
              </span>
            </div>

            <div class="animate-fade-in-up delay-300 hero-actions">
              <component
                :is="'a'"
                v-bind="primaryCtaBinding"
                class="home-hero-primary hero-cta"
              >
                {{ brand.primary_cta_label }}
                <Icon name="arrowRight" size="sm" class="hero-cta-arrow" />
              </component>
              <component
                :is="'a'"
                v-bind="secondaryCtaBinding"
                class="home-hero-secondary hero-cta"
              >
                {{ brand.secondary_cta_label }}
              </component>
            </div>

            <div
              v-if="sectionVisible.contacts"
              class="animate-fade-in-up delay-300 hero-community"
            >
              <component
                v-for="contact in contacts"
                :key="`${contact.name}-${contact.account}`"
                :is="contact.url ? 'a' : 'div'"
                v-bind="
                  contact.url
                    ? {
                        href: contact.url,
                        target: '_blank',
                        rel: 'noopener noreferrer',
                      }
                    : {}
                "
                class="contact-card contact-card-compact group"
              >
                <span
                  class="flex h-10 w-10 items-center justify-center overflow-hidden rounded-full bg-slate-50 text-slate-500 ring-1 ring-slate-100 dark:bg-dark-800 dark:ring-dark-700"
                >
                  <img
                    v-if="contact.logo"
                    :src="contact.logo"
                    :alt="contact.name"
                    class="h-full w-full object-contain"
                  />
                  <Icon v-else name="chat" size="md" />
                </span>
                <span class="min-w-0 flex-1 pr-1">
                  <span
                    class="block truncate text-sm font-bold text-slate-900 dark:text-white"
                    >{{ contact.name }}</span
                  >
                  <span
                    v-if="contact.account"
                    class="block truncate text-xs text-slate-500 dark:text-dark-300"
                    >{{ contact.account }}</span
                  >
                </span>
                <span
                  class="qr-trigger relative flex h-10 w-10 items-center justify-center rounded-lg border border-slate-100 bg-white dark:border-dark-700 dark:bg-dark-900"
                  tabindex="0"
                >
                  <img
                    v-if="contact.qr_image"
                    :src="contact.qr_image"
                    :alt="`${contact.name} QR`"
                    class="h-6 w-6 object-contain opacity-70"
                  />
                  <Icon v-else name="grid" size="lg" class="text-slate-400" />
                  <span
                    v-if="contact.qr_image"
                    class="qr-preview"
                    aria-hidden="true"
                  >
                    <img
                      :src="contact.qr_image"
                      :alt="`${contact.name} QR preview`"
                      class="h-full w-full rounded-xl object-contain"
                    />
                  </span>
                </span>
              </component>
            </div>
          </div>

          <div
            class="animate-fade-in-up delay-200 relative flex w-full justify-center lg:justify-end"
          >
            <span class="signin-halo" aria-hidden="true"></span>
            <div
              ref="signinCardRef"
              class="signin-card relative z-10 flex w-full max-w-[408px] flex-col items-center rounded-[34px] border border-slate-100/80 bg-white p-8 shadow-[0_24px_70px_-24px_rgba(0,0,0,0.16)] dark:border-dark-700/80 dark:bg-dark-900 sm:p-10"
              @mousemove="handleCardMousemove"
              @mouseleave="resetCardSpotlight"
            >
              <span class="signin-card-spot" aria-hidden="true"></span>
              <button
                type="button"
                class="scene relative z-10 mb-9 h-[220px] w-[220px] cursor-pointer overflow-visible"
                aria-label="打开福利中心"
                @mousemove="handleCalendarMousemove"
                @mouseleave="resetCalendarTilt"
                @click="openWelfare"
              >
                <span class="calendar-aura" aria-hidden="true"></span>
                <span
                  class="calendar-shadow absolute -bottom-7 left-1/2 h-9 w-44 -translate-x-1/2 scale-y-50 rounded-[100%] bg-primary-500/25 blur-xl"
                ></span>
                <span
                  ref="calendarPressWrapRef"
                  class="calendar-press-wrap block h-full w-full"
                >
                  <span
                    ref="calendarRef"
                    class="calendar-3d block h-full w-full"
                  >
                    <span
                      class="absolute inset-x-1 bottom-0 top-[30%] rounded-[26px]"
                      style="
                        transform: translateZ(-12px);
                        background: linear-gradient(
                          to bottom,
                          var(--color-primary-800),
                          #d9cbb4
                        );
                      "
                    ></span>
                    <span
                      class="absolute inset-x-2 bottom-0 top-[30%] rounded-[26px] shadow-md"
                      style="
                        transform: translateZ(-20px);
                        background: linear-gradient(
                          to bottom,
                          var(--color-primary-900),
                          #cbbda6
                        );
                      "
                    ></span>
                    <span
                      class="absolute inset-0 flex rotate-y-back flex-col overflow-hidden rounded-[26px] border border-slate-200 bg-white shadow-2xl dark:border-dark-700 dark:bg-dark-900"
                    >
                      <span
                        class="flex h-[30%] items-start justify-around bg-gradient-to-b from-primary-700 to-primary-600 px-6 pt-3 shadow-inner"
                      >
                        <span
                          class="-mt-5 h-8 w-3 rounded-full border-2 border-white/60 bg-gradient-to-b from-slate-200 to-slate-300"
                        ></span>
                        <span
                          class="-mt-5 h-8 w-3 rounded-full border-2 border-white/60 bg-gradient-to-b from-slate-200 to-slate-300"
                        ></span>
                      </span>
                      <span
                        class="flex h-[70%] items-center justify-center bg-primary-50/70 dark:bg-primary-950/30"
                      >
                        <span
                          class="text-3xl font-black italic text-primary-500"
                          >S</span
                        >
                      </span>
                    </span>
                    <span class="calendar-face absolute inset-0">
                      <span class="calendar-band">
                        <span class="calendar-band-month"
                          >{{ today.year }} · {{ today.month }}月</span
                        >
                        <span class="calendar-band-day">{{
                          today.weekday
                        }}</span>
                      </span>
                      <span class="calendar-body">
                        <span class="calendar-under" aria-hidden="true">
                          <span class="calendar-under-stamp">
                            <Icon
                              name="check"
                              size="xl"
                              :stroke-width="4"
                            />
                          </span>
                          <span class="calendar-under-label">TODAY</span>
                        </span>
                        <span class="calendar-sheet">
                          <span class="calendar-date">{{ today.day }}</span>
                          <span class="calendar-date-label">TODAY</span>
                          <span class="calendar-dots">
                            <i
                              v-for="(label, index) in weekLabels"
                              :key="label"
                              :class="{ 'is-today': index === today.weekIndex }"
                              >{{ label }}</i
                            >
                          </span>
                        </span>
                      </span>
                    </span>
                    <span class="calendar-ring calendar-ring-left"></span>
                    <span class="calendar-ring calendar-ring-right"></span>
                    <span
                      ref="badgeRef"
                      class="check-badge"
                      style="transform: translateZ(38px)"
                    >
                      <span class="badge-ripple"></span>
                      <span class="badge-ripple badge-ripple-2"></span>
                      <Icon
                        name="check"
                        size="xl"
                        :stroke-width="4"
                        class="text-slate-900"
                      />
                    </span>
                    <span class="confetti-layer" aria-hidden="true">
                      <i
                        v-for="piece in confetti"
                        :key="piece.id"
                        :style="piece.style"
                      ></i>
                    </span>
                    <Icon
                      name="sparkles"
                      size="lg"
                      class="calendar-float calendar-float-a text-primary-300 drop-shadow-sm"
                      style="transform: translateZ(22px)"
                    />
                    <Icon
                      name="sparkles"
                      size="sm"
                      class="calendar-float calendar-float-b text-primary-200 drop-shadow-sm"
                      style="transform: translateZ(-10px)"
                    />
                    <span class="calendar-spark calendar-spark-a" aria-hidden="true"></span>
                    <span class="calendar-spark calendar-spark-b" aria-hidden="true"></span>
                  </span>
                </span>
              </button>

              <div class="mb-2 flex items-center gap-2.5">
                <h3
                  class="text-2xl font-bold text-slate-900 dark:text-white"
                >
                  每日签到
                </h3>
                <span class="signin-today-pill">
                  <span class="signin-today-dot"></span>
                  TODAY
                </span>
              </div>
              <p
                class="mb-8 text-center text-[15px] text-slate-500 dark:text-dark-300"
              >
                签到与活动统一在福利中心查看
              </p>
              <a
                id="sign-in-btn"
                :href="mainURL(config.welfare_path)"
                target="_top"
                class="sign-in-button group text-center"
              >
                <span
                  class="relative z-10 flex items-center justify-center gap-2"
                >
                  前往福利中心
                  <Icon
                    name="arrowRight"
                    size="sm"
                    class="signin-button-arrow"
                  />
                </span>
                <span
                  class="button-shimmer absolute top-0 -left-[100%] h-full w-1/2 skew-x-[-20deg] bg-gradient-to-r from-transparent via-white/20 to-transparent"
                ></span>
              </a>
              <p class="mt-4 text-[13px] text-slate-400 dark:text-dark-400">
                活动详情以福利中心为准
              </p>
            </div>
          </div>
        </div>
      </section>

      <section
        v-if="showExperienceSection"
        id="experience"
        ref="experienceSectionRef"
        class="home-reveal-section border-t border-slate-100 bg-[#FAFAFA] py-24 dark:border-dark-800 dark:bg-dark-900/40"
        :class="sectionRevealClass(experienceVisible)"
      >
        <div class="mx-auto max-w-7xl px-5 sm:px-6 lg:px-8">
          <div
            v-if="sectionVisible.features"
            class="grid grid-cols-1 gap-6 md:grid-cols-2 lg:grid-cols-4"
          >
            <article
              v-for="(feature, index) in brand.features"
              :key="`${feature.icon}-${feature.title}`"
              class="home-reveal-item group rounded-2xl border border-slate-200/70 bg-white p-8 shadow-sm transition-all duration-300 hover:border-primary-200 hover:shadow-lg hover:shadow-primary-500/5 dark:border-dark-700 dark:bg-dark-800/70 dark:hover:border-primary-800"
              :class="
                itemRevealClass(experienceVisible, Math.min(index + 1, 3))
              "
            >
              <div
                class="mb-6 flex h-12 w-12 items-center justify-center rounded-xl border border-slate-100 bg-slate-50 transition-all duration-300 group-hover:border-primary-100 group-hover:bg-primary-50 dark:border-dark-700 dark:bg-dark-900 dark:group-hover:border-primary-800 dark:group-hover:bg-primary-950/40"
              >
                <Icon
                  :name="feature.icon"
                  size="lg"
                  class="text-slate-800 transition-colors group-hover:text-primary-600 dark:text-white dark:group-hover:text-primary-300"
                />
              </div>
              <h3
                class="mb-3 text-lg font-semibold text-slate-950 dark:text-white"
              >
                {{ feature.title }}
              </h3>
              <p
                class="text-sm leading-relaxed text-slate-500 dark:text-dark-300"
              >
                {{ feature.description }}
              </p>
            </article>
          </div>

        </div>
      </section>

      <section
        v-if="sectionVisible.pricing"
        id="pricing"
        ref="pricingSectionRef"
        class="home-reveal-section mx-auto max-w-7xl px-5 py-20 sm:px-6 lg:px-8"
        :class="sectionRevealClass(pricingVisible)"
      >
        <div
          class="home-reveal-item mb-12 text-center"
          :class="itemRevealClass(pricingVisible, 0)"
        >
          <h2
            class="mb-4 text-3xl font-bold tracking-normal text-slate-950 dark:text-white sm:text-4xl"
          >
            {{ t("home.pricing.title") }}
          </h2>
        </div>

        <div
          class="home-reveal-item"
          :class="itemRevealClass(pricingVisible, 1)"
        >
          <p class="mb-3 text-xs text-slate-500 dark:text-dark-300 sm:hidden">
            左右滑动查看完整价格
          </p>
          <PricingPlaza>
            <template #fallback>
              <div
                class="overflow-hidden rounded-xl border border-slate-200/70 bg-[#F8F9FA] p-4 shadow-sm dark:border-dark-700 dark:bg-dark-900 sm:p-8"
              >
                <div class="overflow-x-auto">
                  <table class="w-full min-w-[900px] border-collapse text-left">
              <thead>
                <tr class="border-b border-slate-200/80 dark:border-dark-700">
                  <th
                    v-for="heading in pricingHeadings"
                    :key="heading"
                    class="px-4 py-4 text-[15px] font-semibold text-slate-900 dark:text-white"
                  >
                    {{ heading }}
                  </th>
                </tr>
              </thead>
              <tbody class="text-[15px] text-slate-700 dark:text-dark-200">
                <tr
                  v-for="row in pricingRows"
                  :key="`${row.model}-${row.spec}-${row.input}-${row.output}`"
                  class="border-b border-slate-200/60 transition-colors last:border-0 hover:bg-black/[0.02] dark:border-dark-700 dark:hover:bg-white/[0.03]"
                >
                  <td
                    class="px-4 py-5 font-medium text-slate-900 dark:text-white"
                  >
                    {{ row.model }}
                    <span
                      v-if="row.spec"
                      class="ml-1 inline-flex rounded border border-slate-200 bg-slate-100 px-1.5 py-0.5 text-[11px] font-mono font-medium text-slate-500 dark:border-dark-700 dark:bg-dark-800 dark:text-dark-300"
                      >{{ row.spec }}</span
                    >
                  </td>
                  <td class="px-4 py-5">{{ row.group }}</td>
                  <td class="px-4 py-5">{{ row.multiplier }}</td>
                  <td class="px-4 py-5">{{ row.input }}</td>
                  <td class="px-4 py-5">{{ row.output }}</td>
                  <td class="px-4 py-5">{{ row.official }}</td>
                  <td class="px-4 py-5">
                    <span
                      class="rounded-md border border-primary-200 bg-primary-50 px-2.5 py-1 text-xs font-medium tracking-wide text-primary-700 dark:border-primary-800 dark:bg-primary-950/40 dark:text-primary-200"
                      >{{ row.discount }}</span
                    >
                  </td>
                </tr>
                    </tbody>
                  </table>
                </div>
              </div>
            </template>
          </PricingPlaza>
        </div>
      </section>
    </main>

    <footer
      id="status"
      ref="statusSectionRef"
      class="home-reveal-section border-t border-slate-200 bg-[#FAFAFA] dark:border-dark-800 dark:bg-dark-900/40"
      :class="sectionRevealClass(statusVisible)"
    >
      <div class="mx-auto max-w-[1200px] px-5 pb-12 pt-16 sm:px-6">
        <div
          class="home-reveal-item grid grid-cols-2 gap-x-4 gap-y-12 md:grid-cols-3 lg:grid-cols-6"
          :class="itemRevealClass(statusVisible, 0)"
        >
          <div v-for="group in visibleFooterGroups" :key="group.title">
            <h4 class="mb-6 text-sm font-bold text-slate-900 dark:text-white">
              {{ group.title }}
            </h4>
            <ul class="space-y-4 text-[14px] text-slate-500 dark:text-dark-300">
              <li
                v-for="link in group.links"
                :key="`${group.title}-${link.label}`"
              >
                <component
                  :is="'a'"
                  v-bind="footerLinkBinding(link.url)"
                  class="transition-colors hover:text-primary-600 dark:hover:text-primary-300"
                >
                  {{ link.label }}
                </component>
              </li>
            </ul>
          </div>
        </div>

        <div
          class="home-reveal-item mt-20 flex flex-col gap-4 border-t border-slate-200 pt-8 text-xs text-slate-400 dark:border-dark-700 sm:flex-row sm:items-center sm:justify-between"
          :class="itemRevealClass(statusVisible, 1)"
        >
          <p>
            © {{ currentYear }} {{ siteName }}.
            {{ t("home.footer.allRightsReserved") }}
          </p>
          <div class="flex gap-4">
            <a
              :href="defaultTelegramUrl"
              target="_blank"
              rel="noopener noreferrer"
              class="hover:text-primary-600 dark:hover:text-primary-300"
              >Telegram</a
            >
            <a
              v-if="docUrl"
              :href="docUrl"
              target="_blank"
              rel="noopener noreferrer"
              class="hover:text-primary-600 dark:hover:text-primary-300"
              >{{ t("home.docs") }}</a
            >
          </div>
        </div>
      </div>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import Icon from "./Icon.vue";
import PricingPlaza from "./PricingPlaza.vue";
import { appearance } from "../../../sources-brand/appearance";
import { useScrollReveal } from "./useScrollReveal";
import type { HomeConfig } from "./types";
const props = defineProps<{ config: HomeConfig; mainOrigin: string }>();
const brand = computed(() => props.config.brand);
const config = computed(() => props.config);
const theme = appearance();
const isDark = ref(theme.state.isDark);
const unsubscribeTheme = theme.subscribe(state => { isDark.value = state.isDark; });
onBeforeUnmount(unsubscribeTheme);
const navbarScrolled = ref(false);
const signinCardRef = ref<HTMLElement | null>(null);
const calendarPressWrapRef = ref<HTMLElement | null>(null);
const calendarRef = ref<HTMLElement | null>(null);
const badgeRef = ref<HTMLElement | null>(null);
const experienceSectionRef = ref<HTMLElement | null>(null);
const pricingSectionRef = ref<HTMLElement | null>(null);
const statusSectionRef = ref<HTMLElement | null>(null);
const { isVisible: experienceVisible } = useScrollReveal(experienceSectionRef);
const { isVisible: pricingVisible } = useScrollReveal(pricingSectionRef, { threshold: 0 });
const { isVisible: statusVisible } = useScrollReveal(statusSectionRef);
const siteName = computed(() => props.config.site_name);
const siteLogo = computed(() =>
  isDark.value ? props.config.logo_dark : props.config.logo_light,
);
const docUrl = computed(() => props.config.doc_url);
const announcement = computed(() => brand.value.announcement);
const highlights = computed(() => brand.value.highlights);
const contacts = computed(() => brand.value.contacts);
const sectionVisible = computed(() => brand.value.sections);
// 体验区现在只剩 4 张功能卡：统计数字与标题已下线，但 stats 数据仍保留在存储里。
const showExperienceSection = computed(() => sectionVisible.value.features);
const visibleFooterGroups = computed(() => brand.value.footer_groups);
const pricingHeadings = computed(() => brand.value.pricing_table.headings);
const pricingRows = computed(() => brand.value.pricing_table.rows);
const defaultTelegramUrl = computed(
  () => contacts.value.find((c) => c.name.includes("Telegram"))?.url || "",
);
const heroTitleAccent = computed(() =>
  brand.value.hero_title.endsWith("一键接入") ? "一键接入" : "",
);
const heroTitlePrefix = computed(() =>
  heroTitleAccent.value
    ? brand.value.hero_title.slice(0, -4)
    : brand.value.hero_title,
);
const currentYear = new Date().getFullYear();
const now = new Date();
const weekLabels = ["一", "二", "三", "四", "五", "六", "日"];
const today = {
  year: now.getFullYear(),
  month: now.getMonth() + 1,
  day: String(now.getDate()).padStart(2, "0"),
  weekday: ["周日", "周一", "周二", "周三", "周四", "周五", "周六"][
    now.getDay()
  ],
  weekIndex: (now.getDay() + 6) % 7,
};
// 装饰性纸屑：位置固定为扇形，避免每次重渲染跳动。
const confetti = Array.from({ length: 20 }, (_, index) => {
  const angle = (index / 20) * Math.PI * 2 + 0.3;
  const distance = 48 + (index % 5) * 15;
  return {
    id: index,
    style: {
      "--tx": `${Math.cos(angle) * distance}px`,
      "--ty": `${Math.sin(angle) * distance * 0.82 - 18}px`,
      "--rot": `${(index % 2 === 0 ? 1 : -1) * (90 + index * 17)}deg`,
      "--delay": `${(index % 4) * 18}ms`,
      "--confetti-color": [
        "#f2c14e",
        "#ffe7a3",
        "#e0a93b",
        "#8ecae6",
        "#fff7e6",
      ][index % 5],
    },
  };
});
const dashboardTarget = computed(() => mainURL("/dashboard"));
const dashboardLabel = "控制台";
const text: Record<string, string> = {
  "home.nav.home": "首页",
  "home.nav.pricing": "价格",
  "home.nav.status": "服务状态",
  "home.docs": "文档",
  "home.switchToLight": "切换浅色",
  "home.switchToDark": "切换深色",
  "home.footer.allRightsReserved": "保留所有权利。",
  "home.pricing.title": "透明定价",
};
const t = (key: string) => text[key] || key;
function mainURL(path: string) {
  return new URL(path || "/dashboard", props.mainOrigin).href;
}
function linkBinding(path: string) {
  return path.startsWith("#")
    ? { href: path }
    : { href: mainURL(path), target: "_top", rel: "noopener" };
}
const primaryCtaBinding = computed(() =>
  linkBinding(brand.value.primary_cta_url || "/dashboard"),
);
const secondaryCtaBinding = computed(() =>
  linkBinding(brand.value.secondary_cta_url || "#pricing"),
);
const footerLinkBinding = linkBinding;
const statusLinkBinding = computed(() =>
  linkBinding(props.config.status_url || "#status"),
);
function openWelfare() {
  window.open(mainURL(props.config.welfare_path), "_top");
}
function toggleTheme() { theme.toggleDark(); }
const sectionRevealClass = (visible: boolean) =>
  visible ? "home-reveal-visible" : "home-reveal-hidden";
const itemRevealClass = (visible: boolean, index: number) => [
  sectionRevealClass(visible),
  `home-reveal-delay-${index}`,
];
function handleCalendarMousemove(event: MouseEvent) {
  const el = calendarPressWrapRef.value;
  if (!el) return;
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
  el.style.setProperty(
    "--tilt-x",
    `${(-(event.clientY - rect.top - rect.height / 2) / (rect.height / 2)) * 18}deg`,
  );
  el.style.setProperty(
    "--tilt-y",
    `${((event.clientX - rect.left - rect.width / 2) / (rect.width / 2)) * 18}deg`,
  );
  el.classList.add("is-tracking");
}
function handleCardMousemove(event: MouseEvent) {
  const el = signinCardRef.value;
  if (!el) return;
  const rect = el.getBoundingClientRect();
  el.style.setProperty("--spot-x", `${event.clientX - rect.left}px`);
  el.style.setProperty("--spot-y", `${event.clientY - rect.top}px`);
}
function resetCardSpotlight() {
  const el = signinCardRef.value;
  if (!el) return;
  el.style.setProperty("--spot-x", "50%");
  el.style.setProperty("--spot-y", "0px");
}
function resetCalendarTilt() {
  const el = calendarPressWrapRef.value;
  if (!el) return;
  el.style.setProperty("--tilt-x", "0deg");
  el.style.setProperty("--tilt-y", "0deg");
  el.classList.remove("is-tracking");
}
function updateNavbarState() {
  navbarScrolled.value = window.scrollY > 20;
}
onMounted(() => {
  updateNavbarState();
  window.addEventListener("scroll", updateNavbarState, { passive: true });
});
onBeforeUnmount(() => window.removeEventListener("scroll", updateNavbarState));
</script>
<style scoped>
.home-title-accent {
  color: var(--color-primary-600);
}

.dark .home-title-accent {
  color: var(--color-primary-400);
}

/* Hero 三版对比：A 精修现状 / B 编辑大字 / C 极简海报 */
.hero-eyebrow {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  margin-bottom: 26px;
  padding: 7px 14px 7px 11px;
  border: 1px solid color-mix(in srgb, var(--color-primary-200) 70%, transparent);
  border-radius: 999px;
  background: color-mix(in srgb, var(--color-primary-50) 62%, transparent);
  color: var(--color-primary-700);
  font-size: 13px;
  font-weight: 600;
  line-height: 1.2;
}

.dark .hero-eyebrow {
  border-color: color-mix(in srgb, var(--color-primary-700) 45%, transparent);
  background: color-mix(in srgb, var(--color-primary-950) 55%, transparent);
  color: var(--color-primary-200);
}

.hero-eyebrow-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  background: var(--color-primary-500);
  box-shadow: 0 0 0 4px
    color-mix(in srgb, var(--color-primary-500) 16%, transparent);
}

.hero-title {
  @apply mb-5 text-[42px] font-extrabold leading-[1.1] tracking-tight text-slate-950 dark:text-white sm:text-[52px] xl:text-[60px];
}

@media (max-width: 639px) {
  .hero-title {
    font-size: 38px;
    line-height: 1.16;
  }

  .hero-title .hero-accent-underline {
    display: block;
    margin-top: 2px;
  }
}

.hero-accent-underline {
  position: relative;
  z-index: 0;
  padding: 0 0.04em;
}

.hero-accent-underline::after {
  content: "";
  position: absolute;
  left: 1%;
  right: 0.5%;
  bottom: 0.06em;
  z-index: -1;
  height: 0.26em;
  border-radius: 999px;
  background: linear-gradient(
    90deg,
    color-mix(in srgb, var(--color-primary-400) 30%, transparent),
    color-mix(in srgb, var(--color-primary-500) 42%, transparent)
  );
  transform: rotate(-1.2deg);
}

.dark .hero-accent-underline::after {
  background: linear-gradient(
    90deg,
    color-mix(in srgb, var(--color-primary-500) 34%, transparent),
    color-mix(in srgb, var(--color-primary-400) 26%, transparent)
  );
}

.hero-subtitle {
  @apply mb-7 max-w-xl text-lg font-medium leading-relaxed text-slate-600 dark:text-dark-200 sm:text-xl;
}

.hero-points {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 22px;
  margin-bottom: 34px;
}

.hero-point {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: #64748b;
  font-size: 13.5px;
  font-weight: 500;
}

.hero-point :deep(svg) {
  color: var(--color-primary-500);
}

.dark .hero-point {
  color: #94a3b8;
}

.hero-actions {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 12px;
  width: 100%;
  margin-bottom: 34px;
}

@media (min-width: 640px) {
  .hero-actions {
    width: auto;
    flex-direction: row;
    align-items: center;
  }
}

.hero-cta-arrow {
  transition: transform 0.25s ease;
}

.home-hero-primary:hover .hero-cta-arrow {
  transform: translateX(3px);
}

.hero-community {
  display: flex;
  flex-direction: column;
  gap: 12px;
  width: 100%;
}

@media (min-width: 640px) {
  .hero-community {
    flex-direction: row;
    width: auto;
  }
}

.contact-card.contact-card-compact {
  @apply p-3.5;
}

.home-nav-link {
  @apply text-sm font-medium text-slate-500 transition-colors hover:text-primary-600 dark:text-dark-300 dark:hover:text-primary-300;
}

.home-console-button {
  @apply inline-flex items-center rounded-full border border-slate-200 bg-white px-5 py-2 text-sm font-medium text-slate-700 transition-all duration-300 hover:border-slate-300 hover:bg-slate-50 active:scale-95 dark:border-dark-700 dark:bg-dark-900 dark:text-dark-100 dark:hover:bg-dark-800;
}

.hero-bg {
  background:
    radial-gradient(
      circle at 80% 20%,
      color-mix(in srgb, var(--color-primary-500) 10%, transparent) 0%,
      transparent 40%
    ),
    radial-gradient(
      circle at 20% 80%,
      color-mix(in srgb, var(--color-primary-500) 4%, transparent) 0%,
      transparent 40%
    );
}

.home-hero-primary,
.home-hero-secondary {
  @apply flex w-full items-center justify-center rounded-xl px-10 py-3.5 text-base font-medium transition-all duration-300 sm:w-auto;
}

.home-hero-primary {
  color: var(--color-primary-600-contrast);
  @apply bg-primary-600 hover:-translate-y-0.5 hover:bg-primary-700 hover:shadow-lg hover:shadow-primary-500/25 dark:bg-primary-500 dark:hover:bg-primary-400;
}

.home-hero-primary:hover, .sign-in-button:hover { color: var(--color-primary-700-contrast); }
.dark .home-hero-primary, .dark .sign-in-button { color: var(--color-primary-500-contrast); }
.dark .home-hero-primary:hover, .dark .sign-in-button:hover { color: var(--color-primary-400-contrast); }

.home-hero-secondary {
  @apply border border-slate-200 bg-white text-primary-700 hover:border-primary-300 hover:bg-primary-50 dark:border-dark-700 dark:bg-dark-900 dark:text-primary-300 dark:hover:bg-primary-950/30;
}

.contact-card {
  @apply relative flex items-center gap-4 rounded-2xl border border-slate-100 bg-white p-4 shadow-sm transition-all duration-300 hover:-translate-y-0.5 hover:shadow-md dark:border-dark-700 dark:bg-dark-900;
}

.qr-preview {
  position: absolute;
  right: 0;
  bottom: calc(100% + 10px);
  z-index: 60;
  width: 132px;
  height: 132px;
  padding: 8px;
  border-radius: 18px;
  border: 1px solid rgb(226 232 240);
  background: white;
  box-shadow: 0 24px 60px rgba(15, 23, 42, 0.18);
  opacity: 0;
  pointer-events: none;
  transform: translateY(6px) scale(0.92);
  transform-origin: bottom right;
  transition:
    opacity 180ms ease,
    transform 220ms cubic-bezier(0.22, 1, 0.36, 1);
}

.contact-card:hover .qr-preview,
.contact-card:focus-within .qr-preview {
  opacity: 1;
  transform: translateY(0) scale(1);
}

.scene {
  perspective: 1000px;
}

/* 签到卡片：暖金色光晕、跟随指针的柔光与整体悬浮感 */
.signin-halo {
  position: absolute;
  left: 50%;
  top: 46%;
  width: min(620px, 132%);
  aspect-ratio: 1;
  border-radius: 9999px;
  background: conic-gradient(
    from 30deg,
    transparent 0deg,
    color-mix(in srgb, var(--color-primary-500) 52%, transparent) 92deg,
    transparent 188deg,
    color-mix(in srgb, var(--color-primary-400) 32%, transparent) 278deg,
    transparent 360deg
  );
  filter: blur(48px);
  opacity: 0.5;
  pointer-events: none;
  transform: translate(-50%, -50%);
  animation: signin-halo-spin 22s linear infinite;
}

.dark .signin-halo {
  opacity: 0.38;
}

.signin-card {
  --spot-x: 50%;
  --spot-y: 0px;
  isolation: isolate;
  overflow: hidden;
  transition:
    transform 0.5s cubic-bezier(0.22, 1, 0.36, 1),
    box-shadow 0.5s ease,
    border-color 0.5s ease;
}

.signin-card:hover {
  transform: translateY(-3px);
  border-color: color-mix(
    in srgb,
    var(--color-primary-400) 36%,
    transparent
  );
  box-shadow:
    0 36px 90px -34px rgba(0, 0, 0, 0.5),
    0 0 0 1px color-mix(in srgb, var(--color-primary-400) 12%, transparent);
}

.signin-card-spot {
  position: absolute;
  inset: 0;
  z-index: 0;
  pointer-events: none;
  opacity: 0;
  background: radial-gradient(
    320px circle at var(--spot-x) var(--spot-y),
    color-mix(in srgb, var(--color-primary-400) 17%, transparent),
    transparent 66%
  );
  transition: opacity 0.4s ease;
}

.signin-card:hover .signin-card-spot {
  opacity: 1;
}

.signin-today-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 9px 3px 8px;
  border-radius: 999px;
  border: 1px solid color-mix(
    in srgb,
    var(--color-primary-500) 26%,
    transparent
  );
  background: color-mix(in srgb, var(--color-primary-500) 8%, transparent);
  color: var(--color-primary-700);
  font-size: 10px;
  font-weight: 800;
  letter-spacing: 0.14em;
  line-height: 1.4;
}

.dark .signin-today-pill {
  color: var(--color-primary-300);
  background: color-mix(in srgb, var(--color-primary-400) 12%, transparent);
}

.signin-today-dot {
  width: 5px;
  height: 5px;
  border-radius: 999px;
  background: var(--color-primary-500);
  box-shadow: 0 0 0 3px
    color-mix(in srgb, var(--color-primary-400) 22%, transparent);
  animation: today-pulse 2.6s ease-in-out infinite;
}

.signin-button-arrow {
  transition: transform 0.3s cubic-bezier(0.22, 1, 0.36, 1);
}

.sign-in-button:hover .signin-button-arrow {
  transform: translateX(4px);
}

.calendar-aura {
  position: absolute;
  inset: -32px;
  border-radius: 9999px;
  pointer-events: none;
  background: conic-gradient(
    from 10deg,
    transparent 0deg,
    color-mix(in srgb, var(--color-primary-500) 58%, transparent) 74deg,
    transparent 168deg,
    color-mix(in srgb, var(--color-primary-300) 34%, transparent) 248deg,
    transparent 360deg
  );
  filter: blur(30px);
  opacity: 0.55;
  animation: calendar-aura-spin 9s linear infinite;
}

.calendar-face {
  overflow: hidden;
  border-radius: 26px;
  border: 1px solid rgba(255, 255, 255, 0.5);
  background: #fbf7ee;
  box-shadow:
    0 26px 48px -20px rgba(0, 0, 0, 0.55),
    inset 0 1px 0 rgba(255, 255, 255, 0.75);
}

.dark .calendar-face {
  border-color: rgba(255, 255, 255, 0.14);
}

.calendar-band {
  position: absolute;
  inset: 0 0 auto;
  height: 30%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 15px;
  color: #3a2a08;
  background: linear-gradient(
    155deg,
    var(--color-primary-300) 0%,
    var(--color-primary-500) 58%,
    var(--color-primary-600) 100%
  );
  box-shadow: inset 0 -10px 18px rgba(120, 75, 10, 0.16);
}

.calendar-band::before {
  content: "";
  position: absolute;
  inset: 0;
  background: linear-gradient(
    115deg,
    rgba(255, 255, 255, 0.34),
    transparent 42%
  );
  pointer-events: none;
}

.calendar-band-month,
.calendar-band-day {
  position: relative;
  z-index: 1;
  font-size: 10.5px;
  font-weight: 800;
  letter-spacing: 0.1em;
  text-shadow: 0 1px 0 rgba(255, 255, 255, 0.28);
}

.calendar-band-month {
  opacity: 0.72;
}

.calendar-body {
  position: absolute;
  inset: 30% 0 0;
  overflow: hidden;
  background: #fbf7ee;
}

.calendar-under {
  position: absolute;
  inset: 0;
  z-index: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 7px;
  background:
    radial-gradient(
      circle at 50% 42%,
      rgba(242, 193, 78, 0.36),
      transparent 58%
    ),
    linear-gradient(180deg, #f7ecd8, #f1e4cb);
}

.calendar-under::after {
  content: "";
  position: absolute;
  inset: 10px;
  border-radius: 14px;
  border: 1.5px dashed rgba(181, 130, 40, 0.32);
}

.calendar-under-stamp {
  position: relative;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 62px;
  height: 62px;
  border-radius: 999px;
  color: #3a2a08;
  border: 3px solid rgba(255, 255, 255, 0.62);
  background: radial-gradient(circle at 32% 24%, #ffeeb7, #e6b64a 72%);
  box-shadow:
    0 10px 24px rgba(170, 110, 20, 0.3),
    inset 0 0 0 2px rgba(255, 255, 255, 0.32);
  transform: rotate(-8deg);
}

.calendar-under-label {
  position: relative;
  z-index: 1;
  padding-left: 0.36em;
  font-size: 8px;
  font-weight: 900;
  letter-spacing: 0.36em;
  color: rgba(122, 75, 22, 0.55);
}

.calendar-sheet {
  position: absolute;
  inset: 0;
  z-index: 2;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  background: radial-gradient(circle at 50% 0%, #fffdf8, #f6efdf 80%);
  transform-origin: top center;
  backface-visibility: hidden;
  will-change: transform;
  animation: page-turn 7.4s cubic-bezier(0.5, 0, 0.3, 1) infinite;
}

.calendar-sheet::before {
  content: "";
  position: absolute;
  inset: 0 0 auto;
  height: 14px;
  background: linear-gradient(180deg, rgba(120, 90, 40, 0.16), transparent);
}

.calendar-date {
  margin-top: 3px;
  font-size: 58px;
  font-weight: 900;
  line-height: 1;
  letter-spacing: -0.05em;
  color: #1f2937;
  font-variant-numeric: tabular-nums;
  text-shadow: 0 2px 0 #fff;
}

.calendar-date-label {
  margin-top: 3px;
  padding-left: 0.4em;
  font-size: 8px;
  font-weight: 900;
  letter-spacing: 0.4em;
  color: rgba(120, 90, 40, 0.55);
}

.calendar-dots {
  display: flex;
  gap: 3px;
  margin-top: 10px;
}

.calendar-dots i {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 15px;
  border-radius: 5px;
  font-style: normal;
  font-size: 8px;
  font-weight: 800;
  color: rgba(120, 90, 40, 0.38);
}

.calendar-dots i.is-today {
  color: #3a2a08;
  background: linear-gradient(
    180deg,
    var(--color-primary-200),
    var(--color-primary-400)
  );
  box-shadow: 0 2px 6px rgba(180, 120, 20, 0.35);
}

.calendar-ring {
  position: absolute;
  top: -10px;
  z-index: 5;
  width: 11px;
  height: 34px;
  border-radius: 999px;
  border: 2px solid rgba(255, 255, 255, 0.85);
  background: linear-gradient(180deg, #f8fafc, #94a3b8);
  box-shadow:
    0 6px 9px rgba(0, 0, 0, 0.3),
    inset 0 1px 2px rgba(255, 255, 255, 0.8);
}

.calendar-ring-left {
  left: 58px;
}

.calendar-ring-right {
  right: 58px;
}

.check-badge {
  position: absolute;
  right: -14px;
  bottom: -14px;
  z-index: 6;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 64px;
  height: 64px;
  border-radius: 9999px;
  border: 4px solid #fff;
  color: #2b1f08;
  background: radial-gradient(
    circle at 32% 24%,
    #ffeaa6,
    var(--color-primary-400) 44%,
    var(--color-primary-600)
  );
  box-shadow:
    0 14px 30px rgba(0, 0, 0, 0.3),
    inset 0 1px 0 rgba(255, 255, 255, 0.65);
  animation: badge-stamp 7.4s cubic-bezier(0.34, 1.56, 0.64, 1) infinite;
  will-change: transform;
}

.dark .check-badge {
  border-color: #0f172a;
}

.badge-ripple {
  position: absolute;
  inset: -6px;
  border-radius: 9999px;
  border: 2px solid var(--color-primary-200);
  opacity: 0;
  animation: badge-ripple 7.4s ease-out infinite;
}

.badge-ripple-2 {
  border-color: #fff;
  animation-delay: 0.14s;
}

.confetti-layer {
  position: absolute;
  inset: 0;
  pointer-events: none;
  transform: translateZ(30px);
}

.confetti-layer i {
  position: absolute;
  right: 18px;
  bottom: 18px;
  width: 5px;
  height: 9px;
  border-radius: 2px;
  background: var(--confetti-color);
  opacity: 0;
  animation: confetti-burst 7.4s cubic-bezier(0.16, 0.8, 0.3, 1) infinite;
  animation-delay: var(--delay);
}

.calendar-float {
  position: absolute;
  animation: float-sparkle 4.4s ease-in-out infinite;
}

.calendar-float-a {
  left: -26px;
  top: 24px;
}

.calendar-float-b {
  right: -8px;
  top: 98px;
  animation-delay: -1.8s;
}

.calendar-spark {
  position: absolute;
  width: 4px;
  height: 4px;
  border-radius: 999px;
  background: var(--color-primary-300);
  box-shadow: 0 0 10px 2px
    color-mix(in srgb, var(--color-primary-300) 60%, transparent);
  animation: spark-twinkle 3.4s ease-in-out infinite;
}

.calendar-spark-a {
  left: 14px;
  top: 54%;
}

.calendar-spark-b {
  right: 22px;
  top: 26%;
  animation-delay: -1.4s;
}

@keyframes signin-halo-spin {
  to {
    transform: translate(-50%, -50%) rotate(360deg);
  }
}

@keyframes calendar-aura-spin {
  to {
    transform: rotate(360deg);
  }
}

@keyframes today-pulse {
  0%,
  100% {
    opacity: 0.65;
    transform: scale(0.9);
  }
  50% {
    opacity: 1;
    transform: scale(1.12);
  }
}

@keyframes page-turn {
  0%,
  28% {
    transform: perspective(720px) rotateX(0deg);
  }
  36%,
  54% {
    transform: perspective(720px) rotateX(-112deg);
  }
  62%,
  100% {
    transform: perspective(720px) rotateX(0deg);
  }
}

@keyframes badge-stamp {
  0%,
  60%,
  100% {
    transform: translateZ(38px) scale(1) rotate(0deg);
  }
  64% {
    transform: translateZ(48px) scale(1.16) rotate(-7deg);
  }
  68% {
    transform: translateZ(26px) scale(0.8) rotate(3deg);
  }
  73% {
    transform: translateZ(41px) scale(1.07) rotate(-2deg);
  }
  78% {
    transform: translateZ(38px) scale(1) rotate(0deg);
  }
}

@keyframes badge-ripple {
  0%,
  64% {
    opacity: 0;
    transform: scale(0.92);
  }
  68% {
    opacity: 0.85;
    transform: scale(1.05);
  }
  84%,
  100% {
    opacity: 0;
    transform: scale(1.95);
  }
}

@keyframes confetti-burst {
  0%,
  64% {
    opacity: 0;
    transform: translate3d(0, 0, 0) rotate(0deg) scale(0.5);
  }
  67% {
    opacity: 1;
  }
  76% {
    opacity: 1;
    transform: translate3d(var(--tx), var(--ty), 30px)
      rotate(var(--rot)) scale(1);
  }
  92%,
  100% {
    opacity: 0;
    transform: translate3d(var(--tx), var(--ty), 30px)
      rotate(var(--rot)) scale(0.6);
  }
}

@keyframes float-sparkle {
  0%,
  100% {
    opacity: 0.6;
    transform: translateY(0) scale(0.9) rotate(0deg);
  }
  50% {
    opacity: 1;
    transform: translateY(-8px) scale(1.08) rotate(10deg);
  }
}

@keyframes spark-twinkle {
  0%,
  100% {
    opacity: 0.2;
    transform: scale(0.7);
  }
  50% {
    opacity: 1;
    transform: scale(1.2);
  }
}

.calendar-press-wrap {
  --tilt-x: 0deg;
  --tilt-y: 0deg;
  --push-y: 0px;
  --scale: 1;
  transform: translateY(var(--push-y)) scale(var(--scale))
    rotateX(var(--tilt-x)) rotateY(var(--tilt-y));
  transition: transform 0.6s cubic-bezier(0.34, 1.56, 0.64, 1);
  transform-style: preserve-3d;
  will-change: transform;
}

.calendar-press-wrap.is-tracking {
  transition: transform 0.1s ease-out;
}

.scene:hover .calendar-press-wrap {
  --push-y: -4px;
  --scale: 1.015;
}

.scene:active .calendar-press-wrap {
  --push-y: 6px;
  --scale: 0.965;
  transition: transform 0.1s ease-out;
}

.calendar-shadow {
  transition: all 0.6s cubic-bezier(0.34, 1.56, 0.64, 1);
}

.scene:hover .calendar-shadow {
  width: 7.5rem;
  background-color: color-mix(
    in srgb,
    var(--color-primary-500) 35%,
    transparent
  );
  transition: all 0.4s cubic-bezier(0.2, 0.8, 0.2, 1);
}

.scene:active .calendar-shadow {
  width: 6.5rem;
  background-color: color-mix(
    in srgb,
    var(--color-primary-500) 45%,
    transparent
  );
  transition: all 0.15s ease-out;
}

.calendar-3d {
  position: relative;
  transform-style: preserve-3d;
  animation: float-3d-rotate 6s ease-in-out infinite;
}

.rotate-y-back {
  transform: translateZ(-15px) rotateY(180deg);
}

.sign-in-button {
  color: var(--color-primary-600-contrast);
  @apply relative w-full overflow-hidden rounded-xl bg-primary-600 py-3.5 text-[17px] font-bold shadow-[0_8px_20px_-6px_rgba(0,0,0,0.28)] transition-all duration-300 hover:-translate-y-1 hover:bg-primary-700 hover:shadow-[0_12px_24px_-8px_rgba(0,0,0,0.32)] active:scale-[0.98] disabled:cursor-not-allowed disabled:opacity-70 disabled:hover:translate-y-0 dark:bg-primary-500 dark:hover:bg-primary-400;
}

.sign-in-button:hover .button-shimmer {
  animation: shimmer 1.5s infinite;
}

.home-reveal-section,
.home-reveal-item {
  will-change: opacity, transform;
}

.home-reveal-hidden {
  opacity: 0;
  transform: translateY(28px);
}

.home-reveal-visible {
  opacity: 1;
  transform: translateY(0);
}

.home-reveal-section {
  opacity: 1;
  transform: none;
}

.home-reveal-item {
  transition:
    opacity 620ms cubic-bezier(0.22, 1, 0.36, 1),
    transform 620ms cubic-bezier(0.22, 1, 0.36, 1),
    box-shadow 300ms ease,
    border-color 300ms ease;
}

.home-reveal-delay-0 {
  transition-delay: 0ms;
}
.home-reveal-delay-1 {
  transition-delay: 90ms;
}
.home-reveal-delay-2 {
  transition-delay: 160ms;
}
.home-reveal-delay-3 {
  transition-delay: 220ms;
}

.animate-fade-in-up {
  opacity: 0;
  animation: fade-in-up 0.8s cubic-bezier(0.16, 1, 0.3, 1) forwards;
}

.delay-100 {
  animation-delay: 100ms;
}
.delay-200 {
  animation-delay: 200ms;
}
.delay-300 {
  animation-delay: 300ms;
}

@keyframes fade-in-up {
  from {
    opacity: 0;
    transform: translateY(20px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}

@keyframes float-3d-rotate {
  0%,
  100% {
    transform: translateY(0) rotateX(10deg) rotateY(-15deg);
  }
  50% {
    transform: translateY(-20px) rotateX(20deg) rotateY(-5deg);
  }
}

@keyframes shimmer {
  100% {
    left: 200%;
  }
}

@media (prefers-reduced-motion: reduce) {
  .home-reveal-section,
  .home-reveal-item,
  .animate-fade-in-up {
    opacity: 1;
    transform: none;
    transition-duration: 1ms;
    transition-delay: 0ms;
    animation-duration: 1ms;
    animation-iteration-count: 1;
  }

  .calendar-3d,
  .signin-halo,
  .calendar-aura,
  .calendar-sheet,
  .check-badge,
  .badge-ripple,
  .confetti-layer i,
  .calendar-float,
  .calendar-spark,
  .signin-today-dot {
    animation: none;
  }

  .calendar-sheet {
    transform: none;
  }

  .confetti-layer,
  .badge-ripple {
    display: none;
  }
}
</style>
