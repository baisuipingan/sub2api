import { defineConfig, loadEnv, Plugin, searchForWorkspaceRoot } from 'vite'
import vue from '@vitejs/plugin-vue'
import checker from 'vite-plugin-checker'
import { resolve } from 'path'
import { nativeOfficeAssets } from './tooling/native-office-assets.mjs'

function escapeHtml(value: string): string {
  return value.replace(/[&<>"']/g, (character) => ({
    '&': '&amp;',
    '<': '&lt;',
    '>': '&gt;',
    '"': '&quot;',
    "'": '&#39;',
  })[character] || character)
}

function isSafeImageUrl(value: string): boolean {
  const trimmed = value.trim()
  if ((trimmed.startsWith('/') && !trimmed.startsWith('//')) || /^data:image\//i.test(trimmed)) {
    return true
  }
  try {
    const parsed = new URL(trimmed)
    return parsed.protocol === 'http:' || parsed.protocol === 'https:'
  } catch {
    return false
  }
}

function injectBranding(html: string, config: { site_name?: string; site_logo?: string }): string {
  let brandedHtml = html
  const siteName = config.site_name?.trim()
  if (siteName) {
    brandedHtml = brandedHtml.replace(
      /<title>[^<]*<\/title>/i,
      () => `<title>${escapeHtml(siteName)} - AI API Gateway</title>`,
    )
  }

  const siteLogo = config.site_logo?.trim()
  if (siteLogo && isSafeImageUrl(siteLogo)) {
    brandedHtml = brandedHtml.replace(
      /<link\s+rel=["']icon["'][^>]*>/i,
      () => `<link rel="icon" href="${escapeHtml(siteLogo)}" />`,
    )
  }
  return brandedHtml
}

/**
 * Vite 插件：开发模式下注入公开配置到 index.html
 * 与生产模式的后端注入行为保持一致，消除闪烁
 */
function injectPublicSettings(backendUrl: string): Plugin {
  return {
    name: 'inject-public-settings',
    apply: 'serve',
    transformIndexHtml: {
      order: 'pre',
      async handler(html) {
        try {
          const response = await fetch(`${backendUrl}/api/v1/settings/public`, {
            signal: AbortSignal.timeout(2000)
          })
          if (response.ok) {
            const data = await response.json()
            if (data.code === 0 && data.data) {
              const settingsJSON = JSON.stringify(data.data).replace(/</g, '\\u003c')
              const script = `<script>window.__APP_CONFIG__=${settingsJSON};</script>`
              return injectBranding(html, data.data).replace('</head>', () => `${script}\n</head>`)
            }
          }
        } catch (e) {
          console.warn('[vite] 无法获取公开配置，将回退到 API 调用:', (e as Error).message)
        }
        return html
      }
    }
  }
}

export default defineConfig(({ mode }) => {
  // 加载环境变量
  const env = loadEnv(mode, process.cwd(), '')
  const backendUrl = env.VITE_DEV_PROXY_TARGET || 'http://localhost:8080'
  const devPort = Number(env.VITE_DEV_PORT || 3000)

  return {
    worker: { format: 'es' },
    plugins: [
      vue(),
      nativeOfficeAssets(),
      checker({
        vueTsc: true
      }),
      injectPublicSettings(backendUrl)
    ],
  resolve: {
    alias: {
      '@': resolve(__dirname, 'src'),
      // 使用 vue-i18n 运行时版本，避免 CSP unsafe-eval 问题；
      // v10 起 JIT 编译恒开启，消息编译为 AST 对象而非 JS 代码，无需 unsafe-eval
      'vue-i18n': 'vue-i18n/dist/vue-i18n.runtime.esm-bundler.js'
    }
  },
  build: {
    outDir: '../backend/internal/web/dist',
    emptyOutDir: true,
    rollupOptions: {
      output: {
        /**
         * 手动分包配置
         * 分离第三方库并按功能合并应用代码，避免循环依赖
         */
        manualChunks(id: string) {
          // 独立拆分 Rollup 虚拟模块 commonjsHelpers，避免被随机挂靠进按需分包导致首屏预加载连带膨胀
          if (id.includes('commonjsHelpers')) {
            return 'vendor-cjs'
          }

          if (id.includes('node_modules')) {
            // Vue 核心库
            if (
              id.includes('/vue/') ||
              id.includes('/vue-router/') ||
              id.includes('/pinia/') ||
              id.includes('/@vue/')
            ) {
              return 'vendor-vue'
            }

            // UI 工具库（较大，单独分离）
            if (id.includes('/@vueuse/')) {
              return 'vendor-ui'
            }

            // Excel 导出库（仅在 UsageView 导出时按需加载）
            if (id.includes('/xlsx/')) {
              return 'vendor-xlsx'
            }

            // 图表库及其颜色解析依赖
            if (
              id.includes('/chart.js/') ||
              id.includes('/vue-chartjs/') ||
              id.includes('/@kurkle/color/')
            ) {
              return 'vendor-chart'
            }

            // 国际化
            if (id.includes('/vue-i18n/') || id.includes('/@intlify/')) {
              return 'vendor-i18n'
            }

            // HTML 清洗库（按需随公告弹窗、合规模态框或首页自定义 HTML 加载）
            if (id.includes('/dompurify/')) {
              return 'vendor-sanitize'
            }

            // 文件保存与 HTTP 客户端单独拆分，防止与其他大包耦合
            if (id.includes('/file-saver/')) {
              return 'vendor-filesaver'
            }
            if (id.includes('/axios/')) {
              return 'vendor-http'
            }

            // Stripe 仅在支付流程中按需加载，避免进入首页公共依赖。
            if (id.includes('/@stripe/stripe-js/')) {
              return 'vendor-stripe'
            }

            // Airwallex 支付 SDK 按需分包，不进入全站预加载
            if (id.includes('/@airwallex/')) {
              return 'vendor-airwallex'
            }

            // 文档预览组件库（仅工作台文件预览按需加载）
            if (id.includes('/docx-preview/') || id.includes('/jszip/')) {
              return 'vendor-docx'
            }

            // 二维码生成及其路径计算依赖仅支付/2FA弹窗使用
            if (id.includes('/qrcode/') || id.includes('/dijkstrajs/')) {
              return 'vendor-qrcode'
            }

            // Markdown 解析库按需分包
            if (id.includes('/marked/')) {
              return 'vendor-markdown'
            }

            // 新手引导库与样式按需加载
            if (id.includes('/driver.js/')) {
              return 'vendor-tour'
            }

            // 虚拟滚动库
            if (id.includes('/@tanstack/')) {
              return 'vendor-virtual'
            }

            // 拖拽排序库
            if (id.includes('/vue-draggable-plus/') || id.includes('/sortablejs/')) {
              return 'vendor-draggable'
            }

            // 原生工作台与本地代码/压缩运行时库
            if (
              id.includes('/@earendil-works/') ||
              id.includes('/openai/') ||
              id.includes('/fflate/') ||
              id.includes('/parse5/') ||
              id.includes('/esbuild-wasm/') ||
              id.includes('/quickjs-wasi/')
            ) {
              return 'vendor-workbench'
            }
          }

          // 应用代码与剩余小型第三方库：按实际依赖图自动归属，避免共用兜底 chunk 互相拖入首屏
        }
      }
    }
  },
    server: {
      host: '0.0.0.0',
      port: devPort,
      fs: {
        allow: [searchForWorkspaceRoot(process.cwd()), resolve(__dirname, '../services/workbench-office-tools/workbench_office_tools')]
      },
      proxy: {
        '/api': {
          target: backendUrl,
          changeOrigin: true
        },
        '/v1': {
          target: backendUrl,
          changeOrigin: true
        },
        '/setup': {
          target: backendUrl,
          changeOrigin: true
        }
      }
    }
  }
})
