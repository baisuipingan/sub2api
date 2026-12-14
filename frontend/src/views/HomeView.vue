<template>
  <!-- 自定义首页内容：全屏嵌入模式 -->
  <div v-if="hasHomeContent" class="min-h-screen">
    <!-- iframe 外链模式（严格限定 http/https 并启用 sandbox 与无 referrer 隔离） -->
    <iframe
      v-if="isHomeContentUrl"
      :src="safeHomeContentUrl"
      sandbox="allow-scripts allow-same-origin allow-forms allow-popups"
      referrerpolicy="no-referrer"
      class="h-screen w-full border-0"
      allowfullscreen
    ></iframe>
    <!-- HTML 模式 - 经 DOMPurify 清洗后渲染 -->
    <div v-else v-html="sanitizedHomeContent"></div>
  </div>

  <!-- 简洁首页模式（保留登录/控制台 router-link 首序契约） -->
  <div
    v-else-if="compactHomeEnabled"
    data-testid="compact-home"
    class="flex min-h-screen flex-col bg-[#F7F9FC] text-[#121537] dark:bg-[#090a10] dark:text-white"
  >
    <header class="border-b border-[#e5eaf2] px-4 py-4 sm:px-6 dark:border-white/10">
      <nav class="mx-auto flex max-w-5xl flex-wrap items-center justify-between gap-3 sm:gap-4">
        <div class="flex min-w-0 flex-1 items-center gap-3">
          <img
            :src="siteLogo || '/logo.svg'"
            alt="Logo"
            class="h-9 w-9 shrink-0 rounded-xl object-contain"
          />
          <span class="min-w-0 truncate text-base font-semibold tracking-tight">{{ siteName }}</span>
        </div>
        <div class="flex max-w-full shrink-0 flex-wrap items-center justify-end gap-2">
          <LocaleSwitcher />
          <a
            v-if="docUrl"
            :href="docUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl text-[#5c6478] hover:bg-black/5 dark:text-[#9aa2bc] dark:hover:bg-white/10"
            :title="t('home.viewDocs')"
          >
            <Icon name="book" size="md" />
          </a>
          <router-link
            v-if="showModelPlazaEntry"
            to="/model-plaza"
            class="flex h-10 shrink-0 items-center gap-1.5 rounded-xl px-2.5 text-sm font-medium text-[#5c6478] hover:bg-black/5 hover:text-[#121537] dark:text-[#9aa2bc] dark:hover:bg-white/10 dark:hover:text-white"
            :title="t('nav.modelPlaza')"
          >
            <Icon name="grid" size="md" />
            <span class="hidden sm:inline">{{ t('nav.modelPlaza') }}</span>
          </router-link>
          <button
            type="button"
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl text-[#5c6478] transition-colors duration-150 hover:bg-black/5 hover:text-[#121537] dark:text-[#9aa2bc] dark:hover:bg-white/10 dark:hover:text-white"
            :title="themeToggleLabel"
            :aria-label="themeToggleLabel"
            @click="cycleThemePreference"
          >
            <Icon :name="themeIcon" size="md" />
          </button>
          <router-link
            :to="isAuthenticated ? dashboardPath : '/login'"
            class="inline-flex min-h-10 shrink-0 items-center justify-center rounded-xl bg-[#1E1B24] px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-[#1A34C2] dark:bg-white dark:text-[#121537] dark:hover:bg-[#3478f6] dark:hover:text-white"
          >
            {{ isAuthenticated ? t('home.dashboard') : t('home.login') }}
          </router-link>
        </div>
      </nav>
    </header>

    <main class="flex min-w-0 flex-1 items-center justify-center px-4 py-16 sm:px-6">
      <div class="min-w-0 max-w-2xl text-center">
        <img
          :src="siteLogo || '/logo.svg'"
          alt="Logo"
          class="mx-auto mb-6 h-20 w-20 rounded-2xl object-contain"
        />
        <h1 class="[overflow-wrap:anywhere] text-3xl font-bold md:text-4xl">{{ siteName }}</h1>
        <p class="mt-4 whitespace-pre-wrap [overflow-wrap:anywhere] text-base text-[#5c6478] dark:text-[#9aa2bc]">{{ siteSubtitle }}</p>
        <router-link
          :to="isAuthenticated ? dashboardPath : '/login'"
          class="mt-8 inline-flex min-h-10 items-center justify-center rounded-xl bg-[#1E1B24] px-6 py-2.5 text-sm font-medium text-white transition-colors hover:bg-[#1A34C2] dark:bg-white dark:text-[#121537] dark:hover:bg-[#3478f6] dark:hover:text-white"
        >
          {{ isAuthenticated ? t('home.goToDashboard') : t('home.login') }}
        </router-link>
      </div>
    </main>

    <footer class="min-w-0 border-t border-[#e5eaf2] px-4 py-5 text-center text-sm text-[#5c6478] [overflow-wrap:anywhere] sm:px-6 dark:border-white/10 dark:text-[#9aa2bc]">
      &copy; {{ currentYear }} {{ siteName }}
    </footer>
  </div>

  <!-- 默认首页：OxaPay 旗舰大厂官网视觉体系 -->
  <div
    v-else
    id="top"
    class="oxa-lp-root relative flex min-h-screen flex-col overflow-x-clip bg-white text-[#121537] dark:bg-[#090a10] dark:text-white"
  >
    <!-- 首屏：冷银雾光背景 + 透明悬浮顶栏 + 居中巨幅标题 + 控制台全景 Mockup -->
    <section class="oxa-lp-hero relative overflow-hidden pb-16 sm:pb-24">
      <!-- 氛围柔光球（浅色 10~15% 冷蓝扩散 / 深色邃蓝光晕） -->
      <div class="oxa-lp-orb oxa-lp-orb-left" aria-hidden="true"></div>
      <div class="oxa-lp-orb oxa-lp-orb-right" aria-hidden="true"></div>
      <!-- 底部柔和融白遮罩 -->
      <div class="oxa-lp-hero-fade" aria-hidden="true"></div>

      <!-- 顶部透明悬浮导航（完全还原 OxaPay 三段平衡顶栏） -->
      <header class="relative z-20 mx-auto flex h-24 max-w-[1440px] items-center justify-between px-5 sm:px-8">
        <!-- 左侧品牌标识 -->
        <div class="flex min-w-0 flex-1 basis-0 items-center gap-3">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center overflow-hidden rounded-xl bg-white/90 p-1 shadow-sm ring-1 ring-black/5 dark:bg-[#161825] dark:ring-white/15">
            <img :src="siteLogo || '/logo.svg'" alt="Logo" class="h-full w-full object-contain" />
          </div>
          <span class="truncate text-lg font-bold tracking-tight text-[#121537] dark:text-white">
            {{ siteName }}
          </span>
        </div>

        <!-- 中央舒展导航链接 -->
        <nav class="hidden items-center gap-1 lg:flex xl:gap-2">
          <a
            href="#top"
            class="px-3.5 py-2 text-[15px] font-semibold text-[#1A34C2] dark:text-[#60A5FA]"
          >
            {{ t('home.flagship.nav.home') }}
          </a>
          <a
            href="#models"
            class="px-3.5 py-2 text-[15px] font-medium text-[#5C6478] transition-colors hover:text-[#1A34C2] dark:text-[#9aa2bc] dark:hover:text-white"
          >
            {{ t('home.flagship.nav.models') }}
          </a>
          <a
            href="#solutions"
            class="px-3.5 py-2 text-[15px] font-medium text-[#5C6478] transition-colors hover:text-[#1A34C2] dark:text-[#9aa2bc] dark:hover:text-white"
          >
            {{ t('home.flagship.nav.solutions') }}
          </a>
          <a
            href="#developers"
            class="px-3.5 py-2 text-[15px] font-medium text-[#5C6478] transition-colors hover:text-[#1A34C2] dark:text-[#9aa2bc] dark:hover:text-white"
          >
            {{ t('home.flagship.nav.developers') }}
          </a>
          <router-link
            v-if="showModelPlazaEntry"
            to="/model-plaza"
            class="px-3.5 py-2 text-[15px] font-medium text-[#5C6478] transition-colors hover:text-[#1A34C2] dark:text-[#9aa2bc] dark:hover:text-white"
          >
            {{ t('nav.modelPlaza') }}
          </router-link>
          <a
            v-if="docUrl"
            :href="docUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="px-3.5 py-2 text-[15px] font-medium text-[#5C6478] transition-colors hover:text-[#1A34C2] dark:text-[#9aa2bc] dark:hover:text-white"
          >
            {{ t('home.docs') }}
          </a>
        </nav>

        <!-- 右侧语言、主题与深炭黑 CTA 组 -->
        <div class="flex flex-1 basis-0 items-center justify-end gap-2">
          <LocaleSwitcher />

          <button
            type="button"
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl text-[#121537] transition-colors hover:bg-black/5 dark:text-[#c0c6da] dark:hover:bg-white/10"
            :title="themeToggleLabel"
            :aria-label="themeToggleLabel"
            @click="cycleThemePreference"
          >
            <Icon :name="themeIcon" size="md" />
          </button>

          <router-link
            v-if="isAuthenticated"
            :to="dashboardPath"
            class="inline-flex h-10 shrink-0 items-center gap-2 rounded-xl bg-[#1E1B24] px-4 text-sm font-medium text-white transition-colors hover:bg-[#1A34C2] dark:bg-white dark:text-[#121537] dark:hover:bg-[#3478f6] dark:hover:text-white"
          >
            <span class="flex h-5 w-5 items-center justify-center rounded-md bg-white/15 text-[11px] font-bold dark:bg-[#121537]/10">
              {{ userInitial || 'U' }}
            </span>
            <span>{{ t('home.dashboard') }}</span>
          </router-link>
          <template v-else>
            <router-link
              to="/login"
              class="hidden h-10 shrink-0 items-center rounded-xl px-4 text-sm font-medium text-[#121537] transition-colors hover:text-[#1A34C2] sm:inline-flex dark:text-white dark:hover:text-[#60A5FA]"
            >
              {{ t('home.login') }}
            </router-link>
            <router-link
              :to="primaryCtaTo"
              class="inline-flex h-10 shrink-0 items-center rounded-xl bg-[#1E1B24] px-4 text-sm font-medium text-white transition-colors hover:bg-[#1A34C2] dark:bg-white dark:text-[#121537] dark:hover:bg-[#3478f6] dark:hover:text-white"
            >
              {{ registrationEnabled ? t('home.nav.register') : t('home.login') }}
            </router-link>
          </template>
        </div>
      </header>

      <!-- Hero 主文案与巨幅控制台视觉中枢 -->
      <div class="relative z-10 mx-auto max-w-[1380px] px-4 pt-8 sm:px-6 sm:pt-12 lg:pt-14">
        <div class="mx-auto max-w-4xl text-center">
          <h1 class="text-4xl font-semibold leading-[1.1] tracking-[-0.035em] text-[#121537] sm:text-5xl lg:text-[64px] dark:text-white">
            <span class="block">{{ t('home.flagship.hero.line1') }}</span>
            <span class="mt-1.5 block">
              {{ t('home.flagship.hero.prefix') }}
              <span class="text-[#1A34C2] dark:text-[#60A5FA]">{{ typedWord }}</span><span class="oxa-lp-cursor" aria-hidden="true">|</span>
            </span>
          </h1>

          <p class="mx-auto mt-6 max-w-2xl text-base leading-relaxed text-[#5C6478] sm:text-lg dark:text-[#9aa2bc]">
            {{ heroSubcopy }}
          </p>

          <!-- 居中大厂双 CTA（深炭黑主钮 + 透明次钮） -->
          <div class="mt-8 flex flex-wrap items-center justify-center gap-3">
            <router-link
              :to="primaryCtaTo"
              class="group inline-flex h-12 items-center gap-2 rounded-xl bg-[#1E1B24] px-7 text-[15px] font-medium text-white transition-colors hover:bg-[#1A34C2] dark:bg-white dark:text-[#121537] dark:hover:bg-[#3478f6] dark:hover:text-white"
            >
              <span>{{ isAuthenticated ? t('home.flagship.hero.ctaConsole') : t('home.flagship.hero.ctaPrimary') }}</span>
              <Icon name="chevronRight" size="sm" :stroke-width="2.2" class="transition-transform duration-200 group-hover:translate-x-1" />
            </router-link>

            <router-link
              v-if="showModelPlazaEntry"
              to="/model-plaza"
              class="group inline-flex h-12 items-center gap-1.5 rounded-xl px-6 text-[15px] font-medium text-[#121537] transition-colors hover:text-[#1A34C2] dark:text-white dark:hover:text-[#60A5FA]"
            >
              <span>{{ t('home.flagship.hero.ctaPlaza') }}</span>
              <Icon name="chevronRight" size="sm" :stroke-width="2.2" class="transition-transform duration-200 group-hover:translate-x-1" />
            </router-link>
            <a
              v-else-if="docUrl"
              :href="docUrl"
              target="_blank"
              rel="noopener noreferrer"
              class="group inline-flex h-12 items-center gap-1.5 rounded-xl px-6 text-[15px] font-medium text-[#121537] transition-colors hover:text-[#1A34C2] dark:text-white dark:hover:text-[#60A5FA]"
            >
              <span>{{ t('home.viewDocs') }}</span>
              <Icon name="chevronRight" size="sm" :stroke-width="2.2" class="transition-transform duration-200 group-hover:translate-x-1" />
            </a>
            <router-link
              v-else-if="!isAuthenticated"
              to="/login"
              class="group inline-flex h-12 items-center gap-1.5 rounded-xl px-6 text-[15px] font-medium text-[#121537] transition-colors hover:text-[#1A34C2] dark:text-white dark:hover:text-[#60A5FA]"
            >
              <span>{{ t('home.flagship.hero.ctaSecondary') }}</span>
              <Icon name="chevronRight" size="sm" :stroke-width="2.2" class="transition-transform duration-200 group-hover:translate-x-1" />
            </router-link>
          </div>
        </div>

        <!-- Hero 真实系统控制台全景（固定 1520px 桌面画布按容器宽度等比例整体缩放） -->
        <div class="mx-auto mt-10 max-w-[1340px] sm:mt-12">
          <HomeDashboardShowcase :site-name="siteName" :site-logo="siteLogo" />
        </div>
      </div>
    </section>

    <!-- Section 1：支持模型官方彩色跑马灯（纯白底，无重边框） -->
    <section id="models" class="bg-white py-14 sm:py-[4.5rem] dark:bg-[#090a10]">
      <div class="mx-auto max-w-[1380px] px-4 text-center sm:px-6">
        <router-link
          v-if="showModelPlazaEntry"
          to="/model-plaza"
          class="group inline-flex items-center gap-1 text-sm font-medium text-[#1A34C2] transition-colors hover:text-[#142796] dark:text-[#60A5FA] dark:hover:text-[#93C5FD]"
        >
          <span>{{ t('home.flagship.marquee.link') }}</span>
          <Icon name="chevronRight" size="xs" :stroke-width="2.4" class="transition-transform group-hover:translate-x-1" />
        </router-link>

        <div class="oxa-lp-marquee mt-8 overflow-hidden py-3">
          <div class="oxa-lp-marquee-track flex w-max items-center gap-12 sm:gap-16">
            <div
              v-for="(item, idx) in marqueeItems"
              :key="`${item.id}-${idx}`"
              class="flex shrink-0 items-center gap-3 opacity-85 transition-opacity hover:opacity-100"
            >
              <ProviderIcon :provider="item.id" :size="28" colored />
              <span class="text-base font-semibold tracking-tight text-[#121537] dark:text-[#e4e8f5]">
                {{ item.name }}
              </span>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Section 2：规模化叙事 + 4x2 无边框特性墙（#F7F9FC 冷雪白 / 深色 #0d101b） -->
    <section id="solutions" class="bg-[#F7F9FC] py-20 sm:py-28 lg:py-36 dark:bg-[#0d101b]">
      <div class="mx-auto max-w-[1320px] px-5 sm:px-8">
        <!-- 非对称产品叙事 + 右侧交叠双蓝几何方阵 -->
        <div class="grid items-center gap-12 lg:grid-cols-12">
          <div class="lg:col-span-7">
            <h2 class="text-3xl font-semibold leading-[1.15] tracking-tight text-[#121537] sm:text-4xl lg:text-[42px] dark:text-white">
              {{ t('home.flagship.narrative.title') }}
            </h2>
            <p class="mt-6 text-lg leading-relaxed text-[#121537] sm:text-xl dark:text-white">
              <ScrollRevealText :text="`${t('home.flagship.narrative.lead')}${t('home.flagship.narrative.tail')}`" />
            </p>
          </div>

          <div class="hidden justify-end lg:col-span-5 lg:flex" aria-hidden="true">
            <div class="relative h-44 w-52">
              <div class="absolute right-0 top-0 h-32 w-32 rounded-sm bg-[#B9C4EE]/75 dark:bg-[#3478f6]/25"></div>
              <div class="absolute bottom-0 left-4 h-32 w-32 rounded-sm bg-[#1A34C2] shadow-lg shadow-[#1A34C2]/20 dark:bg-[#3478f6]"></div>
            </div>
          </div>
        </div>

        <!-- 为什么选择我们：4列2行无卡片边框特性墙 -->
        <div class="mt-24 lg:mt-32">
          <div class="max-w-3xl">
            <h2 class="text-2xl font-semibold tracking-tight text-[#121537] sm:text-3xl lg:text-4xl dark:text-white">
              {{ t('home.flagship.why.title') }}
            </h2>
            <p class="mt-4 text-base leading-relaxed text-[#121537] sm:text-lg dark:text-white">
              <ScrollRevealText :text="`${t('home.flagship.why.lead')}${t('home.flagship.why.tail')}`" />
            </p>
          </div>

          <div class="mt-14 grid gap-x-10 gap-y-12 sm:grid-cols-2 lg:grid-cols-4">
            <div v-for="feat in whyItems" :key="feat.key" class="min-w-0">
              <!-- 双色定制矢量图标（深皇家蓝 + 淡紫蓝半透叠加） -->
              <div class="mb-5 inline-flex h-11 w-11 items-center justify-center">
                <svg v-if="feat.icon === 'layers'" class="h-10 w-10" viewBox="0 0 40 40" fill="none">
                  <rect x="6" y="14" width="22" height="20" rx="5" class="fill-[#1A34C2] dark:fill-[#3478f6]" />
                  <rect x="13" y="6" width="21" height="19" rx="5" class="fill-[#B9C4EE]/80 dark:fill-[#60A5FA]/35" />
                </svg>
                <svg v-else-if="feat.icon === 'shield'" class="h-10 w-10" viewBox="0 0 40 40" fill="none">
                  <path d="M20 4L7 9.5V19.5C7 27.9 12.6 35.3 20 37.5C27.4 35.3 33 27.9 33 19.5V9.5L20 4Z" class="fill-[#1A34C2] dark:fill-[#3478f6]" />
                  <path d="M15.5 20L18.5 23L25 16.5" stroke="white" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
                <svg v-else-if="feat.icon === 'clock'" class="h-10 w-10" viewBox="0 0 40 40" fill="none">
                  <circle cx="20" cy="20" r="14" class="fill-[#B9C4EE]/75 dark:fill-[#3478f6]/25" />
                  <circle cx="20" cy="20" r="11" stroke="#1A34C2" stroke-width="2.8" class="dark:stroke-[#60A5FA]" />
                  <path d="M20 13.5V20.5L24.5 23" stroke="#1A34C2" stroke-width="2.6" stroke-linecap="round" class="dark:stroke-[#60A5FA]" />
                </svg>
                <svg v-else-if="feat.icon === 'chart'" class="h-10 w-10" viewBox="0 0 40 40" fill="none">
                  <rect x="6" y="21" width="7" height="13" rx="2.5" class="fill-[#B9C4EE] dark:fill-[#60A5FA]/40" />
                  <rect x="16.5" y="13" width="7" height="21" rx="2.5" class="fill-[#1A34C2] dark:fill-[#3478f6]" />
                  <rect x="27" y="7" width="7" height="27" rx="2.5" class="fill-[#B9C4EE] dark:fill-[#60A5FA]/40" />
                </svg>
                <svg v-else-if="feat.icon === 'terminal'" class="h-10 w-10" viewBox="0 0 40 40" fill="none">
                  <rect x="5" y="8" width="30" height="24" rx="6" class="fill-[#1A34C2] dark:fill-[#3478f6]" />
                  <path d="M13 16L17.5 20L13 24" stroke="white" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" />
                  <path d="M21 24H27" stroke="#B9C4EE" stroke-width="2.4" stroke-linecap="round" />
                </svg>
                <svg v-else-if="feat.icon === 'sliders'" class="h-10 w-10" viewBox="0 0 40 40" fill="none">
                  <circle cx="14" cy="14" r="7" class="fill-[#1A34C2] dark:fill-[#3478f6]" />
                  <circle cx="27" cy="26" r="7" class="fill-[#B9C4EE] dark:fill-[#60A5FA]/45" />
                  <path d="M21 14H33M7 26H20" stroke="#1A34C2" stroke-width="2.6" stroke-linecap="round" class="dark:stroke-[#60A5FA]" />
                </svg>
                <svg v-else-if="feat.icon === 'pulse'" class="h-10 w-10" viewBox="0 0 40 40" fill="none">
                  <rect x="5" y="8" width="30" height="24" rx="6" class="fill-[#B9C4EE]/65 dark:fill-[#3478f6]/25" />
                  <path d="M9 21H14.5L18 13.5L22.5 26.5L26 20H31" stroke="#1A34C2" stroke-width="2.8" stroke-linecap="round" stroke-linejoin="round" class="dark:stroke-[#60A5FA]" />
                </svg>
                <svg v-else class="h-10 w-10" viewBox="0 0 40 40" fill="none">
                  <rect x="6" y="7" width="22" height="17" rx="5" class="fill-[#1A34C2] dark:fill-[#3478f6]" />
                  <rect x="13" y="16" width="21" height="17" rx="5" class="fill-[#B9C4EE]/85 dark:fill-[#60A5FA]/40" />
                </svg>
              </div>
              <h3 class="text-base font-semibold text-[#121537] dark:text-white">
                {{ t(feat.titleKey) }}
              </h3>
              <p class="mt-2.5 text-sm leading-relaxed text-[#5C6478] dark:text-[#9aa2bc]">
                {{ t(feat.descKey) }}
              </p>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Section 3：渐隐点阵背景 50/50 开发者叙事区（完全复刻 OxaPay step_47 & step_13_shot_1_lower_1） -->
    <section id="developers" class="oxa-lp-dots-section relative bg-white py-20 sm:py-28 lg:py-36 dark:bg-[#090a10]">
      <div class="oxa-lp-dots-bg pointer-events-none absolute inset-0" aria-hidden="true"></div>

      <div class="relative z-10 mx-auto max-w-[1320px] space-y-24 px-5 sm:px-8 lg:space-y-32">
        <!-- 第一组：一把密钥，统管全局 + 真实 KeysView 密钥管理界面切片 -->
        <div class="grid items-center gap-12 lg:grid-cols-12 lg:gap-16">
          <div class="lg:col-span-5">
            <h2 class="text-3xl font-semibold tracking-tight text-[#121537] sm:text-4xl dark:text-white">
              {{ t('home.flagship.sticky.ch1Title') }}
            </h2>
            <p class="mt-5 text-base leading-relaxed text-[#121537] sm:text-lg dark:text-white">
              <ScrollRevealText :text="t('home.flagship.sticky.ch1Desc')" :base-opacity="0.36" />
            </p>
          </div>

          <div class="min-w-0 lg:col-span-7">
            <!-- 还原真实 KeysView API 密钥管理台卡片 -->
            <div class="overflow-hidden rounded-2xl border border-[var(--oxa-border)] bg-[var(--oxa-card)] shadow-[var(--oxa-shadow-card)]">
              <!-- 真实工具栏：搜索框 + 创建密钥按钮 -->
              <div class="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--oxa-border)] bg-[var(--oxa-table-head)] px-5 py-3.5">
                <div class="flex items-center gap-2 rounded-xl border border-[var(--oxa-border-ctrl)] bg-[var(--oxa-card)] px-3 py-1.5 text-xs text-[var(--oxa-caption)]">
                  <Icon name="search" size="xs" />
                  <span>{{ t('home.flagship.sticky.keysMock.searchPlaceholder') }}</span>
                </div>
                <router-link
                  to="/keys"
                  class="inline-flex items-center gap-1.5 rounded-xl bg-[#1a34c2] px-3.5 py-1.5 text-xs font-semibold text-white transition-colors hover:bg-[#152aa0] dark:bg-[#3478f6]"
                >
                  <Icon name="plus" size="xs" />
                  <span>{{ t('keys.createKey') }}</span>
                </router-link>
              </div>

              <!-- 真实数据表结构 -->
              <div class="overflow-x-auto">
                <table class="w-full text-left text-xs tabular-nums">
                  <thead>
                    <tr class="border-b border-[var(--oxa-border)] bg-[var(--oxa-table-head)] text-[11px] font-semibold text-[var(--oxa-caption)]">
                      <th class="px-5 py-2.5">{{ t('home.flagship.sticky.keysMock.colName') }}</th>
                      <th class="px-3 py-2.5">API Key</th>
                      <th class="px-3 py-2.5">{{ t('home.flagship.sticky.keysMock.colGroup') }}</th>
                      <th class="px-5 py-2.5 text-right">{{ t('home.flagship.sticky.keysMock.colToday') }}</th>
                    </tr>
                  </thead>
                  <tbody class="divide-y divide-[var(--oxa-border)]">
                    <tr v-for="keyRow in previewKeyRows" :key="keyRow.name" class="transition-colors hover:bg-[var(--oxa-well)]">
                      <td class="px-5 py-3.5">
                        <div class="flex items-center gap-2 font-semibold text-[#121537] dark:text-white">
                          <span class="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-500"></span>
                          <span>{{ t(keyRow.name) }}</span>
                        </div>
                      </td>
                      <td class="px-3 py-3.5 font-mono text-[var(--oxa-caption)]">
                        {{ keyRow.maskedKey }}
                      </td>
                      <td class="px-3 py-3.5">
                        <GroupBadge
                          :name="t(keyRow.groupName)"
                          :platform="keyRow.platform"
                          :rate-multiplier="keyRow.rate"
                          always-show-rate
                        />
                      </td>
                      <td class="px-5 py-3.5 text-right font-mono font-semibold text-[#121537] dark:text-white">
                        {{ keyRow.todayCost }}
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        </div>

        <!-- 第二组：一行替换 + 外置 Tab 的暗夜代码工作台（保留 .terminal-container） -->
        <div class="grid items-center gap-12 lg:grid-cols-12 lg:gap-16">
          <div class="space-y-8 lg:col-span-5">
            <div>
              <h2 class="text-3xl font-semibold tracking-tight text-[#121537] sm:text-4xl dark:text-white">
                {{ t('home.flagship.sticky.ch2Title') }}
              </h2>
              <p class="mt-4 text-base leading-relaxed text-[#121537] sm:text-lg dark:text-white">
                <ScrollRevealText :text="t('home.flagship.sticky.ch2Desc')" :base-opacity="0.36" />
              </p>
            </div>

            <div class="border-t border-[#e5eaf2] pt-8 dark:border-white/10">
              <h3 class="text-xl font-semibold tracking-tight text-[#121537] dark:text-white">
                {{ t('home.flagship.sticky.ch3Title') }}
              </h3>
              <p class="mt-3 text-sm leading-relaxed text-[#121537] sm:text-base dark:text-white">
                <ScrollRevealText :text="t('home.flagship.sticky.ch3Desc')" :base-opacity="0.38" />
              </p>
            </div>
          </div>

          <div class="min-w-0 lg:col-span-7">
            <!-- 保留 .terminal-container 类名以兼容既有测试；语言 Tab 外置在黑框上方（致敬 OxaPay step_13） -->
            <div class="terminal-container w-full">
              <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
                <div class="flex flex-wrap items-center gap-2" role="tablist" aria-label="SDK Protocol">
                  <button
                    v-for="tab in protocolTabs"
                    :key="tab.id"
                    type="button"
                    role="tab"
                    :aria-selected="activeProtocol === tab.id"
                    @click="activeProtocol = tab.id"
                    :class="[
                      'rounded-lg px-4 py-2 text-sm font-medium transition-colors',
                      activeProtocol === tab.id
                        ? 'bg-[#1A34C2] text-white shadow-sm dark:bg-[#3478f6]'
                        : 'text-[#121537] hover:bg-black/5 dark:text-[#9aa2bc] dark:hover:bg-white/10 dark:hover:text-white',
                    ]"
                  >
                    {{ tab.label }}
                  </button>
                </div>

                <button
                  type="button"
                  @click="copySnippet"
                  class="inline-flex items-center gap-1.5 rounded-lg border border-[#e5eaf2] bg-white px-3 py-1.5 text-xs font-medium text-[#5C6478] transition-colors hover:text-[#121537] dark:border-white/15 dark:bg-[#161825] dark:text-[#9aa2bc] dark:hover:text-white"
                >
                  <Icon :name="copied ? 'check' : 'copy'" size="xs" :class="copied ? 'text-emerald-500' : ''" />
                  <span>{{ copied ? t('home.playground.copied') : t('home.playground.copy') }}</span>
                </button>
              </div>

              <!-- 暗夜代码框（#181A33） -->
              <div class="overflow-hidden rounded-2xl bg-[#181A33] p-6 shadow-2xl shadow-slate-900/15 ring-1 ring-white/10">
                <div class="mb-5 flex items-center justify-between">
                  <div class="flex items-center gap-2">
                    <span class="h-3 w-3 rounded-full bg-slate-500/70"></span>
                    <span class="h-3 w-3 rounded-full bg-slate-500/70"></span>
                    <span class="h-3 w-3 rounded-full bg-slate-500/70"></span>
                  </div>
                  <span class="font-mono text-xs text-slate-400">{{ protocolPreview.endpoint }}</span>
                </div>

                <div class="overflow-x-auto font-mono text-[13.5px] leading-[1.8]">
                  <div
                    v-for="(line, lineIdx) in protocolPreview.lines"
                    :key="`${activeProtocol}-${lineIdx}`"
                    class="whitespace-pre"
                  >
                    <span
                      v-for="(token, tokIdx) in line"
                      :key="tokIdx"
                      :class="token.cls"
                    >{{ token.text }}</span>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Section 4："One More Thing" 巨幅双色标题 + 雾灰视觉切片 + 品牌宣言（复刻 OxaPay step_21_shot_3 & step_32） -->
    <section class="relative overflow-hidden bg-[#F7F9FC] py-20 sm:py-28 lg:py-36 dark:bg-[#0d101b]">
      <div class="relative z-10 mx-auto max-w-[1320px] px-5 sm:px-8">
        <div class="max-w-3xl">
          <h2 class="text-4xl font-semibold tracking-tight sm:text-5xl lg:text-[64px] lg:leading-[1.08]">
            <span class="text-[#121537] dark:text-white">{{ t('home.flagship.showcase.headingDark') }}</span>
            <span class="text-[#1A34C2] dark:text-[#60A5FA]">{{ t('home.flagship.showcase.headingBlue') }}</span>
          </h2>
          <p class="mt-5 text-base leading-relaxed text-[#5C6478] sm:text-lg dark:text-[#9aa2bc]">
            {{ t('home.flagship.showcase.subtitle') }}
          </p>
        </div>

        <!-- 顶部三张柔和雾灰画布切片卡：100% 对齐真实系统界面 -->
        <div class="mt-12 grid gap-6 lg:grid-cols-3">
          <!-- 卡 1：真实模型广场分组定价表切片 -->
          <div class="flex flex-col justify-between rounded-3xl bg-[#EEF1F6] p-6 sm:p-7 dark:bg-[#151826]">
            <div class="overflow-hidden rounded-2xl border border-[var(--oxa-border)] bg-[var(--oxa-card)] shadow-[var(--oxa-shadow-card)]">
              <div class="flex items-center justify-between border-b border-[var(--oxa-border)] bg-[var(--oxa-table-head)] px-4 py-3">
                <GroupBadge
                  :name="t('home.flagship.sticky.keysMock.row1Group')"
                  platform="anthropic"
                  :rate-multiplier="0.08"
                  always-show-rate
                />
                <router-link
                  v-if="showModelPlazaEntry"
                  to="/model-plaza"
                  class="text-[11px] font-semibold text-[#1a34c2] hover:underline dark:text-[#60a5fa]"
                >
                  {{ t('nav.modelPlaza') }} →
                </router-link>
              </div>
              <table class="w-full text-left text-xs tabular-nums">
                <thead>
                  <tr class="border-b border-[var(--oxa-border)] text-[10px] font-semibold text-[var(--oxa-caption)]">
                    <th class="px-4 py-2">{{ t('modelPlaza.table.model') }}</th>
                    <th class="bg-[#1a34c2]/[0.04] px-3 py-2 text-right text-[#1a34c2] dark:bg-[#3478f6]/10 dark:text-[#60a5fa]">{{ t('home.flagship.showcase.card1Paid') }}</th>
                    <th class="px-4 py-2 text-right">{{ t('home.flagship.showcase.card1Official') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-[var(--oxa-border)]">
                  <tr v-for="p in previewPlazaRows" :key="p.name">
                    <td class="px-4 py-2.5 font-medium text-[#121537] dark:text-white">{{ p.name }}</td>
                    <td class="bg-[#1a34c2]/[0.04] px-3 py-2.5 text-right font-mono font-semibold text-[#121537] dark:bg-[#3478f6]/10 dark:text-white">{{ p.paid }}</td>
                    <td class="px-4 py-2.5 text-right font-mono text-[var(--oxa-caption)] line-through">{{ p.official }}</td>
                  </tr>
                </tbody>
              </table>
            </div>

            <div class="mt-7">
              <h3 class="text-lg font-semibold text-[#121537] dark:text-white">
                {{ t('home.flagship.showcase.card1Title') }}
              </h3>
              <p class="mt-2 text-sm leading-relaxed text-[#5C6478] dark:text-[#9aa2bc]">
                {{ t('home.flagship.showcase.card1Desc') }}
              </p>
            </div>
          </div>

          <!-- 卡 2：真实 HaHa Code 内置 AI 工作台切片 -->
          <div class="flex flex-col justify-between rounded-3xl bg-[#EEF1F6] p-6 sm:p-7 dark:bg-[#151826]">
            <div class="flex flex-col justify-between rounded-2xl border border-[var(--oxa-border)] bg-[var(--oxa-card)] p-4 shadow-[var(--oxa-shadow-card)]">
              <div class="space-y-3">
                <div class="flex justify-end">
                  <span class="rounded-2xl bg-[var(--oxa-well)] px-3.5 py-2 text-xs text-[#121537] dark:text-[#e4e8f5]">
                    {{ t('home.flagship.showcase.card2UserMsg') }}
                  </span>
                </div>
                <div class="space-y-1.5 pl-1">
                  <div class="flex items-center gap-1.5 text-[11px] font-medium text-[var(--oxa-caption)]">
                    <span class="h-1.5 w-1.5 rounded-full bg-emerald-500"></span>
                    <span>{{ t('home.flagship.showcase.card2AssistantHint') }}</span>
                  </div>
                  <div class="rounded-xl border border-[var(--oxa-border)] bg-[var(--oxa-well)] px-3 py-2 font-mono text-[11px] text-[#121537] dark:text-[#d5dbe6]">
                    upstream_slot: pool-primary-02 · TTFT 0.31s
                  </div>
                </div>
              </div>

              <!-- 真实工作台底部输入框结构 -->
              <div class="mt-4 rounded-2xl border border-[var(--oxa-border-ctrl)] bg-[var(--oxa-bg)] p-3">
                <div class="text-[11px] text-[var(--oxa-caption)]">
                  {{ t('home.flagship.showcase.card2InputPlaceholder') }}
                </div>
                <div class="mt-3 flex flex-wrap items-center justify-between gap-2 text-[10px]">
                  <div class="flex items-center gap-1.5">
                    <span class="inline-flex items-center gap-1 rounded-full bg-[#1a34c2]/10 px-2 py-0.5 font-medium text-[#1a34c2] dark:bg-[#3478f6]/15 dark:text-[#60a5fa]">
                      <Icon name="globe" size="xs" />
                      {{ t('home.flagship.showcase.card2WebSearch') }}
                    </span>
                    <span class="rounded-md bg-[var(--oxa-well)] px-2 py-0.5 font-medium text-[var(--oxa-text-2)]">
                      GPT-6.2-Sol
                    </span>
                    <span class="rounded-md bg-[var(--oxa-well)] px-2 py-0.5 font-medium text-[var(--oxa-caption)]">
                      {{ t('home.flagship.showcase.card2Effort') }}
                    </span>
                  </div>
                  <span class="flex h-6 w-6 items-center justify-center rounded-full bg-[#1E1B24] text-white dark:bg-[#3478f6]">
                    <Icon name="arrowUp" size="xs" />
                  </span>
                </div>
              </div>
            </div>

            <div class="mt-7">
              <h3 class="text-lg font-semibold text-[#121537] dark:text-white">
                {{ t('home.flagship.showcase.card2Title') }}
              </h3>
              <p class="mt-2 text-sm leading-relaxed text-[#5C6478] dark:text-[#9aa2bc]">
                {{ t('home.flagship.showcase.card2Desc') }}
              </p>
            </div>
          </div>

          <!-- 卡 3：真实 UserDashboardStats 分平台配额与日/月限额进度条切片 -->
          <div class="flex flex-col justify-between rounded-3xl bg-[#EEF1F6] p-6 sm:p-7 dark:bg-[#151826]">
            <div class="space-y-3">
              <div
                v-for="plat in previewPlatformQuotas"
                :key="plat.name"
                class="rounded-xl border border-[var(--oxa-border)] bg-[var(--oxa-card)] p-4 shadow-[var(--oxa-shadow-card)]"
              >
                <div class="flex items-center justify-between gap-2">
                  <div class="flex items-center gap-2">
                    <ProviderIcon :provider="plat.id" :size="15" colored />
                    <span class="text-xs font-semibold text-[#121537] dark:text-white">{{ plat.name }}</span>
                  </div>
                  <span class="font-mono text-xs font-semibold tabular-nums text-[#121537] dark:text-white">
                    {{ plat.totalCost }}
                  </span>
                </div>
                <div class="mt-2.5 space-y-1.5 text-[11px]">
                  <div class="flex items-center justify-between text-[var(--oxa-caption)]">
                    <span>{{ t('home.flagship.showcase.card3DailyLimit') }}</span>
                    <span class="font-mono tabular-nums text-[#121537] dark:text-[#d5dbe6]">{{ plat.dailyText }}</span>
                  </div>
                  <div class="h-1.5 w-full overflow-hidden rounded-full bg-[#e5e6ee] dark:bg-[#151520]">
                    <div class="h-full rounded-full bg-emerald-500" :style="{ width: plat.dailyPct }"></div>
                  </div>
                </div>
              </div>
            </div>

            <div class="mt-7">
              <h3 class="text-lg font-semibold text-[#121537] dark:text-white">
                {{ t('home.flagship.showcase.card3Title') }}
              </h3>
              <p class="mt-2 text-sm leading-relaxed text-[#5C6478] dark:text-[#9aa2bc]">
                {{ t('home.flagship.showcase.card3Desc') }}
              </p>
            </div>
          </div>
        </div>

        <!-- 底部非对称行：左几何卡 + 右无框超大双色品牌宣言（复刻 OxaPay Innovation Always） -->
        <div class="mt-10 grid items-center gap-10 lg:grid-cols-12">
          <div class="flex flex-col items-start gap-6 rounded-3xl bg-[#EEF1F6] p-8 sm:flex-row sm:items-center lg:col-span-6 dark:bg-[#151826]">
            <svg class="h-24 w-28 shrink-0" viewBox="0 0 120 96" fill="none" aria-hidden="true">
              <path d="M52 16C57 7 69 7 74 16L108 75C113 84 106 94 96 94H30C20 94 13 84 18 75L52 16Z" class="fill-[#B9C4EE]/70 dark:fill-[#60A5FA]/30" />
              <path d="M36 16C41 7 53 7 58 16L92 75C97 84 90 94 80 94H14C4 94 -3 84 2 75L36 16Z" class="fill-[#1A34C2] dark:fill-[#3478f6]" />
            </svg>
            <div>
              <h3 class="text-lg font-semibold text-[#121537] dark:text-white">
                {{ t('home.flagship.showcase.bottomCardTitle') }}
              </h3>
              <p class="mt-2 text-sm leading-relaxed text-[#5C6478] dark:text-[#9aa2bc]">
                {{ t('home.flagship.showcase.bottomCardDesc') }}
              </p>
            </div>
          </div>

          <div class="lg:col-span-6 lg:pl-8">
            <div class="text-4xl font-bold leading-[1.12] tracking-tight sm:text-5xl lg:text-[56px]">
              <span class="block text-[#1A34C2] dark:text-[#60A5FA]">
                {{ t('home.flagship.showcase.statement1') }}
              </span>
              <span class="mt-1 block text-[#121537] dark:text-white">
                {{ t('home.flagship.showcase.statement2') }}
              </span>
            </div>
            <div class="mt-7 flex flex-wrap items-center gap-3">
              <router-link
                :to="primaryCtaTo"
                class="group inline-flex h-11 items-center gap-2 rounded-xl bg-[#1E1B24] px-6 text-sm font-medium text-white transition-colors hover:bg-[#1A34C2] dark:bg-white dark:text-[#121537] dark:hover:bg-[#3478f6] dark:hover:text-white"
              >
                <span>{{ isAuthenticated ? t('home.flagship.hero.ctaConsole') : t('home.flagship.hero.ctaPrimary') }}</span>
                <Icon name="chevronRight" size="sm" :stroke-width="2.2" class="transition-transform group-hover:translate-x-1" />
              </router-link>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Section 5：极简 FAQ 手风琴（纯白底，单细线分隔） -->
    <section id="faq" class="bg-white py-20 sm:py-28 dark:bg-[#090a10]">
      <div class="mx-auto max-w-4xl px-5 sm:px-8">
        <h2 class="text-3xl font-semibold tracking-tight text-[#121537] sm:text-4xl dark:text-white">
          {{ t('home.flagship.faq.title') }}
        </h2>

        <div class="mt-8 divide-y divide-[#edf1f7] rounded-2xl border border-[#edf1f7] bg-[#fafbfd] dark:divide-white/10 dark:border-white/10 dark:bg-[#111420]">
          <div v-for="(item, idx) in faqItems" :key="item.qKey">
            <button
              type="button"
              @click="toggleFaq(idx)"
              class="flex w-full items-center justify-between gap-4 px-6 py-5 text-left transition-colors hover:bg-black/[0.02] dark:hover:bg-white/[0.02]"
            >
              <span class="text-base font-semibold text-[#121537] dark:text-white">
                {{ t(item.qKey) }}
              </span>
              <Icon
                name="chevronDown"
                size="sm"
                :class="[
                  'shrink-0 text-[#5C6478] transition-transform duration-200 dark:text-[#9aa2bc]',
                  openFaqIdx === idx ? 'rotate-180' : '',
                ]"
              />
            </button>
            <div v-show="openFaqIdx === idx" class="px-6 pb-5 text-sm leading-relaxed text-[#5C6478] dark:text-[#9aa2bc]">
              {{ t(item.aKey) }}
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Footer：清爽大厂 4 列编辑部页脚（无 Key 查询、无上游 GitHub 外链） -->
    <footer class="border-t border-[#edf1f7] bg-[#F7F9FC] pt-16 pb-10 dark:border-white/10 dark:bg-[#0c0e17]">
      <div class="mx-auto max-w-[1320px] px-5 sm:px-8">
        <div class="grid gap-10 sm:grid-cols-2 lg:grid-cols-12">
          <div class="lg:col-span-5">
            <div class="flex items-center gap-3">
              <img :src="siteLogo || '/logo.svg'" alt="Logo" class="h-8 w-8 rounded-lg object-contain" />
              <span class="text-lg font-bold tracking-tight text-[#121537] dark:text-white">{{ siteName }}</span>
            </div>
            <p class="mt-4 max-w-sm text-sm leading-relaxed text-[#5C6478] dark:text-[#9aa2bc]">
              {{ t('home.flagship.footer.blurb') }}
            </p>
            <p v-if="contactInfo" class="mt-3 font-mono text-xs text-[#788299] dark:text-[#8690ad]">
              {{ t('home.footer.contact') }}: {{ contactInfo }}
            </p>
          </div>

          <div class="lg:col-span-2">
            <div class="text-xs font-semibold uppercase tracking-wider text-[#121537] dark:text-white">
              {{ t('home.flagship.footer.colProduct') }}
            </div>
            <ul class="mt-4 space-y-2.5 text-sm text-[#5C6478] dark:text-[#9aa2bc]">
              <li><a href="#models" class="transition-colors hover:text-[#1A34C2] dark:hover:text-white">{{ t('home.flagship.nav.models') }}</a></li>
              <li><a href="#solutions" class="transition-colors hover:text-[#1A34C2] dark:hover:text-white">{{ t('home.flagship.nav.solutions') }}</a></li>
              <li><a href="#developers" class="transition-colors hover:text-[#1A34C2] dark:hover:text-white">{{ t('home.flagship.nav.developers') }}</a></li>
              <li><a href="#faq" class="transition-colors hover:text-[#1A34C2] dark:hover:text-white">{{ t('home.flagship.nav.faq') }}</a></li>
            </ul>
          </div>

          <div class="lg:col-span-3">
            <div class="text-xs font-semibold uppercase tracking-wider text-[#121537] dark:text-white">
              {{ t('home.flagship.footer.colResources') }}
            </div>
            <ul class="mt-4 space-y-2.5 text-sm text-[#5C6478] dark:text-[#9aa2bc]">
              <li v-if="showModelPlazaEntry">
                <router-link to="/model-plaza" class="transition-colors hover:text-[#1A34C2] dark:hover:text-white">
                  {{ t('nav.modelPlaza') }}
                </router-link>
              </li>
              <li v-if="docUrl">
                <a :href="docUrl" target="_blank" rel="noopener noreferrer" class="transition-colors hover:text-[#1A34C2] dark:hover:text-white">
                  {{ t('home.docs') }}
                </a>
              </li>
              <li v-if="showWorkbenchEntry">
                <router-link to="/workbench" class="transition-colors hover:text-[#1A34C2] dark:hover:text-white">
                  {{ t('home.flagship.mockup.navWorkbench') }}
                </router-link>
              </li>
            </ul>
          </div>

          <div class="lg:col-span-2">
            <div class="text-xs font-semibold uppercase tracking-wider text-[#121537] dark:text-white">
              {{ t('home.flagship.footer.colAccount') }}
            </div>
            <ul class="mt-4 space-y-2.5 text-sm text-[#5C6478] dark:text-[#9aa2bc]">
              <li v-if="isAuthenticated">
                <router-link :to="dashboardPath" class="transition-colors hover:text-[#1A34C2] dark:hover:text-white">
                  {{ t('home.dashboard') }}
                </router-link>
              </li>
              <template v-else>
                <li>
                  <router-link to="/login" class="transition-colors hover:text-[#1A34C2] dark:hover:text-white">
                    {{ t('home.login') }}
                  </router-link>
                </li>
                <li v-if="registrationEnabled">
                  <router-link to="/register" class="transition-colors hover:text-[#1A34C2] dark:hover:text-white">
                    {{ t('home.nav.register') }}
                  </router-link>
                </li>
              </template>
            </ul>
          </div>
        </div>

        <div class="mt-12 flex flex-col items-center justify-between gap-4 border-t border-[#e5eaf2] pt-8 text-xs text-[#788299] sm:flex-row dark:border-white/10 dark:text-[#8690ad]">
          <p>&copy; {{ currentYear }} {{ siteName }}. {{ t('home.footer.allRightsReserved') }}</p>
          <div class="flex items-center gap-5">
            <router-link :to="isAuthenticated ? dashboardPath : '/login'" class="transition-colors hover:text-[#121537] dark:hover:text-white">
              {{ isAuthenticated ? t('home.dashboard') : t('home.login') }}
            </router-link>
            <router-link
              v-if="!isAuthenticated && registrationEnabled"
              to="/register"
              class="transition-colors hover:text-[#121537] dark:hover:text-white"
            >
              {{ t('home.nav.register') }}
            </router-link>
          </div>
        </div>
      </div>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore, useAppStore } from '@/stores'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import GroupBadge from '@/components/common/GroupBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import ProviderIcon from '@/components/user/monitor/ProviderIcon.vue'
import HomeDashboardShowcase from '@/components/home/HomeDashboardShowcase.vue'
import ScrollRevealText from '@/components/home/ScrollRevealText.vue'
import type { GroupPlatform } from '@/types'
import { sanitizeUrl } from '@/utils/url'
import { sanitizeHtml } from '@/utils/sanitize'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import {
  useTheme,
  resolvedThemeIconName,
  themeModeI18nKey,
  nextThemeSwitchI18nKey,
} from '@/composables/useTheme'

const { t } = useI18n()

const authStore = useAuthStore()
const appStore = useAppStore()

// 站点公共配置（读取注入或缓存的 appStore）
const siteName = computed(() => appStore.cachedPublicSettings?.site_name || appStore.siteName || 'Sub2API')
const siteLogo = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.site_logo || appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const siteSubtitle = computed(() => appStore.cachedPublicSettings?.site_subtitle || t('home.heroSubtitle'))
const docUrl = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.doc_url || appStore.docUrl || ''))
const homeContent = computed(() => appStore.cachedPublicSettings?.home_content || '')
const hasHomeContent = computed(() => homeContent.value.trim().length > 0)
const compactHomeEnabled = computed(() => appStore.cachedPublicSettings?.compact_home_enabled === true)
const modelPlazaEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.modelPlaza))

