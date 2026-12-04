import { onMounted, onUnmounted, ref } from 'vue'

/** 跟随 html.dark。图表颜色不能用无依赖的 computed，否则切换主题后不会重绘。 */
export function useIsDark() {
  const isDark = ref(typeof document !== 'undefined' && document.documentElement.classList.contains('dark'))
  let observer: MutationObserver | null = null

  onMounted(() => {
    const root = document.documentElement
    const sync = () => {
      isDark.value = root.classList.contains('dark')
    }
    sync()
    observer = new MutationObserver(sync)
    observer.observe(root, { attributes: true, attributeFilter: ['class'] })
  })

  onUnmounted(() => observer?.disconnect())

  return isDark
}
