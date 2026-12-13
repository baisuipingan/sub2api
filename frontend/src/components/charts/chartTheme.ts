/**
 * 全站 OxaPay 统一图表视觉主题（Chart.js）
 * 统一色板、虚线网格、方形图例与浅白/深紫黑悬浮 Tooltip，彻底替代默认黑底尖角框与杂乱高饱和色。
 */
export const OXA_CHART_FONT_FAMILY =
  '"SF Pro Display", "SF Pro Text", Inter, Helvetica, "PingFang SC", "Hiragino Sans GB", sans-serif'

/** OxaPay 克制金融色板（12 色循环，主色以皇家蓝/交互蓝起手，明度与饱和度均衡） */
export const OXA_CHART_PALETTE = [
  '#3478f6', // OxaPay 交互蓝
  '#1a34c2', // OxaPay 皇家深蓝
  '#52ca89', // OxaPay 柔和翡翠绿
  '#8b5cf6', // 柔和暮紫
  '#e7b940', // OxaPay 暖琥珀
  '#0ea5e9', // 冰天蓝
  '#f472b6', // 柔珊瑚粉
  '#f97316', // 柔橙
  '#6366f1', // 靛蓝
  '#14b8a6', // 克制青
  '#ca5252', // OxaPay 柔红
  '#94a3b8', // 中性冷灰
] as const

export const OXA_TREND_COLORS = {
  input: '#3478f6',
  output: '#52ca89',
  cacheCreation: '#e7b940',
  cacheRead: '#0ea5e9',
  cacheHitRate: '#8b5cf6',
} as const

export function oxaChartColor(index: number): string {
  return OXA_CHART_PALETTE[index % OXA_CHART_PALETTE.length]!
}

export function oxaChartAxisColors(isDark: boolean) {
  return {
    ink: isDark ? '#f5f7fc' : '#121537',
    text: isDark ? '#9aa2bc' : '#646b82',
    grid: isDark ? '#464b63' : '#e5eaf2',
    sliceBorder: isDark ? '#161825' : '#ffffff',
  }
}

/** OxaPay 统一悬浮 Tooltip 配置（白底柔影深墨字 / 深色浮层 #202438 亮边高对比） */
export function oxaChartTooltip(isDark: boolean) {
  return {
    backgroundColor: isDark ? '#202438' : '#ffffff',
    titleColor: isDark ? '#f5f7fc' : '#121537',
    bodyColor: isDark ? '#d5dbe6' : '#52586e',
    footerColor: isDark ? '#9aa2bc' : '#646b82',
    borderColor: isDark ? 'rgba(255, 255, 255, 0.16)' : '#cfd6e4',
    borderWidth: 1,
    cornerRadius: 10,
    padding: 12,
    boxPadding: 5,
    usePointStyle: true,
    titleFont: {
      family: OXA_CHART_FONT_FAMILY,
      size: 12,
      weight: 600,
    },
    bodyFont: {
      family: OXA_CHART_FONT_FAMILY,
      size: 12,
      weight: 500,
    },
    footerFont: {
      family: OXA_CHART_FONT_FAMILY,
      size: 11,
      weight: 500,
    },
  }
}

/** OxaPay 统一方形图例标签配置（对齐原版 3px 微圆角小方块） */
export function oxaChartLegendLabels(isDark: boolean) {
  return {
    color: isDark ? '#d5dbe6' : '#52586e',
    usePointStyle: true,
    pointStyle: 'rectRounded' as const,
    boxWidth: 10,
    boxHeight: 10,
    padding: 14,
    font: {
      family: OXA_CHART_FONT_FAMILY,
      size: 12,
      weight: 500,
    },
  }
}
