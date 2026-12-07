// 浏览器原生工作台单轮运行预算默认与上限常量（与后端 setting_workbench.go 对齐）
export type BrowserRunLimitMode = 'unlimited' | 'capped'
export const defaultBrowserRunLimitMode: BrowserRunLimitMode = 'unlimited'
export const defaultBrowserMaxModelCalls = 64
export const defaultBrowserMaxToolCalls = 256
export const maxBrowserModelCalls = 512
export const maxBrowserToolCalls = 9999
