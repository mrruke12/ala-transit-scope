import { createApp } from 'vue'
import App from './App.vue'

createApp(App).mount('#app')

if (import.meta.env.MODE === 'desktop-smoke' || (import.meta.env.DEV && import.meta.env.VITE_DESKTOP_SMOKE === '1')) {
  void import('./webview-smoke').then(({ runDesktopSmoke }) => runDesktopSmoke())
}
