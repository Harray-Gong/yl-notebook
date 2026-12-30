import { createApp } from 'vue'
import App from './App.vue'
import { installTheme } from './theme'
import { installTooltips } from './tooltip'

installTheme()
createApp(App).mount('#app')
installTooltips()
