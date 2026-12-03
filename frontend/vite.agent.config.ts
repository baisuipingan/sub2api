import { resolve } from 'node:path'
import vue from '@vitejs/plugin-vue'
import { defineConfig, loadEnv, searchForWorkspaceRoot } from 'vite'
import { nativeOfficeAssets } from './tooling/native-office-assets.mjs'
import { standaloneAgentApi } from './tooling/standalone-agent-api'

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, __dirname, 'HAHACODE_AGENT_')
  return {
    worker: { format: 'es' },
    plugins: [
      vue(),
      nativeOfficeAssets(),
      standaloneAgentApi({
        baseUrl: env.HAHACODE_AGENT_BASE_URL,
        apiKey: env.HAHACODE_AGENT_API_KEY,
        model: env.HAHACODE_AGENT_MODEL,
      }),
      {
        name: 'standalone-agent-entry',
        transformIndexHtml: {
          order: 'pre',
          handler: html => html.replace('/src/main.ts', '/src/standalone-agent/main.ts')
            .replace('Sub2API - AI API Gateway', 'HaHaCode Agent'),
        },
      },
    ],
    cacheDir: 'node_modules/.vite-agent',
    optimizeDeps: {
      entries: ['src/standalone-agent/main.ts'],
      include: ['@earendil-works/pi-agent-core', '@earendil-works/pi-ai', '@earendil-works/pi-schema'],
    },
    define: {
      'import.meta.env.HAHACODE_AGENT_LOCAL': 'true',
      'import.meta.env.VITE_API_BASE_URL': JSON.stringify('/api/v1'),
    },
    resolve: {
      alias: {
        '@': resolve(__dirname, 'src'),
        'vue-i18n': 'vue-i18n/dist/vue-i18n.runtime.esm-bundler.js',
      },
    },
    server: {
      host: '127.0.0.1',
      port: 5173,
      strictPort: true,
      cors: false,
      fs: {
        allow: [
          searchForWorkspaceRoot(__dirname),
          resolve(__dirname, '../services/workbench-office-tools/workbench_office_tools'),
        ],
        deny: [
          '.env', '.env.*', '*.{crt,pem}', '**/.git/**', '**/standalone-agent-api.*',
          '**/hahacode-agent-model-settings.json', '**/.hahacode-agent-model-settings-*.tmp',
        ],
      },
    },
  }
})