const apiBaseUrl = computed(() => {
  const configured = (appStore.cachedPublicSettings?.api_base_url || appStore.apiBaseUrl || '').trim()
  if (configured) {
    return configured.replace(/\/+$/, '')
  }
  if (typeof window !== 'undefined' && window.location?.origin && window.location.origin !== 'null') {
    return window.location.origin.replace(/\/+$/, '')
  }
  return 'https://api.example.com'
})

const contactInfo = computed(() => (appStore.cachedPublicSettings?.contact_info || appStore.contactInfo || '').trim())
const registrationEnabled = computed(() => appStore.cachedPublicSettings?.registration_enabled === true)

// 首页 Hero 副文案优先直接展示管理员配置的 site_subtitle，未配置时取默认文案
const heroSubcopy = computed(() => {
  const configured = (appStore.cachedPublicSettings?.site_subtitle || '').trim()
  return configured || t('home.flagship.hero.subcopy')
})

// 判断自定义首页内容是否为安全外链 URL（仅允许 http/https，用于 iframe 模式）
const safeHomeContentUrl = computed(() => sanitizeUrl(homeContent.value))
const isHomeContentUrl = computed(() => safeHomeContentUrl.value.length > 0)
const sanitizedHomeContent = computed(() => (isHomeContentUrl.value ? '' : sanitizeHtml(homeContent.value)))

