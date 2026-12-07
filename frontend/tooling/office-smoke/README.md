# 浏览器办公工具验收

从 `frontend` 安装锁定依赖后，运行 `node tooling/office-smoke/build.mjs /tmp/hahacode-office-check`，再运行 `pnpm exec vite preview --outDir /tmp/hahacode-office-check`。打开 `/tooling/office-smoke/index.html`，页面会报告每个操作的耗时和验收结果。两个测试页仅在专项构建中生成。

## 实测记录

| 发布模式测试环境 | 冷启动并创建 DOCX | 10 万单元格 XLSX 创建和校验 | 整套验收 |
| --- | ---: | ---: | ---: |
| Chromium，Vite preview | 3.57 秒 | 0.92 秒 | 10.10 秒 |
| Firefox 159，Vite preview | 2.30 秒 | 1.09 秒 | 8.85 秒 |
| WebKit 27.2，iPhone 设备仿真，Vite preview | 3.84 秒 | 1.17 秒 | 15.79 秒 |
| Chromium，本地 Go 嵌入式静态资源服务 | 1.21 秒 | 0.57 秒 | 4.90 秒 |

使用同一台 Apple Silicon Mac 和本地网络。移动仿真覆盖了页面及 Worker 兼容性。真机内存、弱网和极端文档需要独立测量。Go 测试使用正式静态资源中间件和站点 CSP。浏览器网络记录中的办公资源请求均为本地源 GET，文件操作没有上传请求。

专项验收用独立的 ZIP/XML 读取校验了 Word 文本和样式部件、批量 ZIP 清单、Excel 公式和缓存状态、PPT 主题版式以及图像裁切和旋转。它还验证了内嵌 Worker、无效文档分类、任务取消和队列恢复。文件处理 Worker 限制单次文件总量为 24 MiB，输入参数为 2 MiB。在工作线程启动后，处理超时为 60 秒，空闲 60 秒后释放 Worker。

## 本机执行边界

- Excel 普通公式写入可用。专项样本写入 `SUM`、重读公式和检查空缓存均通过。Univer 1.6.2 的独立浏览器原型算出了中文跨表 `SUM`、`SUMIF`、`XLOOKUP`、`DATEDIF`、`ROUND` 和错误值。原型需要显式设置工作线程的 `LifecycleStages.Rendered`，业务快照未包含动态数组溢出单元格，依赖该单元格的公式仍得到了正确结果。将原型用于 Excel 重算需要验证 OOXML 缓存的写回、数组和共享公式、日期基准、命名区域及外部链接。原型约 7.7 MiB，gzip 后约 1.84 MB。 [Univer 源码](https://github.com/dream-num/univer)
- 打开 `/tooling/office-smoke/print.html`，以 Chromium 的打印 CSS 导出 PDF，可复现 Word 阅读预览的分页差异。样本文档含中文页眉、52 个正文段落、显式附录分页和 44 条表格记录。Chromium 有 4 页，页眉出现在第 1、3 页，附录出现在第 3 页中间。LibreOffice Writer 生成 5 页，每页有页眉，附录从第 4 页开始。两份 PDF 都能提取全部正文段落及表格记录。 [docx-preview](https://github.com/VolodymyrBaydalka/docxjs)

## 运行时资源

办公能力第一次使用时加载固定版本的 Pyodide 314.0.8。Word、Excel、PPT 只加载各自的 wheels。构建核对 `runtime-manifest.json` 中的内容长度和 SHA-256，输出同源资源并在 Go 服务按内容版本缓存。WASM 原文件为 9.60 MB，构建期间生成的 gzip 版本为 3.53 MB。冷启动 Word 的资源体量约 8.9 MB（gzip 响应和原尺寸 ZIP、wheels）。完整资源及压缩副本约 21 MiB，常规对话和首页无须加载办公运行时。 [Pyodide 314.0.8](https://github.com/pyodide/pyodide/releases/tag/314.0.8) · [CPython 3.14.2](https://github.com/python/cpython/tree/v3.14.2)
