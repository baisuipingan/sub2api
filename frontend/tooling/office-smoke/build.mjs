import { resolve } from 'node:path'
import { build, loadConfigFromFile } from 'vite'

const { config } = await loadConfigFromFile({ command: 'build', mode: 'production' }, 'vite.config.ts')
const output = process.argv[2]
if (!output) throw new Error('Pass a dedicated output directory for the Office browser smoke test.')
const entries = ['index.html', 'print.html'].map((name) => resolve('tooling/office-smoke', name))

await build({
  ...config,
  configFile: false,
  plugins: config.plugins.filter((plugin) => plugin.name !== 'vite-plugin-checker'),
  build: {
    ...config.build,
    outDir: resolve(output),
    emptyOutDir: false,
    assetsInlineLimit: 0,
    rollupOptions: { ...config.build.rollupOptions, input: entries },
  },
})