// 主题三态循环（跟随系统 → 浅色 → 深色）
const { themePreference, isDark, cycleThemePreference, initTheme } = useTheme()
const themeIcon = computed(() => resolvedThemeIconName(isDark.value))
const themeToggleLabel = computed(
  () => `${t(themeModeI18nKey(themePreference.value))} · ${t(nextThemeSwitchI18nKey(themePreference.value))}`,
)

// 认证状态与路由跳转目标
const isAuthenticated = computed(() => authStore.isAuthenticated)
const modelPlazaRequiresAuth = computed(
  () => appStore.cachedPublicSettings?.model_plaza_require_auth === true,
)
const showModelPlazaEntry = computed(
  () => modelPlazaEnabled.value && (isAuthenticated.value || !modelPlazaRequiresAuth.value),
)
const isAdmin = computed(() => authStore.isAdmin)
const workbenchAvailable = ref(false)
const showWorkbenchEntry = computed(
  () => isAuthenticated.value && (isAdmin.value || !appStore.backendModeEnabled) && workbenchAvailable.value,
)
const dashboardPath = computed(() => (isAdmin.value ? '/admin/dashboard' : '/dashboard'))
const primaryCtaTo = computed(() => {
  if (isAuthenticated.value) return dashboardPath.value
  return registrationEnabled.value ? '/register' : '/login'
})
const userInitial = computed(() => {
  const user = authStore.user
  if (!user || !user.email) return ''
  return user.email.charAt(0).toUpperCase()
})
const currentYear = computed(() => new Date().getFullYear())

