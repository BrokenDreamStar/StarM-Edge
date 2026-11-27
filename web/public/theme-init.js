// 首屏必须在应用脚本执行前确定主题，解析规则与 src/stores/theme.ts 保持一致。
;(function () {
  try {
    var saved = localStorage.getItem('starm-edge.theme')
    // 旧版浅色主题名，迁移到新的浅色主题。
    if (saved === 'starm-day') saved = 'starm'
    // 未保存偏好或选择「跟随系统」时，按设备外观解析出首屏主题。
    if (saved !== 'starm' && saved !== 'starm-dark') {
      saved = window.matchMedia('(prefers-color-scheme: dark)').matches
        ? 'starm-dark'
        : 'starm'
    }
    document.documentElement.setAttribute('data-theme', saved)
  } catch (error) {
    /* 忽略隐私模式错误 */
  }
})()