// Hero 动态打字机轮播词汇（仅使用 t() 以兼容测试 mock）
const rotatingWordList = computed<string[]>(() => [
  t('home.flagship.hero.words.w1'),
  t('home.flagship.hero.words.w2'),
  t('home.flagship.hero.words.w3'),
  t('home.flagship.hero.words.w4'),
])

const wordIdx = ref(0)
const charIdx = ref(12)
const isDeleting = ref(false)
let typingTimer: ReturnType<typeof setTimeout> | null = null

const typedWord = computed(() => {
  const list = rotatingWordList.value
  const current = list[wordIdx.value % list.length] || ''
  return current.slice(0, Math.max(0, charIdx.value))
})

function tickTypewriter() {
  const list = rotatingWordList.value
  const current = list[wordIdx.value % list.length] || ''

  if (!isDeleting.value) {
    if (charIdx.value < current.length) {
      charIdx.value += 1
      typingTimer = setTimeout(tickTypewriter, 85)
    } else {
      isDeleting.value = true
      typingTimer = setTimeout(tickTypewriter, 2000)
    }
  } else {
    if (charIdx.value > 0) {
      charIdx.value -= 1
      typingTimer = setTimeout(tickTypewriter, 45)
    } else {
      isDeleting.value = false
      wordIdx.value = (wordIdx.value + 1) % list.length
      typingTimer = setTimeout(tickTypewriter, 240)
    }
  }
}

// 真实产品切片预览数据（贴合 KeysView / ModelPlaza / DashboardStats 实际数据结构）
const previewKeyRows: Array<{
  name: string
  maskedKey: string
  groupName: string
  platform: GroupPlatform
  rate: number
  todayCost: string
}> = [
  { name: 'home.flagship.sticky.keysMock.row1Name', maskedKey: 'sk-haha-9f4c••••e82a', groupName: 'home.flagship.sticky.keysMock.row1Group', platform: 'anthropic', rate: 0.08, todayCost: '$6.4200' },
  { name: 'home.flagship.sticky.keysMock.row2Name', maskedKey: 'sk-haha-3b18••••7c10', groupName: 'home.flagship.sticky.keysMock.row2Group', platform: 'openai', rate: 0.23, todayCost: '$4.1850' },
  { name: 'home.flagship.sticky.keysMock.row3Name', maskedKey: 'sk-haha-7d2a••••5f91', groupName: 'home.flagship.sticky.keysMock.row3Group', platform: 'deepseek', rate: 0.44, todayCost: '$2.2550' },
]

const previewPlazaRows = [
  { name: 'claude-opus-5-5', paid: '$0.40 / $2.00', official: '$5.00 / $25.00' },
  { name: 'claude-sonnet-5', paid: '$0.24 / $1.20', official: '$3.00 / $15.00' },
  { name: 'claude-fable-5-1', paid: '$0.80 / $4.00', official: '$10.00 / $50.00' },
]

const previewPlatformQuotas = [
  { id: 'anthropic', name: 'Claude', totalCost: '$248.6000', dailyText: '$6.42 / $30.00', dailyPct: '21%' },
  { id: 'openai', name: 'OpenAI', totalCost: '$137.8200', dailyText: '$4.18 / $25.00', dailyPct: '17%' },
]

// 模型跑马灯列表（双份无缝首尾拼接）
const baseProviders = [
  { id: 'anthropic', name: 'Anthropic Claude' },
  { id: 'openai', name: 'OpenAI' },
  { id: 'gemini', name: 'Google Gemini' },
  { id: 'grok', name: 'xAI Grok' },
  { id: 'deepseek', name: 'DeepSeek' },
  { id: 'kimi', name: 'Kimi Moonshot' },
  { id: 'zhipu', name: 'Zhipu GLM' },
  { id: 'minimax', name: 'MiniMax' },
]
const marqueeItems = [...baseProviders, ...baseProviders]

// 无边框 4x2 特性墙数据
const whyItems = [
  { key: 'unified', icon: 'layers', titleKey: 'home.flagship.why.items.unified.title', descKey: 'home.flagship.why.items.unified.desc' },
  { key: 'failover', icon: 'shield', titleKey: 'home.flagship.why.items.failover.title', descKey: 'home.flagship.why.items.failover.desc' },
  { key: 'cache', icon: 'clock', titleKey: 'home.flagship.why.items.cache.title', descKey: 'home.flagship.why.items.cache.desc' },
  { key: 'billing', icon: 'chart', titleKey: 'home.flagship.why.items.billing.title', descKey: 'home.flagship.why.items.billing.desc' },
  { key: 'agents', icon: 'terminal', titleKey: 'home.flagship.why.items.agents.title', descKey: 'home.flagship.why.items.agents.desc' },
  { key: 'quota', icon: 'sliders', titleKey: 'home.flagship.why.items.quota.title', descKey: 'home.flagship.why.items.quota.desc' },
  { key: 'observability', icon: 'pulse', titleKey: 'home.flagship.why.items.observability.title', descKey: 'home.flagship.why.items.observability.desc' },
  { key: 'workbench', icon: 'chat', titleKey: 'home.flagship.why.items.workbench.title', descKey: 'home.flagship.why.items.workbench.desc' },
]

// 开发者代码 Tab 交互状态
type ProtocolTab = 'curl' | 'claudeCode' | 'openai' | 'anthropic'

interface CodeToken {
  text: string
  cls: string
}

const protocolTabs: { id: ProtocolTab; label: string }[] = [
  { id: 'curl', label: 'cURL' },
  { id: 'claudeCode', label: 'Claude Code' },
  { id: 'openai', label: 'Node.js' },
  { id: 'anthropic', label: 'Python' },
]

const activeProtocol = ref<ProtocolTab>('curl')
const copied = ref(false)
let copyResetTimer: ReturnType<typeof setTimeout> | null = null

const C = {
  kw: 'text-[#C792EA]',
  fn: 'text-[#82AAFF]',
  str: 'text-[#C3E88D]',
  var: 'text-slate-100',
  dim: 'text-slate-400',
  cm: 'text-slate-500 italic',
}

const protocolPreview = computed(() => {
  const base = apiBaseUrl.value
  switch (activeProtocol.value) {
    case 'claudeCode': {
      const lines: CodeToken[][] = [
        [{ text: '# Configure Claude Code to use unified gateway', cls: C.cm }],
        [{ text: 'export ', cls: C.kw }, { text: 'ANTHROPIC_BASE_URL', cls: C.fn }, { text: '=', cls: C.dim }, { text: `"${base}"`, cls: C.str }],
        [{ text: 'export ', cls: C.kw }, { text: 'ANTHROPIC_AUTH_TOKEN', cls: C.fn }, { text: '=', cls: C.dim }, { text: '"YOUR_GATEWAY_API_KEY"', cls: C.str }],
        [],
        [{ text: 'claude', cls: C.fn }, { text: ' "Audit auth middleware and write unit tests"', cls: C.str }],
      ]
      const rawCode = [
        `export ANTHROPIC_BASE_URL="${base}"`,
        'export ANTHROPIC_AUTH_TOKEN="YOUR_GATEWAY_API_KEY"',
        'claude "Audit auth middleware and write unit tests"',
      ].join('\n')
      return { endpoint: 'POST /v1/messages', lines, rawCode }
    }
    case 'openai': {
      const lines: CodeToken[][] = [
        [{ text: 'import', cls: C.kw }, { text: ' OpenAI ', cls: C.var }, { text: 'from', cls: C.kw }, { text: " 'openai'", cls: C.str }],
        [],
        [{ text: 'const', cls: C.kw }, { text: ' client = ', cls: C.var }, { text: 'new', cls: C.kw }, { text: ' OpenAI({', cls: C.fn }],
        [{ text: '  baseURL: ', cls: C.dim }, { text: `'${base}/v1'`, cls: C.str }, { text: ',', cls: C.dim }],
        [{ text: '  apiKey: ', cls: C.dim }, { text: 'process.env.GATEWAY_API_KEY', cls: C.var }],
        [{ text: '})', cls: C.var }],
        [],
        [{ text: 'const', cls: C.kw }, { text: ' response = ', cls: C.var }, { text: 'await', cls: C.kw }, { text: ' client.responses.', cls: C.var }, { text: 'create', cls: C.fn }, { text: '({', cls: C.dim }],
        [{ text: "  model: 'gpt-6.2-sol'", cls: C.str }, { text: ',', cls: C.dim }],
        [{ text: '  input: ', cls: C.dim }, { text: "'Summarize cluster telemetry'", cls: C.str }],
        [{ text: '})', cls: C.dim }],
      ]
      const rawCode = [
        "import OpenAI from 'openai'",
        '',
        'const client = new OpenAI({',
        `  baseURL: '${base}/v1',`,
        '  apiKey: process.env.GATEWAY_API_KEY',
        '})',
        '',
        'const response = await client.responses.create({',
        "  model: 'gpt-6.2-sol',",
        "  input: 'Summarize cluster telemetry'",
        '})',
      ].join('\n')
      return { endpoint: 'POST /v1/responses', lines, rawCode }
    }
    case 'anthropic': {
      const lines: CodeToken[][] = [
        [{ text: 'import', cls: C.kw }, { text: ' anthropic', cls: C.var }],
        [],
        [{ text: 'client = anthropic.', cls: C.var }, { text: 'Anthropic', cls: C.fn }, { text: '(', cls: C.dim }],
        [{ text: '    base_url=', cls: C.dim }, { text: `"${base}"`, cls: C.str }, { text: ',', cls: C.dim }],
        [{ text: '    api_key=', cls: C.dim }, { text: '"YOUR_GATEWAY_API_KEY"', cls: C.str }],
        [{ text: ')', cls: C.dim }],
        [],
        [{ text: 'msg = client.messages.', cls: C.var }, { text: 'create', cls: C.fn }, { text: '(', cls: C.dim }],
        [{ text: '    model=', cls: C.dim }, { text: '"claude-opus-5-5"', cls: C.str }, { text: ',', cls: C.dim }],
        [{ text: '    max_tokens=', cls: C.dim }, { text: '2048', cls: C.fn }, { text: ',', cls: C.dim }],
        [{ text: '    messages=[{"role": "user", "content": "Hello"}]', cls: C.str }],
        [{ text: ')', cls: C.dim }],
      ]
      const rawCode = [
        'import anthropic',
        '',
        'client = anthropic.Anthropic(',
        `    base_url="${base}",`,
        '    api_key="YOUR_GATEWAY_API_KEY"',
        ')',
        '',
        'msg = client.messages.create(',
        '    model="claude-opus-5-5",',
        '    max_tokens=2048,',
        '    messages=[{"role": "user", "content": "Hello"}]',
        ')',
      ].join('\n')
      return { endpoint: 'POST /v1/messages', lines, rawCode }
    }
    case 'curl':
    default: {
      const lines: CodeToken[][] = [
        [{ text: 'curl ', cls: C.fn }, { text: '-X POST ', cls: C.kw }, { text: `${base}/v1/messages`, cls: C.str }, { text: ' \\', cls: C.dim }],
        [{ text: '  -H ', cls: C.kw }, { text: '"x-api-key: YOUR_GATEWAY_API_KEY"', cls: C.str }, { text: ' \\', cls: C.dim }],
        [{ text: '  -H ', cls: C.kw }, { text: '"Content-Type: application/json"', cls: C.str }, { text: ' \\', cls: C.dim }],
        [{ text: "  -d '", cls: C.dim }, { text: '{', cls: C.var }],
        [{ text: '    "model": ', cls: C.fn }, { text: '"claude-opus-5-5"', cls: C.str }, { text: ',', cls: C.dim }],
        [{ text: '    "max_tokens": ', cls: C.fn }, { text: '1024', cls: C.kw }, { text: ',', cls: C.dim }],
        [{ text: '    "stream": ', cls: C.fn }, { text: 'true', cls: C.kw }, { text: ',', cls: C.dim }],
        [{ text: '    "messages": ', cls: C.fn }, { text: '[{"role": "user", "content": "Hello"}]', cls: C.str }],
        [{ text: "  }'", cls: C.var }],
      ]
      const rawCode = [
        `curl -X POST ${base}/v1/messages \\`,
        '  -H "x-api-key: YOUR_GATEWAY_API_KEY" \\',
        '  -H "Content-Type: application/json" \\',
        "  -d '{",
        '    "model": "claude-opus-5-5",',
        '    "max_tokens": 1024,',
        '    "stream": true,',
        '    "messages": [{"role": "user", "content": "Hello"}]',
        "  }'",
      ].join('\n')
      return { endpoint: 'POST /v1/messages', lines, rawCode }
    }
  }
})

async function copySnippet() {
  const text = protocolPreview.value.rawCode
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const textarea = document.createElement('textarea')
      textarea.value = text
      textarea.style.position = 'fixed'
      textarea.style.opacity = '0'
      document.body.appendChild(textarea)
      textarea.select()
      document.execCommand('copy')
      document.body.removeChild(textarea)
    }
    copied.value = true
    if (copyResetTimer) clearTimeout(copyResetTimer)
    copyResetTimer = setTimeout(() => {
      copied.value = false
    }, 2000)
  } catch {
    copied.value = false
  }
}

// FAQ 折叠控制
const openFaqIdx = ref<number | null>(0)

const faqItems = [
  { qKey: 'home.flagship.faq.q1', aKey: 'home.flagship.faq.a1' },
  { qKey: 'home.flagship.faq.q2', aKey: 'home.flagship.faq.a2' },
  { qKey: 'home.flagship.faq.q3', aKey: 'home.flagship.faq.a3' },
  { qKey: 'home.flagship.faq.q4', aKey: 'home.flagship.faq.a4' },
]

function toggleFaq(idx: number) {
  openFaqIdx.value = openFaqIdx.value === idx ? null : idx
}

onMounted(() => {
  initTheme()

  // 检查登录状态
  authStore.checkAuth()

  // 仅已登录用户在桌面完整首页且工作台可用时展示页脚工作台入口，避免死链
  if (authStore.isAuthenticated && (authStore.isAdmin || !appStore.backendModeEnabled)) {
    void import('@/api/workbenchChat')
      .then(({ workbenchChatApi }) => workbenchChatApi.status())
      .then((status) => {
        workbenchAvailable.value = Boolean(status?.browser_native_enabled || status?.files_enabled)
      })
      .catch(() => {
        workbenchAvailable.value = false
      })
  }

  // 确保公开配置已加载
  if (!appStore.publicSettingsLoaded) {
    appStore.fetchPublicSettings()
  }

  // 启动 Hero 标题逐字打字机轮播
  typingTimer = setTimeout(tickTypewriter, 1500)
})

onBeforeUnmount(() => {
  if (copyResetTimer) {
    clearTimeout(copyResetTimer)
    copyResetTimer = null
  }
  if (typingTimer) {
    clearTimeout(typingTimer)
    typingTimer = null
  }
})
</script>

<style scoped>
/* Hero 冷银雾光背景（浅色原味复刻 OxaPay） */
.oxa-lp-hero {
  background: linear-gradient(158deg, #d9dfe6 0%, #f1f4f8 38%, #ffffff 88%);
}

.oxa-lp-hero-fade {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  z-index: 2;
  height: 160px;
  pointer-events: none;
  background: linear-gradient(to top, #ffffff 28%, rgba(255, 255, 255, 0));
}

.oxa-lp-orb {
  position: absolute;
  z-index: 1;
  border-radius: 9999px;
  pointer-events: none;
  filter: blur(88px);
}

.oxa-lp-orb-left {
  right: 45%;
  top: 14%;
  width: 44%;
  max-width: 760px;
  aspect-ratio: 1;
  background: #479be3;
  opacity: 0.14;
}

.oxa-lp-orb-right {
  left: 46%;
  top: 6%;
  width: 38%;
  max-width: 640px;
  aspect-ratio: 1;
  background: #1a34c2;
  opacity: 0.09;
}

/* 闪烁打字机光标 */
.oxa-lp-cursor {
  display: inline-block;
  margin-left: 2px;
  font-weight: 300;
  color: #5c6478;
  animation: oxa-lp-blink 1s step-end infinite;
}

@keyframes oxa-lp-blink {
  0%,
  50% {
    opacity: 1;
  }
  51%,
  100% {
    opacity: 0;
  }
}

/* 模型跑马灯无限平移动画与双侧边缘羽化 */
.oxa-lp-marquee {
  mask-image: linear-gradient(to right, transparent, #000 10%, #000 90%, transparent);
  -webkit-mask-image: linear-gradient(to right, transparent, #000 10%, #000 90%, transparent);
}

.oxa-lp-marquee-track {
  animation: oxa-lp-scroll 34s linear infinite;
}

.oxa-lp-marquee:hover .oxa-lp-marquee-track {
  animation-play-state: paused;
}

@keyframes oxa-lp-scroll {
  0% {
    transform: translateX(0);
  }
  100% {
    transform: translateX(-50%);
  }
}

/* 渐隐中性点阵背景 */
.oxa-lp-dots-bg {
  background-image: radial-gradient(#d5d9e2 1px, transparent 1px);
  background-size: 16px 16px;
  mask-image: radial-gradient(ellipse 90% 58% at 50% 50%, #000 45%, transparent 100%);
  -webkit-mask-image: radial-gradient(ellipse 90% 58% at 50% 50%, #000 45%, transparent 100%);
}
</style>

<style>
/* 深色模式适配：放在非 scoped 块中，避免 scoped 编译生成错误选择器 */
.dark .oxa-lp-hero {
  background: linear-gradient(158deg, #0f1426 0%, #0b0d17 44%, #090a10 90%);
}

.dark .oxa-lp-hero-fade {
  background: linear-gradient(to top, #090a10 28%, rgba(9, 10, 16, 0));
}

.dark .oxa-lp-orb-left {
  background: #3478f6;
  opacity: 0.16;
}

.dark .oxa-lp-orb-right {
  background: #1a34c2;
  opacity: 0.22;
}

.dark .oxa-lp-cursor {
  color: #9aa2bc;
}

.dark .oxa-lp-dots-bg {
  background-image: radial-gradient(rgba(255, 255, 255, 0.085) 1px, transparent 1px);
}
</style>
